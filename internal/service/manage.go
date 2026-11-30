package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/codemodify/appkatalog/akapi"
	"github.com/codemodify/appkatalog/internal/format"
	"github.com/codemodify/appkatalog/internal/launch"
)

// Update starts an update job for each app asked (every installed one
// with All) that has an update and is not held.
func (thisRef *Service) Update(_ context.Context, request akapi.UpdateRequest) ([]akapi.Job, error) {
	thisRef.lock.Lock()
	ids := request.IDs
	if request.All {
		ids = nil
		for id := range thisRef.installed.Apps {
			ids = append(ids, id)
		}
		slices.Sort(ids)
	}
	var todo []string
	for _, id := range ids {
		app, ok := thisRef.installed.Apps[id]
		if !ok {
			thisRef.lock.Unlock()
			return nil, thisRef.notInstalled(id)
		}
		if app.Policy == akapi.PolicyHold && !request.All {
			thisRef.lock.Unlock()
			return nil, fmt.Errorf("%s is held at %s: no updates until its policy changes (appkatalog policy %s notify)", id, app.Hold, id)
		}
		if row, ok := thisRef.row(id); ok && row.Update {
			todo = append(todo, id)
		}
	}
	thisRef.lock.Unlock()
	jobs := []akapi.Job{}
	for _, id := range todo {
		jobs = append(jobs, thisRef.jobs.start("update", id, "", func(ctx context.Context, current *job) error {
			return thisRef.install(ctx, current, akapi.InstallRequest{ID: id}, true)
		}))
	}
	return jobs, nil
}

// autoUpdate starts updates for the apps whose policy is auto, inside the
// fleet's update window (the owner, 2026-11-19: manual updates at any
// time); it gives how long until the window opens, 0 inside it.
func (thisRef *Service) autoUpdate(ctx context.Context) time.Duration {
	if wait := thisRef.updateWait(); wait > 0 {
		return wait
	}
	thisRef.lock.Lock()
	var ids []string
	for id, app := range thisRef.installed.Apps {
		if app.Policy == akapi.PolicyAuto {
			if row, ok := thisRef.row(id); ok && row.Update && row.Job == "" {
				ids = append(ids, id)
			}
		}
	}
	thisRef.lock.Unlock()
	if len(ids) > 0 && ctx.Err() == nil {
		thisRef.Update(ctx, akapi.UpdateRequest{IDs: ids})
	}
	return 0
}

// updateWait is how long automatic updates wait for the fleet's window.
func (thisRef *Service) updateWait() time.Duration {
	if rules := thisRef.machineRules(); rules != nil {
		return rules.UpdateWait(thisRef.now())
	}
	return 0
}

// SetActive switches the active version at once (no download). Making an
// older version active holds updates at it (spec 4.3, filled in: the
// "Keep using" answer).
func (thisRef *Service) SetActive(_ context.Context, request akapi.SetActiveRequest) (akapi.SetActiveResult, error) {
	held, err := thisRef.switchTo(request.ID, request.Version, true)
	if err != nil {
		return akapi.SetActiveResult{}, err
	}
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	row, _ := thisRef.row(request.ID)
	return akapi.SetActiveResult{Row: row, Held: held}, nil
}

// switchTo makes an installed version active; hold sets the hold when it
// is older than the newest installed. It reports whether it held.
func (thisRef *Service) switchTo(id, version string, hold bool) (bool, error) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	app, ok := thisRef.installed.Apps[id]
	if !ok {
		return false, thisRef.notInstalled(id)
	}
	target, ok := app.Versions[version]
	if !ok {
		return false, fmt.Errorf("%s %s is not installed (installed: %s)", id, version, strings.Join(installedVersions(app), ", "))
	}
	previous := app.Active
	if release := releaseOf(target); release.Runtime != nil {
		if err := thisRef.checkRuntimeVersion(id, version, ""); err != nil {
			return false, err
		}
	} else if err := thisRef.checkSwitchNeeds(id, release); err != nil {
		return false, err
	}
	if err := thisRef.writeActive(id, version); err != nil {
		return false, err
	}
	app.Active = version
	if err := thisRef.linkRuntime(id, app); err != nil {
		thisRef.writeActive(id, previous)
		app.Active = previous
		return false, err
	}
	held := false
	if hold {
		newest := true
		for _, other := range app.Versions {
			if other.Seq > target.Seq {
				newest = false
			}
		}
		if !newest {
			app.Policy, app.Hold, held = akapi.PolicyHold, version, true
		} else if app.Policy == akapi.PolicyHold {
			app.Policy, app.Hold = thisRef.settings.Policy, ""
		}
	}
	thisRef.desktopFor(app)
	if err := thisRef.save("installed.json"); err != nil {
		thisRef.writeActive(id, previous)
		app.Active = previous
		return false, err
	}
	return held, nil
}

