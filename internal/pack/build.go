package pack

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/codemodify/appkatalog/internal/format"
	"goframework.io/vfs"
	disk "goframework.io/vfs-source-disk"
)

// The files of out/<version>/.
const (
	ReleaseFile    = "release.json"
	AppFile        = "app.json"
	URLsFile       = "urls.json"
	ReleaseSigFile = "release.sig.json"
	AppSigFile     = "app.sig.json"
)

// prepared is a source with its texts read, its pictures made and its
// dist folders read.
type prepared struct {
	source      Source
	app         format.AppRecord
	icon        *picture
	screenshots []picture
	trees       map[string]tree
}

// prepare reads everything the source names, as Check and Build both do.
func prepare(ctx context.Context, dir string, platforms []string, noCEF bool) (prepared, error) {
	var result prepared
	source, err := ReadSource(dir)
	if err != nil {
		return result, err
	}
	reader, err := openTexts(ctx, dir)
	if err != nil {
		return result, err
	}
	defer reader.Close()
	expanded, err := reader.expanded(source)
	if err != nil {
		return result, err
	}
	result.source = expanded
	result.app = expanded.appRecord(expanded.PublisherID())
	if err := format.CheckAppRecord(result.app); err != nil {
		return result, err
	}
	if source.Notes != nil && source.Notes.From != "" {
		if _, err := reader.fsys.Stat(ctx, strings.TrimSuffix(source.Notes.From, "/")); err != nil {
			return result, fmt.Errorf("notes.from: %w", err)
		}
	}
	if source.Media.Icon != "" {
		data, err := reader.read("media.icon", source.Media.Icon, 16<<20)
		if err != nil {
			return result, err
		}
		icon, err := iconOf(source.Media.Icon, data)
		if err != nil {
			return result, err
		}
		result.icon = &icon
	}
	for i, shot := range source.Media.Screenshots {
		field := fmt.Sprintf("media.screenshots[%d]", i)
		data, err := reader.read(field+".file", shot.File, format.MaxScreenshot+1)
		if err != nil {
			return result, err
		}
		made, err := pictureOf(field, data, format.MaxScreenshot)
		if err != nil {
			return result, fmt.Errorf("%s: %w", shot.File, err)
		}
		result.screenshots = append(result.screenshots, made)
	}
	result.trees = map[string]tree{}
	for _, platform := range platforms {
		folder := filepath.Join(dir, filepath.FromSlash(source.DistFolder(platform)))
		info, err := os.Stat(folder)
		if err != nil || !info.IsDir() {
			return result, refuse("dist", "%s: no folder %s", platform, source.DistFolder(platform))
		}
		content, err := scanDist(ctx, folder)
		if err != nil {
			return result, fmt.Errorf("%s (%s): %w", source.DistFolder(platform), platform, err)
		}
		if noCEF {
			slim, left := withoutCEF(content)
			if left > 0 {
				goos, goarch, _ := strings.Cut(platform, "/")
				release := format.Release{Requires: source.Requires}
				if len(release.RequiresFor(goos, goarch)) == 0 {
					return result, refuse("requires", "%s: CEF's files left out (--no-cef) but no runtime required there: the app would find no CEF", platform)
				}
			}
			content = slim
		}
		if err := checkCommands(source.Commands, platform, content); err != nil {
			return result, err
		}
		result.trees[platform] = content
	}
	return result, nil
}

// Check checks the authoring file and the dist folders as the store will
// check them: every rule the release record will be held to, the texts
// and pictures it names, each command's path present (and executable on
// POSIX hosts) in each platform folder, and each folder's links. Errors
// name the field.
func Check(dir string) error {
	ctx := context.Background()
	source, err := ReadSource(dir)
	if err != nil {
		return err
	}
	made, err := prepare(ctx, dir, source.Platforms, false)
	if err != nil {
		return err
	}
	release := made.release("0", 1, made.app.Channels[:1], time.Unix(0, 0).UTC(), source.Platforms)
	for platform, build := range release.Platforms {
		build.File.Size, build.File.SHA256 = 1, placeholder
		release.Platforms[platform] = build
	}
	return format.CheckRelease(release, made.app)
}

