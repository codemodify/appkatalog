package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/codemodify/appkatalog/akapi"
	"github.com/codemodify/appkatalog/internal/format"
	"github.com/codemodify/appkatalog/internal/registry"
	"github.com/codemodify/appkatalog/internal/sign"
	httpclient "goframework.io/networking-http-client"
)

// Install starts an install job.
func (thisRef *Service) Install(_ context.Context, request akapi.InstallRequest) (akapi.Job, error) {
	if err := format.CheckAppID(request.ID); err != nil {
		return akapi.Job{}, err
	}
	if request.Version != "" {
		if err := format.CheckVersion(request.Version); err != nil {
			return akapi.Job{}, err
		}
	}
	if request.Channel != "" {
		if err := format.CheckSlug("channel", request.Channel); err != nil {
			return akapi.Job{}, err
		}
	}
	if request.AllowYanked && request.Version == "" {
		return akapi.Job{}, errors.New("--allow-yanked takes an explicit version (<app>@<version>)")
	}
	return thisRef.jobs.start("install", request.ID, request.Version, func(ctx context.Context, current *job) error {
		return thisRef.install(ctx, current, request, false)
	}), nil
}

// chosen is what resolve chose: a release of a registry's manifest.
type chosen struct {
	registryID string
	base       format.URLContext
	body       format.IndexBody
	app        format.AppRecord
	appDoc     format.SignedDoc
	release    format.Release
	version    format.Version
	build      format.Platform
	channel    string
}