// Remove starts a job removing a version or the whole app (spec 5.3).
func (thisRef *Service) Remove(_ context.Context, request akapi.RemoveRequest) (akapi.Job, error) {
	thisRef.lock.Lock()
	app, ok := thisRef.installed.Apps[request.ID]
	thisRef.lock.Unlock()
	if !ok {
		return akapi.Job{}, thisRef.notInstalled(request.ID)
	}
	if request.Version != "" {
		if _, ok := app.Versions[request.Version]; !ok {
			return akapi.Job{}, fmt.Errorf("%s %s is not installed", request.ID, request.Version)
		}
	}
	thisRef.lock.Lock()
	if isRuntime(app) && request.Version == "" {
		apps, edition := thisRef.needers(request.ID)
		if len(apps) > 0 {
			var titles []string
			for _, other := range apps {
				titles = append(titles, thisRef.titleOf(other))
			}
			thisRef.lock.Unlock()
			return akapi.Job{}, refused("%s is needed by %s: it goes when they do", request.ID, strings.Join(titles, ", "))
		}
		if edition && !request.Leaving {
			thisRef.lock.Unlock()
			return akapi.Job{}, refused("%s is needed by App Katalog's desktop UI: it goes with App Katalog (appkatalog uninstall)", request.ID)
		}
	}
	thisRef.lock.Unlock()
	if rules := thisRef.machineRules(); rules != nil {
		denied := rules.Denied(request.ID, request.Version, false) != ""
		if !denied && (rules.IsRequired(request.ID) && (request.Version == "" || request.Version == app.Active) ||
			request.Version != "" && rules.PinnedVersion(request.ID) == request.Version || request.Version == "" && rules.PinnedVersion(request.ID) != "") {
			return akapi.Job{}, refused("%s is required by your organisation's policy: it stays", request.ID)
		}
	}
	return thisRef.jobs.start("remove", request.ID, request.Version, func(ctx context.Context, current *job) error {
		thisRef.jobs.phase(current, akapi.PhaseLink)
		return thisRef.remove(current, request)
	}), nil
}

func (thisRef *Service) remove(current *job, request akapi.RemoveRequest) error {
	if err := thisRef.removeOne(current, request); err != nil || request.Version != "" {
		return err
	}
	// the runtimes installed for others that nothing needs now (spec 2.5)
	thisRef.lock.Lock()
	unneeded := thisRef.unneededRuntimes()
	thisRef.lock.Unlock()
	var err error
	for _, id := range unneeded {
		if removeErr := thisRef.removeOne(current, akapi.RemoveRequest{ID: id}); removeErr != nil {
			err = errors.Join(err, fmt.Errorf("%s, which nothing needs now: %w", id, removeErr))
			continue
		}
		thisRef.jobs.note(current, "removed "+id+": nothing installed needs it now")
	}
	return err
}

func (thisRef *Service) removeOne(current *job, request akapi.RemoveRequest) error {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	app, ok := thisRef.installed.Apps[request.ID]
	if !ok {
		return thisRef.notInstalled(request.ID)
	}
	for _, pin := range thisRef.pins.Pins {
		if pin.App == request.ID && (request.Version == "" || pin.Version == request.Version) {
			thisRef.jobs.note(current, fmt.Sprintf("%s %s stays pinned in %s: commands started there fail until it is installed again or unpinned", pin.App, pin.Version, pin.Dir))
		}
	}
	if request.Version != "" && len(app.Versions) > 1 {
		version := request.Version
		if app.Active == version {
			// the CLI's answer to "which next": the highest seq left (spec 5.3)
			next := ""
			for _, other := range installedVersions(app) {
				if other != version {
					next = other
				}
			}
			if err := thisRef.writeActive(request.ID, next); err != nil {
				return err
			}
			app.Active = next
			thisRef.jobs.note(current, fmt.Sprintf("%s %s is active now", request.ID, next))
			thisRef.desktopFor(app)
			if err := thisRef.linkRuntime(request.ID, app); err != nil {
				thisRef.jobs.note(current, err.Error())
			}
		}
		thisRef.stopApp(current, request.ID, thisRef.layout.Version(request.ID, version))
		removed := app.Versions[version]
		delete(app.Versions, version)
		if app.Hold == version {
			app.Policy, app.Hold = thisRef.settings.Policy, ""
		}
		if err := thisRef.pruneCommands(app); err != nil {
			app.Versions[version] = removed
			return err
		}
		if err := thisRef.save("installed.json"); err != nil {
			app.Versions[version] = removed
			return err
		}
		return thisRef.removeFolder(thisRef.layout.Version(request.ID, version))
	}
	// the whole app: its programs stopped, entries, shims, every version, its folder; data when asked
	thisRef.stopApp(current, request.ID, thisRef.layout.App(request.ID))
	var data []string
	if request.Data {
		data = thisRef.dataFolders(app)
	}
	if thisRef.options.Desktop != nil {
		thisRef.options.Desktop.Remove(app.Desktop)
	}
	app.Desktop = nil
	thisRef.unlinkRuntime(app)
	saved := app.Versions
	app.Versions = map[string]*installedVersion{}
	thisRef.pruneCommands(app)
	app.Versions = saved
	delete(thisRef.installed.Apps, request.ID)
	if err := thisRef.save("installed.json"); err != nil {
		thisRef.installed.Apps[request.ID] = app
		return err
	}
	err := thisRef.removeFolder(thisRef.layout.App(request.ID))
	removeEmptyParents(filepath.Dir(thisRef.layout.App(request.ID)), thisRef.layout.Apps())
	for _, folder := range data {
		if removeErr := os.RemoveAll(folder); removeErr != nil {
			err = errors.Join(err, removeErr)
		} else {
			thisRef.jobs.note(current, "removed "+folder)
		}
	}
	return err
}