// release is the release record of the prepared source, its archives'
// sizes and checksums left for the build.
func (thisRef prepared) release(version string, seq int64, channels []string, published time.Time, platforms []string) format.Release {
	release := thisRef.source.release(thisRef.app, version, seq, channels, published)
	for _, platform := range platforms {
		goos, _, _ := strings.Cut(platform, "/")
		release.Platforms[platform] = format.Platform{
			File:  format.File{Name: thisRef.source.ArchiveName(version, platform), Format: thisRef.source.FormatFor(goos), Unpacked: thisRef.trees[platform].unpacked},
			MinOS: thisRef.source.MinOS[goos],
		}
	}
	if thisRef.icon != nil {
		icon := thisRef.icon.image
		icon.Name = fmt.Sprintf("icon-%d.%s", icon.Width, thisRef.icon.extension)
		release.Media.Icon = &icon
	}
	for i, shot := range thisRef.screenshots {
		image := shot.image
		image.Name = fmt.Sprintf("screenshot-%s-%d.%s", version, i+1, shot.extension)
		release.Media.Screenshots = append(release.Media.Screenshots, format.Screenshot{File: image, Caption: thisRef.source.Media.Screenshots[i].Caption})
	}
	return release
}

// BuildOptions are a build's.
type BuildOptions struct {
	// Dir is the developer's folder holding appkatalog-app.json.
	Dir string
	// Version is the version built.
	Version string
	// Channels default to the app's first (most stable) channel.
	Channels []string
	// Seq is the release sequence number; 0: computed (Build says how).
	Seq int64
	// Registry is optional: a registry folder whose manifest of this app
	// gives seq = its highest + 1.
	Registry string
	// Out defaults to Dir/out.
	Out string
	// Platforms default to the source's platforms.
	Platforms []string
	// Published defaults to now (UTC, to the second); it is also the
	// archives' file time.
	Published time.Time
	// NoCEF leaves CEF's files out of the archives (a fat app shipped
	// slim, spec 2.5): those of the folder holding libcef and its
	// locales/; the source must require a runtime where it left them out.
	NoCEF bool
}

// Built is a build's result.
type Built struct {
	Dir     string
	Release format.Release
	App     format.AppRecord
}