// resolve picks the version to install (spec 5.1, step 1).
func (thisRef *Service) resolve(ctx context.Context, request akapi.InstallRequest, update bool) (chosen, error) {
	thisRef.loadNew(ctx)
	thisRef.lock.Lock()
	var sourceID string
	if source, ok := thisRef.source(request.ID); ok {
		sourceID = source.registry.state.ID
	}
	thisRef.lock.Unlock()
	if sourceID != "" {
		thisRef.fresh(ctx, sourceID)
	}
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	source, ok := thisRef.source(request.ID)
	if !ok {
		if app, installed := thisRef.installed.Apps[request.ID]; installed && app.Source != "" {
			return chosen{}, fmt.Errorf("%s: its source registry %s is off or gone: no updates", request.ID, app.Source)
		}
		return chosen{}, fmt.Errorf("%s: no enabled registry lists it", request.ID)
	}
	loaded := source.registry
	if loaded.expired(thisRef.now()) {
		return chosen{}, refused("%s: the registry %s's index expired at %s (not refreshed: %s); no installs or updates from it", request.ID, loaded.state.ID, loaded.verified.Body.Expires, loaded.state.Problem)
	}
	body := loaded.verified.Body
	parsed := source.parsed
	channel := request.Channel
	app := thisRef.installed.Apps[request.ID]
	if channel == "" && app != nil {
		channel = app.Channel
	}
	if channel == "" {
		channel = thisRef.settings.Channel
	}
	if channel != "" && !slices.Contains(parsed.App.Channels, channel) {
		if request.Channel != "" {
			return chosen{}, fmt.Errorf("%s has no channel %q (its channels: %s)", request.ID, channel, strings.Join(parsed.App.Channels, ", "))
		}
		channel = ""
	}
	index := -1
	if request.Version != "" {
		for i, release := range parsed.Releases {
			if release.Version == request.Version {
				index = i
			}
		}
		if index < 0 {
			return chosen{}, fmt.Errorf("%s has no version %s in %s", request.ID, request.Version, loaded.state.ID)
		}
		release := parsed.Releases[index]
		if reason := revokedVersion(body, request.ID, release.Version, thisRef.settings.Language); reason != "" {
			return chosen{}, refused("%s %s is revoked by %s: %s", request.ID, release.Version, loaded.state.ID, reason)
		}
		if yanked(body, request.ID, release.Version) {
			if !request.AllowYanked {
				return chosen{}, refused("%s %s is yanked (withdrawn) by %s; to install it anyway: appkatalog install %s@%s --allow-yanked", request.ID, release.Version, loaded.state.ID, request.ID, release.Version)
			}
			if thisRef.settings.Yanked == "refuse" {
				return chosen{}, refused("%s %s is yanked, and yanked versions are refused here", request.ID, release.Version)
			}
		}
	} else {
		if index = thisRef.latest(source, channel); index < 0 {
			return chosen{}, fmt.Errorf("%s: no version on %s's channel %s runs on %s (%s)", request.ID, loaded.state.ID,
				allowed(parsed.App, channel)[len(allowed(parsed.App, channel))-1], thisRef.platform(), thisRef.options.OSVersion())
		}
	}
	if why, pinned := thisRef.policyRefusalLocked(request.ID, parsed.Releases[index].Version); why != "" {
		return chosen{}, refused("%s %s: %s", request.ID, parsed.Releases[index].Version, why)
	} else if pinned != "" && parsed.Releases[index].Version != pinned {
		if request.Version != "" || !update {
			return chosen{}, refused("%s is pinned at %s by your organisation's policy", request.ID, pinned)
		}
		return chosen{}, errNothing
	}
	release := parsed.Releases[index]
	if release.Runtime != nil {
		if err := thisRef.checkRuntimeVersion(request.ID, release.Version, request.For); err != nil {
			return chosen{}, err
		}
	}
	build, err := thisRef.runsHere(release)
	if err != nil {
		return chosen{}, err
	}
	// its system libraries, looked for again (Retry after installing them)
	if needs := thisRef.needsOf(parsed.App.Title.In(thisRef.settings.Language), release, true); needs != nil {
		return chosen{}, refused("%s", needs.Text)
	}
	if thisRef.settings.Install == "approved" && !registry.Approved(parsed.Manifest.Versions[index], release, body.Registry.ID, thisRef.approvalKeys(loaded)) {
		return chosen{}, refused("%s %s carries no approval by a trusted approval key, and approved versions only are installed here", request.ID, release.Version)
	}
	if update && app != nil && app.Policy == akapi.PolicyHold {
		return chosen{}, errNothing
	}
	base, err := thisRef.urlContext(loaded)
	if err != nil {
		return chosen{}, err
	}
	return chosen{registryID: loaded.state.ID, base: base, body: body, app: parsed.App, appDoc: parsed.Manifest.App,
		release: release, version: parsed.Manifest.Versions[index], build: build, channel: channel}, nil
}

// urlContext is what URLs a registry's manifests may hold; under the lock.
func (thisRef *Service) urlContext(loaded *loadedRegistry) (format.URLContext, error) {
	fetcher, err := thisRef.fetcher(loaded.state.URL)
	if err != nil {
		return format.URLContext{}, err
	}
	return format.URLContext{Base: fetcher.Base(), HTTPMirrors: thisRef.settings.HTTPMirrors}, nil
}