// removeFolder removes a folder; on Windows, where a running program's
// files can't be deleted, it is moved into staging and removed at the
// next start.
func (thisRef *Service) removeFolder(folder string) error {
	if err := os.RemoveAll(folder); err != nil {
		aside := filepath.Join(thisRef.layout.Staging(), "trash-"+filepath.Base(folder)+"-"+thisRef.now().Format("20060102T150405.000000000"))
		if renameErr := os.Rename(folder, aside); renameErr != nil {
			return err
		}
	}
	return nil
}

func removeEmptyParents(folder, stop string) {
	for folder != stop && strings.HasPrefix(folder, stop) {
		if os.Remove(folder) != nil {
			return
		}
		folder = filepath.Dir(folder)
	}
}

// dataFolders are the app's declared data folders on this OS, as paths.
func (thisRef *Service) dataFolders(app *installedApp) []string {
	home := thisRef.options.Home
	if home == "" {
		return nil // no home (the system daemon): no data folders
	}
	seen := map[string]bool{}
	var folders []string
	for _, version := range app.Versions {
		release := releaseOf(version)
		for _, folder := range append(release.Data["*"], release.Data[thisRef.options.GOOS]...) {
			if format.CheckDataFolder("data", folder) != nil {
				continue
			}
			path := filepath.Join(home, filepath.FromSlash(strings.TrimPrefix(folder, "{home}/")))
			if !seen[path] {
				seen[path] = true
				folders = append(folders, path)
			}
		}
	}
	return folders
}

// SetPolicy sets an app's update policy.
func (thisRef *Service) SetPolicy(_ context.Context, request akapi.PolicyRequest) (akapi.Row, error) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	app, ok := thisRef.installed.Apps[request.ID]
	if !ok {
		return akapi.Row{}, thisRef.notInstalled(request.ID)
	}
	switch request.Policy {
	case akapi.PolicyNotify, akapi.PolicyAuto:
		app.Policy, app.Hold = request.Policy, ""
	case akapi.PolicyHold:
		hold := request.Hold
		if hold == "" {
			hold = app.Active
		}
		if _, ok := app.Versions[hold]; !ok {
			return akapi.Row{}, fmt.Errorf("%s %s is not installed", request.ID, hold)
		}
		app.Policy, app.Hold = akapi.PolicyHold, hold
	default:
		return akapi.Row{}, fmt.Errorf("the policy %q: notify, auto or hold", request.Policy)
	}
	if err := thisRef.save("installed.json"); err != nil {
		return akapi.Row{}, err
	}
	row, _ := thisRef.row(request.ID)
	return row, nil
}

// SetChannel subscribes an app to a channel.
func (thisRef *Service) SetChannel(_ context.Context, request akapi.ChannelRequest) (akapi.Row, error) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	app, ok := thisRef.installed.Apps[request.ID]
	if !ok {
		return akapi.Row{}, thisRef.notInstalled(request.ID)
	}
	if source, ok := thisRef.source(request.ID); ok && !slices.Contains(source.parsed.App.Channels, request.Channel) {
		return akapi.Row{}, fmt.Errorf("%s has no channel %q (its channels: %s)", request.ID, request.Channel, strings.Join(source.parsed.App.Channels, ", "))
	}
	app.Channel = request.Channel
	if err := thisRef.save("installed.json"); err != nil {
		return akapi.Row{}, err
	}
	row, _ := thisRef.row(request.ID)
	return row, nil
}