// Build writes out/<version>/: an archive per platform (reproducible:
// entries sorted, every time the published time, owner and group 0,
// modes 0644 and 0755), the pictures (an SVG icon rasterised to
// icon-256.png), release.json (the release record, exactly the bytes
// signed), app.json (the app record) and urls.json (each file's URLs from
// the source's templates). Every record passes the format's rules before
// it is written; the folder appears whole, replacing an earlier build of
// the version.
//
// The sequence number is options.Seq when given; else with
// options.Registry, the highest of that registry's manifest of the app
// plus one (the version must be new there); else, the seq of an earlier
// build of this version in Out, or the highest seq among Out's other
// builds of the app plus one; 1 when Out holds no build at all, and an
// error asking for it when Out holds folders without a release record of
// this app.
func Build(ctx context.Context, options BuildOptions) (Built, error) {
	var built Built
	if err := format.CheckVersion(options.Version); err != nil {
		return built, fmt.Errorf("--version: %w", err)
	}
	source, err := ReadSource(options.Dir)
	if err != nil {
		return built, err
	}
	platforms := options.Platforms
	if len(platforms) == 0 {
		platforms = source.Platforms
	}
	for _, platform := range platforms {
		if !slices.Contains(source.Platforms, platform) {
			return built, refuse("platforms", "%q is not one of the source's platforms", platform)
		}
	}
	channels := options.Channels
	if len(channels) == 0 {
		channels = source.Channels[:1]
	}
	for _, channel := range channels {
		if !slices.Contains(source.Channels, channel) {
			return built, refuse("channel", "%q is not one of the app's channels (%s)", channel, strings.Join(source.Channels, ", "))
		}
	}
	out := options.Out
	if out == "" {
		out = filepath.Join(options.Dir, "out")
	}
	published := options.Published
	if published.IsZero() {
		published = time.Now()
	}
	published = published.UTC().Truncate(time.Second)
	seq, err := nextSeq(options, source, out)
	if err != nil {
		return built, err
	}
	made, err := prepare(ctx, options.Dir, platforms, options.NoCEF)
	if err != nil {
		return built, err
	}
	reader, err := openTexts(ctx, options.Dir)
	if err != nil {
		return built, err
	}
	notes, err := reader.notes(source, options.Version)
	reader.Close()
	if err != nil {
		return built, err
	}
	release := made.release(options.Version, seq, channels, published, platforms)
	release.Notes = notes
	if err := format.CheckRelease(func() format.Release {
		probe := release
		probe.Platforms = map[string]format.Platform{}
		for platform, build := range release.Platforms {
			build.File.Size, build.File.SHA256 = 1, placeholder
			probe.Platforms[platform] = build
		}
		return probe
	}(), made.app); err != nil {
		return built, err
	}

	if err := os.MkdirAll(out, 0o755); err != nil {
		return built, err
	}
	staging, err := os.MkdirTemp(out, "."+options.Version+".building-")
	if err != nil {
		return built, err
	}
	defer os.RemoveAll(staging)
	stage, err := disk.Open(staging)
	if err != nil {
		return built, err
	}
	defer stage.Close()

	for _, platform := range platforms {
		build := release.Platforms[platform]
		folder := filepath.Join(options.Dir, filepath.FromSlash(source.DistFolder(platform)))
		if err := pack(ctx, folder, made.trees[platform], stage, build.File.Name, build.File.Format, published); err != nil {
			return built, fmt.Errorf("%s: %w", platform, err)
		}
		if build.File.Size, build.File.SHA256, err = hashFile(ctx, stage, build.File.Name); err != nil {
			return built, err
		}
		release.Platforms[platform] = build
	}
	if made.icon != nil {
		if err := vfs.WriteFile(ctx, stage, release.Media.Icon.Name, made.icon.data, vfs.Mode(0o644)); err != nil {
			return built, err
		}
	}
	for i, shot := range made.screenshots {
		if err := vfs.WriteFile(ctx, stage, release.Media.Screenshots[i].File.Name, shot.data, vfs.Mode(0o644)); err != nil {
			return built, err
		}
	}
	if err := format.CheckRelease(release, made.app); err != nil {
		return built, err
	}
	urls := urlsOf(source, release)
	for name, data := range map[string]any{ReleaseFile: release, AppFile: made.app, URLsFile: urls} {
		encoded, err := format.Encode(data)
		if err != nil {
			return built, err
		}
		if err := vfs.WriteFile(ctx, stage, name, encoded, vfs.Mode(0o644)); err != nil {
			return built, err
		}
	}
	// what was written, read again: the records parse, every file is as
	// recorded
	if err := checkBuilt(ctx, stage); err != nil {
		return built, err
	}
	stage.Close()
	final := filepath.Join(out, options.Version)
	if err := os.RemoveAll(final); err != nil {
		return built, err
	}
	if err := os.Rename(staging, final); err != nil {
		return built, err
	}
	if err := os.Chmod(final, 0o755); err != nil {
		return built, err
	}
	return Built{Dir: final, Release: release, App: made.app}, nil
}

// urlsOf are each file's URLs from the source's templates: archives from
// urls, pictures from media_urls (else those of urls naming {file} and
// neither {os} nor {arch}).
func urlsOf(source Source, release format.Release) map[string][]string {
	urls := map[string][]string{}
	name := source.Name()
	for platform, build := range release.Platforms {
		goos, goarch, _ := strings.Cut(platform, "/")
		for _, template := range source.URLs {
			urls[build.File.Name] = append(urls[build.File.Name], expandTemplate(template, name, release.Version, goos, goarch, build.File.Name))
		}
	}
	media := source.MediaURLs
	if len(media) == 0 {
		for _, template := range source.URLs {
			if strings.Contains(template, "{file}") && !strings.Contains(template, "{os}") && !strings.Contains(template, "{arch}") {
				media = append(media, template)
			}
		}
	}
	var pictures []string
	if release.Media.Icon != nil {
		pictures = append(pictures, release.Media.Icon.Name)
	}
	for _, shot := range release.Media.Screenshots {
		pictures = append(pictures, shot.File.Name)
	}
	for _, picture := range pictures {
		for _, template := range media {
			urls[picture] = append(urls[picture], expandTemplate(template, name, release.Version, "", "", picture))
		}
	}
	return urls
}