// install runs the pipeline (spec 5.1): any failure removes what this job
// made and leaves the previous state as it was.
func (thisRef *Service) install(ctx context.Context, current *job, request akapi.InstallRequest, update bool) error {
	thisRef.jobs.phase(current, akapi.PhaseResolve)
	choice, err := thisRef.resolve(ctx, request, update)
	if err != nil {
		return err
	}
	id, release := request.ID, choice.release
	thisRef.jobs.update(current, func(state *akapi.Job) { state.Version = release.Version }, true)
	// what it needs first (spec 2.5): each runtime missing, a job of its own
	if err := thisRef.ensureRequires(ctx, current, id, release); err != nil {
		return err
	}

	thisRef.lock.Lock()
	app := thisRef.installed.Apps[id]
	var present bool
	if app != nil {
		_, present = app.Versions[release.Version]
	}
	newest := app == nil || app.Versions[app.Active] == nil || release.Seq > app.Versions[app.Active].Seq
	thisRef.lock.Unlock()
	if present {
		if app.Active == release.Version || !request.Use && !newest {
			thisRef.jobs.note(current, fmt.Sprintf("%s %s is installed already", id, release.Version))
			return errNothing
		}
		thisRef.jobs.phase(current, akapi.PhaseLink)
		_, err := thisRef.switchTo(id, release.Version, false)
		return err
	}

	// download
	thisRef.jobs.phase(current, akapi.PhaseDownload)
	thisRef.jobs.update(current, func(state *akapi.Job) { state.Total = choice.build.File.Size }, true)
	archive, err := thisRef.fetchArchive(ctx, current, choice.build.File, choice.version.URLs[choice.build.File.Name], choice.base)
	if err != nil {
		return err
	}

	// verify: nothing is unpacked before
	thisRef.jobs.phase(current, akapi.PhaseVerify)
	seen := thisRef.now()
	if choice.version.Registry.Seen != "" {
		seen, _ = format.ParseTime("seen", choice.version.Registry.Seen)
	}
	publisher := choice.app.Publisher.ID
	key, notes, err := thisRef.trustedKey(ctx, publisher, choice.version.Signature.Key, seen, choice.body)
	thisRef.jobs.note(current, notes...)
	if err != nil {
		return err
	}
	if err := sign.Verify(key, sign.Release, choice.version.Release, choice.version.Signature); err != nil {
		thisRef.options.Log("warning", fmt.Sprintf("%s %s: the release record's signature by %s does not verify: %v (possibly an attack)", id, release.Version, key.ID, err))
		return refused("%s %s: the release record's signature by %s does not verify (the manifest was changed after the publisher signed it)", id, release.Version, key.ID)
	}
	appKey, appNotes, err := thisRef.trustedKey(ctx, publisher, choice.appDoc.Signature.Key, seen, choice.body)
	thisRef.jobs.note(current, appNotes...)
	if err != nil {
		return err
	}
	if err := sign.Verify(appKey, sign.App, choice.appDoc.Signed, choice.appDoc.Signature); err != nil {
		return refused("%s: the app record's signature by %s does not verify (changed after the publisher signed it)", id, appKey.ID)
	}
	if err := checkFile(archive, choice.build.File.Size, choice.build.File.SHA256); err != nil {
		os.Remove(archive)
		return refused("%s %s: %v", id, release.Version, err)
	}
	icon := thisRef.fetchIcon(ctx, choice)

	// unpack into staging
	thisRef.jobs.phase(current, akapi.PhaseUnpack)
	staging := filepath.Join(thisRef.layout.Staging(), current.ID)
	defer os.RemoveAll(staging)
	tree, err := thisRef.unpack(ctx, archive, choice.build.File, release, staging)
	if err != nil {
		return err
	}

	// move: one rename into apps/<publisher>/<name>/<version>
	target := thisRef.layout.Version(id, release.Version)
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	if _, err := os.Lstat(target); err == nil {
		// a folder without a record: an install that did not end
		os.RemoveAll(target)
	}
	if err := os.Rename(tree, target); err != nil {
		return fmt.Errorf("moving the version into place: %w", err)
	}
	if thisRef.options.System {
		openToUsers(target)
	}

	// link, switch and record
	thisRef.jobs.phase(current, akapi.PhaseLink)
	desktopNotes, err := thisRef.record(id, choice, request, icon, newest || request.Use)
	thisRef.jobs.note(current, desktopNotes...)
	if err != nil {
		os.RemoveAll(target)
		return err
	}
	return nil
}