// SetSource sets the registry an app's updates follow.
func (thisRef *Service) SetSource(_ context.Context, request akapi.SourceRequest) (akapi.Row, error) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	app, ok := thisRef.installed.Apps[request.ID]
	if !ok {
		return akapi.Row{}, thisRef.notInstalled(request.ID)
	}
	if _, err := thisRef.findRegistry(request.Registry); err != nil {
		return akapi.Row{}, err
	}
	app.Source = request.Registry
	if err := thisRef.save("installed.json"); err != nil {
		return akapi.Row{}, err
	}
	row, _ := thisRef.row(request.ID)
	return row, nil
}

// Settings are the user's settings.
func (thisRef *Service) Settings(context.Context) (akapi.Settings, error) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	return thisRef.settings, nil
}

// SetSettings changes the user's settings.
func (thisRef *Service) SetSettings(_ context.Context, settings akapi.Settings) (akapi.Settings, error) {
	settings = withDefaults(settings)
	switch {
	case settings.Install != "signed" && settings.Install != "approved":
		return akapi.Settings{}, fmt.Errorf("install %q: signed or approved", settings.Install)
	case settings.Yanked != "allow-explicit" && settings.Yanked != "refuse":
		return akapi.Settings{}, fmt.Errorf("yanked %q: allow-explicit or refuse", settings.Yanked)
	case settings.KeyChange != "ask" && settings.KeyChange != "refuse":
		return akapi.Settings{}, fmt.Errorf("key_change %q: ask or refuse", settings.KeyChange)
	case settings.Vouched != "fallback" && settings.Vouched != "off":
		return akapi.Settings{}, fmt.Errorf("vouched %q: fallback or off", settings.Vouched)
	case settings.Policy != akapi.PolicyNotify && settings.Policy != akapi.PolicyAuto:
		return akapi.Settings{}, fmt.Errorf("policy %q: notify or auto", settings.Policy)
	}
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	thisRef.settings = thisRef.clamp(settings) // never looser than the brand's policy
	return thisRef.settings, thisRef.save("settings.json")
}

// Storage is the sizes of the apps and the cache.
func (thisRef *Service) Storage(context.Context) (akapi.Storage, error) {
	apps, _ := folderSize(thisRef.layout.Apps())
	cache, _ := folderSize(thisRef.layout.Cache())
	return akapi.Storage{Apps: apps, Cache: cache, Old: thisRef.oldVersions()}, nil
}

// ClearCache empties the download and picture cache (the registries'
// copies stay: they are the last good state).
func (thisRef *Service) ClearCache(ctx context.Context) (akapi.Storage, error) {
	thisRef.lock.Lock()
	for _, folder := range []string{"downloads", "media"} {
		os.RemoveAll(filepath.Join(thisRef.layout.Cache(), folder))
	}
	thisRef.changed()
	thisRef.lock.Unlock()
	return thisRef.Storage(ctx)
}

// Doctor checks the daemon's side: its folders, the shim, the registries.
func (thisRef *Service) Doctor(context.Context) (akapi.Doctor, error) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	doctor := akapi.Doctor{Root: thisRef.layout.Root}
	// the suite's one layout (2026-11-26): what stays at the stable path,
	// the state and the cache in the data folder, and an old folder left
	// beside a new one (the move never overwrites)
	for _, folder := range []struct{ name, path string }{
		{"folder (bin, apps)", thisRef.layout.Root},
		{"state", thisRef.layout.State()},
		{"cache", thisRef.layout.Cache()},
	} {
		_, err := os.Stat(folder.path)
		doctor.Checks = append(doctor.Checks, akapi.DoctorCheck{Name: folder.name, OK: err == nil, Text: folder.path})
	}
	for _, pair := range [][2]string{{"state", thisRef.layout.State()}, {"cache", thisRef.layout.Cache()}} {
		old, now := pair[0], pair[1]
		path := filepath.Join(thisRef.layout.Root, old)
		if _, err := os.Stat(path); err == nil && filepath.Clean(path) != filepath.Clean(now) {
			doctor.Checks = append(doctor.Checks, akapi.DoctorCheck{Name: "old " + old, OK: false,
				Text: path + " left beside the moved one: not used, remove it once checked"})
		}
	}
	_, err := os.Stat(thisRef.shimProgram())
	doctor.Checks = append(doctor.Checks, akapi.DoctorCheck{Name: "shim", OK: err == nil, Text: thisRef.shimProgram()})
	for _, registry := range thisRef.registries.Registries {
		row := thisRef.registryRow(registry)
		text := fmt.Sprintf("%s: serial %d, refreshed %s, expires %s", row.URL, row.Serial, row.Refreshed, row.Expires)
		if row.Problem != "" {
			text += "; " + row.Problem
		}
		doctor.Checks = append(doctor.Checks, akapi.DoctorCheck{Name: "registry " + row.ID, OK: row.Problem == "", Text: text})
	}
	return doctor, nil
}