// nextSeq is the build's release sequence number (Build says how).
func nextSeq(options BuildOptions, source Source, out string) (int64, error) {
	if options.Seq < 0 {
		return 0, refuse("seq", "%d: a sequence number is 1 or more", options.Seq)
	}
	if options.Seq > 0 {
		return options.Seq, nil
	}
	if options.Registry != "" {
		data, err := os.ReadFile(filepath.Join(options.Registry, "apps", filepath.FromSlash(source.App)+".json"))
		if errors.Is(err, fs.ErrNotExist) {
			return 1, nil
		}
		if err != nil {
			return 0, err
		}
		parsed, err := format.ParseManifest(data, source.App)
		if err != nil {
			return 0, fmt.Errorf("the registry's manifest of %s: %w", source.App, err)
		}
		var highest int64
		for _, release := range parsed.Releases {
			if strings.EqualFold(release.Version, options.Version) {
				return 0, refuse("version", "%s is already in the registry %s (seq %d)", release.Version, options.Registry, release.Seq)
			}
			highest = max(highest, release.Seq)
		}
		return highest + 1, nil
	}
	entries, err := os.ReadDir(out)
	if errors.Is(err, fs.ErrNotExist) {
		return 1, nil
	}
	if err != nil {
		return 0, err
	}
	var highest int64
	others := 0
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(out, entry.Name(), ReleaseFile))
		if err != nil {
			others++
			continue
		}
		var release format.Release
		if format.Decode(ReleaseFile, data, &release) != nil || release.App != source.App || release.Seq < 1 {
			others++
			continue
		}
		if release.Version == options.Version {
			return release.Seq, nil
		}
		highest = max(highest, release.Seq)
	}
	if highest == 0 && others > 0 {
		return 0, refuse("seq", "%s holds builds without a release record of %s: give --seq", out, source.App)
	}
	return highest + 1, nil
}

// checkBuilt reads out/<version>/'s records and checks each file they
// name: its size and SHA-256.
func checkBuilt(ctx context.Context, fsys vfs.FS) error {
	_, release, err := readRecords(ctx, fsys)
	if err != nil {
		return err
	}
	return checkFiles(ctx, fsys, release)
}

// readRecords reads and checks app.json and release.json.
func readRecords(ctx context.Context, fsys vfs.FS) (format.AppRecord, format.Release, error) {
	appData, err := vfs.ReadFile(ctx, fsys, AppFile, vfs.Limit(format.MaxManifest))
	if err != nil {
		return format.AppRecord{}, format.Release{}, err
	}
	app, err := format.ParseAppRecord(appData)
	if err != nil {
		return app, format.Release{}, fmt.Errorf("%s: %w", AppFile, err)
	}
	releaseData, err := vfs.ReadFile(ctx, fsys, ReleaseFile, vfs.Limit(format.MaxManifest))
	if err != nil {
		return app, format.Release{}, err
	}
	release, err := format.ParseRelease(releaseData, app)
	if err != nil {
		return app, release, fmt.Errorf("%s: %w", ReleaseFile, err)
	}
	return app, release, nil
}

// checkFiles checks each file of the release in fsys: its size and
// SHA-256.
func checkFiles(ctx context.Context, fsys vfs.FS, release format.Release) error {
	for name, want := range releaseFiles(release) {
		size, sum, err := hashFile(ctx, fsys, name)
		if err != nil {
			return err
		}
		if size != want.size || sum != want.sha256 {
			return fmt.Errorf("%s: %d bytes, SHA-256 %s; the release record says %d bytes, %s", name, size, sum, want.size, want.sha256)
		}
	}
	return nil
}

type fileSum struct {
	size   int64
	sha256 string
}

// releaseFiles are a release's files by name: archives and pictures.
func releaseFiles(release format.Release) map[string]fileSum {
	files := map[string]fileSum{}
	for _, build := range release.Platforms {
		files[build.File.Name] = fileSum{build.File.Size, build.File.SHA256}
	}
	if release.Media.Icon != nil {
		files[release.Media.Icon.Name] = fileSum{release.Media.Icon.Size, release.Media.Icon.SHA256}
	}
	for _, shot := range release.Media.Screenshots {
		files[shot.File.Name] = fileSum{shot.File.Size, shot.File.SHA256}
	}
	return files
}