// fetchArchive gives the archive's file in the cache: the cached one when
// its SHA-256 matches, else downloaded from its URLs in order (mirrors),
// each refused past its size or with other bytes than its checksum.
func (thisRef *Service) fetchArchive(ctx context.Context, current *job, file format.File, urls []string, base format.URLContext) (string, error) {
	folder := filepath.Join(thisRef.layout.Cache(), "downloads")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(folder, file.SHA256+"."+file.Format)
	if checkFile(path, file.Size, file.SHA256) == nil {
		thisRef.jobs.update(current, func(state *akapi.Job) { state.Done = file.Size }, true)
		return path, nil
	}
	os.Remove(path)
	if len(urls) == 0 {
		return "", fmt.Errorf("%s: the manifest gives no URL for it", file.Name)
	}
	want, _ := hex.DecodeString(file.SHA256)
	var problems []string
	tampered := false
	for i, raw := range urls {
		location, err := format.ResolveURL("url", raw, base, i > 0)
		if err != nil {
			problems = append(problems, err.Error())
			continue
		}
		progress := func(done, total int64) {
			thisRef.jobs.update(current, func(state *akapi.Job) { state.Done, state.Total = done, file.Size }, false)
		}
		err = thisRef.jobs.download(ctx, func() error {
			if location.Scheme == "file" {
				return copyChecked(ctx, registry.LocalPath(location), path, file.Size, file.SHA256, progress)
			}
			return httpclient.Download(ctx, thisRef.options.Downloads, location.String(), path,
				httpclient.MaxBytes(file.Size), httpclient.Checksum(sha256.New(), want), httpclient.Progress(progress, 200*time.Millisecond))
		})
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if err == nil {
			if err = checkFile(path, file.Size, file.SHA256); err == nil {
				return path, nil
			}
			os.Remove(path)
		}
		if errors.Is(err, httpclient.ErrChecksum) || errors.Is(err, httpclient.ErrTooLarge) || strings.Contains(err.Error(), "signed size") {
			tampered = true
		}
		problems = append(problems, location.Redacted()+": "+err.Error())
	}
	if tampered {
		return "", refused("%s: no URL gave the bytes the publisher signed: %s", file.Name, strings.Join(problems, "; "))
	}
	return "", fmt.Errorf("%s: every URL failed: %s", file.Name, strings.Join(problems, "; "))
}

// copyChecked copies a file from this machine (a file:// registry), at
// most size bytes, renamed into place only when whole and matching.
func copyChecked(ctx context.Context, from, to string, size int64, sum string, progress func(done, total int64)) error {
	source, err := os.Open(from)
	if err != nil {
		return err
	}
	defer source.Close()
	part := to + ".part"
	target, err := os.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	hash := sha256.New()
	var done int64
	buffer := make([]byte, 256<<10)
	for {
		if ctx.Err() != nil {
			target.Close()
			os.Remove(part)
			return ctx.Err()
		}
		n, readErr := source.Read(buffer)
		if n > 0 {
			done += int64(n)
			if done > size {
				target.Close()
				os.Remove(part)
				return fmt.Errorf("larger than its signed size, %d bytes", size)
			}
			hash.Write(buffer[:n])
			if _, err := target.Write(buffer[:n]); err != nil {
				target.Close()
				os.Remove(part)
				return err
			}
			progress(done, size)
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			target.Close()
			os.Remove(part)
			return readErr
		}
	}
	if err := target.Sync(); err != nil {
		target.Close()
		os.Remove(part)
		return err
	}
	target.Close()
	if done != size || hex.EncodeToString(hash.Sum(nil)) != sum {
		os.Remove(part)
		return fmt.Errorf("%w (%d bytes)", httpclient.ErrChecksum, done)
	}
	return os.Rename(part, to)
}

// checkFile checks a file's size and SHA-256.
func checkFile(path string, size int64, sum string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	hash := sha256.New()
	n, err := io.Copy(hash, io.LimitReader(file, size+1))
	if err != nil {
		return err
	}
	if n != size || hex.EncodeToString(hash.Sum(nil)) != sum {
		return fmt.Errorf("the archive is not the one the publisher signed (its SHA-256 or size differ)")
	}
	return nil
}