// Pins are the folder pins appkatalog wrote.
func (thisRef *Service) Pins(context.Context) ([]akapi.Pin, error) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	pins := []akapi.Pin{}
	for _, pin := range thisRef.pins.Pins {
		pins = append(pins, thisRef.pinRow(pin))
	}
	return pins, nil
}

func (thisRef *Service) pinRow(pin pinRecord) akapi.Pin {
	row := akapi.Pin{Dir: pin.Dir, App: pin.App, Version: pin.Version}
	if app, ok := thisRef.installed.Apps[pin.App]; ok {
		_, row.Installed = app.Versions[pin.Version]
	}
	return row
}

// Pin pins an app's version in a folder: its .appkatalog-pins gets (or
// changes) the app's line; the folder is recorded.
func (thisRef *Service) Pin(_ context.Context, request akapi.PinRequest) (akapi.Pin, error) {
	if err := format.CheckAppID(request.App); err != nil {
		return akapi.Pin{}, err
	}
	if err := format.CheckVersion(request.Version); err != nil {
		return akapi.Pin{}, err
	}
	if !filepath.IsAbs(request.Dir) {
		return akapi.Pin{}, fmt.Errorf("%q: the folder is given as an absolute path", request.Dir)
	}
	dir := filepath.Clean(request.Dir)
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return akapi.Pin{}, fmt.Errorf("%s is not a folder", dir)
	}
	if err := editPins(dir, request.App, request.Version); err != nil {
		return akapi.Pin{}, err
	}
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	record := pinRecord{Dir: dir, App: request.App, Version: request.Version}
	thisRef.pins.Pins = slices.DeleteFunc(thisRef.pins.Pins, func(pin pinRecord) bool { return pin.Dir == dir && pin.App == request.App })
	thisRef.pins.Pins = append(thisRef.pins.Pins, record)
	return thisRef.pinRow(record), thisRef.save("pins.json")
}

// Unpin takes an app's line out of a folder's .appkatalog-pins (the file
// removed when nothing but blank lines is left).
func (thisRef *Service) Unpin(_ context.Context, request akapi.UnpinRequest) ([]akapi.Pin, error) {
	dir := filepath.Clean(request.Dir)
	if !filepath.IsAbs(dir) {
		return nil, fmt.Errorf("%q: the folder is given as an absolute path", request.Dir)
	}
	if err := editPins(dir, request.App, ""); err != nil {
		return nil, err
	}
	thisRef.lock.Lock()
	thisRef.pins.Pins = slices.DeleteFunc(thisRef.pins.Pins, func(pin pinRecord) bool { return pin.Dir == dir && pin.App == request.App })
	err := thisRef.save("pins.json")
	thisRef.lock.Unlock()
	if err != nil {
		return nil, err
	}
	return thisRef.Pins(context.Background())
}

// editPins sets the app's line in dir's pin file to version ("" removes
// it), keeping every other line as it is.
func editPins(dir, app, version string) error {
	path := filepath.Join(dir, launch.PinFile)
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if len(data) > launch.MaxPinFile {
		return fmt.Errorf("%s is larger than %d bytes", path, launch.MaxPinFile)
	}
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	if len(data) == 0 {
		lines = nil
	}
	pinned := map[int]bool{}
	for _, pin := range launch.ParsePins(data) {
		if pin.App == app {
			pinned[pin.Line-1] = true
		}
	}
	var out []string
	written := false
	for i, line := range lines {
		if pinned[i] {
			if version != "" && !written {
				out = append(out, app+" "+version)
				written = true
			}
			continue
		}
		out = append(out, line)
	}
	if version != "" && !written {
		out = append(out, app+" "+version)
	}
	if strings.TrimSpace(strings.Join(out, "")) == "" {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	return writeFile(path, []byte(strings.Join(out, "\n")+"\n"), 0o644)
}

// notInstalled is the error for an app the person has not installed: one
// installed for everyone says only an administrator changes it.
func (thisRef *Service) notInstalled(id string) error {
	if why := thisRef.forEveryoneOnly(id); why != "" {
		return refused("%s", why)
	}
	return fmt.Errorf("%s is not installed", id)
}