// record links the new version (shims, commands.json, desktop entries
// when it becomes active), switches when it should, and records it; a
// failure undoes the shims and entries it made.
func (thisRef *Service) record(id string, choice chosen, request akapi.InstallRequest, icon string, activate bool) (notes []string, err error) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	app := thisRef.installed.Apps[id]
	fresh := app == nil
	if fresh {
		app = &installedApp{ID: id, Policy: thisRef.settings.Policy, Versions: map[string]*installedVersion{}, Auto: request.For != ""}
		if choice.channel != "" && choice.channel != choice.app.Channels[0] {
			app.Channel = choice.channel
		}
	}
	if request.Channel != "" {
		app.Channel = request.Channel
	}
	previous := *app
	previous.Versions = maps(app.Versions)
	size, _ := folderSize(thisRef.layout.Version(id, choice.release.Version))
	app.Versions[choice.release.Version] = &installedVersion{Seq: choice.release.Seq, Installed: thisRef.stamp(), Registry: choice.registryID,
		Size: size, Release: json.RawMessage(choice.version.Release), Signature: choice.version.Signature, Icon: icon}
	app.App = json.RawMessage(choice.appDoc.Signed)
	if request.Defaults {
		app.Defaults = true
	}
	if request.Handlers {
		app.Handlers = true
	}
	if request.Autostart {
		app.Autostart = true
	}
	if fresh || app.Active == "" {
		activate = true
	}
	made, err := thisRef.linkCommands(app, request.TakeCommands)
	if err != nil {
		app.Versions = previous.Versions
		*app = previous
		thisRef.unlinkCommands(made)
		return notes, err
	}
	if activate {
		app.Active = choice.release.Version
		if err := thisRef.writeActive(id, app.Active); err != nil {
			*app = previous
			thisRef.unlinkCommands(made)
			return notes, err
		}
		if err := thisRef.linkRuntime(id, app); err != nil {
			if previous.Active != "" {
				thisRef.writeActive(id, previous.Active)
			}
			*app = previous
			thisRef.unlinkCommands(made)
			return notes, err
		}
		notes = thisRef.desktopFor(app)
	}
	thisRef.installed.Apps[id] = app
	if err := thisRef.save("installed.json"); err != nil {
		if previous.Active != "" {
			thisRef.writeActive(id, previous.Active)
			if isRuntime(&previous) {
				thisRef.linkRuntime(id, &previous)
			}
		}
		*app = previous
		if fresh {
			delete(thisRef.installed.Apps, id)
		}
		thisRef.unlinkCommands(made)
		return notes, err
	}
	return notes, nil
}

func maps(versions map[string]*installedVersion) map[string]*installedVersion {
	copied := make(map[string]*installedVersion, len(versions))
	for key, value := range versions {
		copied[key] = value
	}
	return copied
}

// writeActive writes the app's active version, atomically.
func (thisRef *Service) writeActive(id, version string) error {
	return writeFile(thisRef.layout.Active(id), []byte(version+"\n"), 0o644)
}

// folderSize is the total size of a folder's files.
func folderSize(folder string) (int64, error) {
	var total int64
	err := filepath.WalkDir(folder, func(_ string, entry os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entry.Type().IsRegular() {
			if info, err := entry.Info(); err == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total, err
}

// releaseOf decodes an installed version's release record.
func releaseOf(version *installedVersion) format.Release {
	var release format.Release
	format.Decode("release", version.Release, &release)
	return release
}

// openToUsers lets every user read and run a system-wide version (its
// folders 0755, its files readable): the system daemon's installs.
func openToUsers(folder string) {
	filepath.WalkDir(folder, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.Type()&os.ModeSymlink != 0 {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return nil
		}
		mode := info.Mode().Perm()
		if entry.IsDir() {
			mode |= 0o755
		} else {
			mode |= 0o444
			if mode&0o100 != 0 {
				mode |= 0o111
			}
		}
		os.Chmod(path, mode&^0o022)
		return nil
	})
}
