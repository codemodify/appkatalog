package service

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/codemodify/appkatalog/akapi"
	"github.com/codemodify/appkatalog/internal/format"
)

// Runtimes and dependencies (spec 2.5): a runtime is an entry apps need
// and nobody runs (CEF for desktop-web's fat apps); an app's release names
// the runtimes it needs (requires), installed before it when missing and
// removed after the last app needing them, and the runtime's active
// version is shown at its link below the library place (~/.local/lib,
// /usr/local/lib for the system daemon), where the programs needing it
// look.

// editionFor is the For of a runtime App Katalog's own UI needs.
const editionFor = "App Katalog"

// LibraryPlace is the library place of a daemon (spec 2.5): the user's
// ~/.local/lib (%USERPROFILE%\.local\lib), the system daemon's
// /usr/local/lib (%ProgramFiles%\lib).
func LibraryPlace(home string, system bool) string {
	if system {
		if runtime.GOOS == "windows" {
			return filepath.Join(os.Getenv("ProgramFiles"), "lib")
		}
		return "/usr/local/lib"
	}
	if home == "" {
		return ""
	}
	return filepath.Join(home, ".local", "lib")
}

// ParseNeeds reads a need as main.GUIRuntime bakes it: "<id>@<range>"
// or "<id> <range>" ("appkatalog.net/cef@>=156.0.28"); "" is none.
func ParseNeeds(text string) ([]format.Requirement, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, nil
	}
	id, versions, found := strings.Cut(text, "@")
	if !found {
		id, versions, _ = strings.Cut(text, " ")
	}
	if err := format.CheckAppID(id); err != nil {
		return nil, err
	}
	if _, err := format.ParseRange(strings.TrimSpace(versions)); err != nil {
		return nil, err
	}
	return []format.Requirement{{App: id, Versions: strings.TrimSpace(versions)}}, nil
}

// requiresOf is what release needs on this platform.
func (thisRef *Service) requiresOf(release format.Release) []format.Requirement {
	return release.RequiresFor(thisRef.options.GOOS, thisRef.options.GOARCH)
}

// isRuntime says whether an installed app is a runtime (its active
// version's release); under the lock.
func isRuntime(app *installedApp) bool {
	if app == nil {
		return false
	}
	if version, ok := app.Versions[app.Active]; ok {
		return releaseOf(version).Runtime != nil
	}
	for _, version := range app.Versions {
		return releaseOf(version).Runtime != nil
	}
	return false
}

// needers are the installed apps whose active version needs id here, and
// whether App Katalog's own UI does; under the lock.
func (thisRef *Service) needers(id string) (apps []string, edition bool) {
	for other, app := range thisRef.installed.Apps {
		if other == id {
			continue
		}
		version, ok := app.Versions[app.Active]
		if !ok {
			continue
		}
		for _, requirement := range thisRef.requiresOf(releaseOf(version)) {
			if requirement.App == id {
				apps = append(apps, other)
			}
		}
	}
	slices.Sort(apps)
	for _, requirement := range thisRef.options.EditionNeeds {
		edition = edition || requirement.App == id
	}
	return apps, edition
}

// rangesOn are the ranges of id's versions its needers allow, but
// except's (the app being installed, whose own range is checked apart);
// under the lock.
func (thisRef *Service) rangesOn(id, except string) []format.Range {
	var ranges []format.Range
	add := func(requirement format.Requirement) {
		if requirement.App == id {
			if parsed, err := format.ParseRange(requirement.Versions); err == nil {
				ranges = append(ranges, parsed)
			}
		}
	}
	for other, app := range thisRef.installed.Apps {
		if other == id || other == except {
			continue
		}
		if version, ok := app.Versions[app.Active]; ok {
			for _, requirement := range thisRef.requiresOf(releaseOf(version)) {
				add(requirement)
			}
		}
	}
	for _, requirement := range thisRef.options.EditionNeeds {
		add(requirement)
	}
	return ranges
}

// servesAll says whether version is in every range.
func servesAll(version string, ranges []format.Range) bool {
	for _, each := range ranges {
		if !each.Allows(version) {
			return false
		}
	}
	return true
}

// neederTitles are a runtime's needers in words, for the rows; under the
// lock.
func (thisRef *Service) neederTitles(id string) []string {
	apps, edition := thisRef.needers(id)
	var titles []string
	for _, app := range apps {
		titles = append(titles, thisRef.titleOf(app))
	}
	if edition {
		titles = append(titles, editionFor)
	}
	return titles
}

// titleOf is an app's title, else its ID; under the lock.
func (thisRef *Service) titleOf(id string) string {
	lang := thisRef.settings.Language
	if all := thisRef.listings(id); len(all) > 0 {
		if title := all[0].parsed.App.Title.In(lang); title != "" {
			return title
		}
	}
	if app := thisRef.installed.Apps[id]; app != nil && app.App != nil {
		if record, err := format.ParseAppRecord(format.Raw(app.App)); err == nil && record.Title.In(lang) != "" {
			return record.Title.In(lang)
		}
	}
	return id
}

// requiresText is what release needs here in words: "CEF 156.0.28 or
// later"; under the lock.
func (thisRef *Service) requiresText(release format.Release) []string {
	var texts []string
	for _, requirement := range thisRef.requiresOf(release) {
		parsed, _ := format.ParseRange(requirement.Versions)
		texts = append(texts, thisRef.titleOf(requirement.App)+" "+parsed.String())
	}
	return texts
}

// pickRuntime is the version of runtime id to install for an app needing
// want: an installed one first, else the newest a registry lists (the
// subscribed channel's, not yanked or revoked, running here), in want and
// in every other needer's range; under the lock.
func (thisRef *Service) pickRuntime(id, forApp string, want format.Range) (string, error) {
	ranges := append(thisRef.rangesOn(id, forApp), want)
	if app := thisRef.installed.Apps[id]; app != nil {
		versions := installedVersions(app)
		for i := len(versions) - 1; i >= 0; i-- {
			if servesAll(versions[i], ranges) && releaseOf(app.Versions[versions[i]]).Runtime != nil {
				return versions[i], nil
			}
		}
	}
	source, ok := thisRef.source(id)
	if !ok {
		return "", fmt.Errorf("%s: no enabled registry lists it", id)
	}
	if source.parsed.Releases[len(source.parsed.Releases)-1].Runtime == nil {
		return "", refused("%s is not a runtime: an app needs runtimes only", id)
	}
	channel := thisRef.settings.Channel
	if app := thisRef.installed.Apps[id]; app != nil && app.Channel != "" {
		channel = app.Channel
	}
	channels := allowed(source.parsed.App, channel)
	body := source.registry.verified.Body
	for i := len(source.parsed.Releases) - 1; i >= 0; i-- {
		release := source.parsed.Releases[i]
		if !slices.ContainsFunc(release.Channels, func(c string) bool { return slices.Contains(channels, c) }) ||
			yanked(body, id, release.Version) || revokedVersion(body, id, release.Version, "") != "" {
			continue
		}
		if _, err := thisRef.runsHere(release); err != nil {
			continue
		}
		if servesAll(release.Version, ranges) {
			return release.Version, nil
		}
	}
	var words []string
	for _, each := range ranges {
		words = append(words, each.String())
	}
	return "", refused("%s: no version of it runs here in the range needed (%s)", id, strings.Join(words, "; "))
}

// ensureRequires installs what release (of app id) needs here and is
// missing, each as a job of its own, waited for (spec 2.5); one at a
// time, so two apps needing one runtime install it once.
func (thisRef *Service) ensureRequires(ctx context.Context, current *job, id string, release format.Release) error {
	requires := thisRef.requiresOf(release)
	if len(requires) == 0 {
		return nil
	}
	thisRef.depLock.Lock()
	defer thisRef.depLock.Unlock()
	for _, requirement := range requires {
		want, err := format.ParseRange(requirement.Versions)
		if err != nil {
			return refused("%s %s: %v", id, release.Version, err)
		}
		thisRef.lock.Lock()
		dep := thisRef.installed.Apps[requirement.App]
		if dep != nil && dep.Active != "" && want.Allows(dep.Active) && isRuntime(dep) {
			thisRef.lock.Unlock()
			continue
		}
		version, err := thisRef.pickRuntime(requirement.App, id, want)
		title := thisRef.titleOf(requirement.App)
		thisRef.lock.Unlock()
		if err != nil {
			return fmt.Errorf("%s %s needs %s %s: %w", id, release.Version, title, want.String(), err)
		}
		thisRef.jobs.note(current, fmt.Sprintf("%s needs %s %s: installing %s %s first", id, title, want.String(), requirement.App, version))
		if err := thisRef.installFor(ctx, requirement.App, version, id); err != nil {
			return fmt.Errorf("%s %s needs %s %s: %w", id, release.Version, title, want.String(), err)
		}
	}
	return nil
}

// installFor installs (or makes active) a runtime's version for an app
// (or App Katalog), as a job of its own, and waits for it.
func (thisRef *Service) installFor(ctx context.Context, id, version, forApp string) error {
	request := akapi.InstallRequest{ID: id, Version: version, Use: true, For: forApp}
	started := thisRef.jobs.start("install", id, version, func(ctx context.Context, current *job) error {
		return thisRef.install(ctx, current, request, false)
	})
	ended := thisRef.waitJob(ctx, started.ID)
	switch {
	case ended.Phase == akapi.PhaseDone:
		return nil
	case ended.Refused:
		return refused("%s", ended.Error)
	case ended.Error != "":
		return errors.New(ended.Error)
	}
	return fmt.Errorf("%s %s: %s", id, version, ended.Phase)
}

// checkRuntimeVersion refuses making version of a runtime the one in use
// when an installed app (or App Katalog) needs another, but except (the
// app it is installed for, whose new need is its own); under the lock.
func (thisRef *Service) checkRuntimeVersion(id, version, except string) error {
	for _, each := range thisRef.rangesOn(id, except) {
		if !each.Allows(version) {
			apps, edition := thisRef.needers(id)
			who := strings.Join(apps, ", ")
			if edition {
				who = strings.TrimPrefix(who+", "+editionFor, ", ")
			}
			return refused("%s %s: %s needs %s", id, version, who, each.String())
		}
	}
	return nil
}

// checkSwitchNeeds refuses making an app's version active when a runtime
// it needs is missing or out of its range; under the lock.
func (thisRef *Service) checkSwitchNeeds(id string, release format.Release) error {
	for _, requirement := range thisRef.requiresOf(release) {
		want, _ := format.ParseRange(requirement.Versions)
		dep := thisRef.installed.Apps[requirement.App]
		if dep == nil || !want.Allows(dep.Active) {
			return refused("%s %s needs %s %s: install that version again (appkatalog install %s@%s --use) to get it",
				id, release.Version, thisRef.titleOf(requirement.App), want.String(), id, release.Version)
		}
	}
	return nil
}

// linkRuntime shows a runtime's active version at its link below the
// library place, taking away the links it made before elsewhere; under
// the lock. Nothing for an app.
func (thisRef *Service) linkRuntime(id string, app *installedApp) error {
	if !isRuntime(app) {
		return nil
	}
	place := thisRef.options.LibraryPlace
	release := releaseOf(app.Versions[app.Active])
	link := release.LinkFor(thisRef.options.GOOS, thisRef.options.GOARCH)
	var want string
	if link != "" && place != "" {
		if err := format.CheckLink("link", link); err != nil {
			return err
		}
		want = filepath.Join(place, filepath.FromSlash(link))
		for other, each := range thisRef.installed.Apps {
			if other != id && slices.Contains(each.Links, want) {
				return refused("%s: its place %s is %s's", id, want, other)
			}
		}
		if err := thisRef.makeLink(want, thisRef.layout.Version(id, app.Active)); err != nil {
			return err
		}
	}
	for _, old := range app.Links {
		if old != want {
			thisRef.removeLink(old)
		}
	}
	app.Links = nil
	if want != "" {
		app.Links = []string{want}
	}
	return nil
}

// unlinkRuntime takes a runtime's links away; under the lock.
func (thisRef *Service) unlinkRuntime(app *installedApp) {
	for _, link := range app.Links {
		thisRef.removeLink(link)
	}
	app.Links = nil
}

// ours says whether path is a link into appkatalog's apps folder (on
// Windows also a junction, which Go reports irregular).
func (thisRef *Service) ours(path string) bool {
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&(fs.ModeSymlink|fs.ModeIrregular) == 0 {
		return false
	}
	target, err := os.Readlink(path)
	if err != nil {
		return false
	}
	apps := filepath.Clean(thisRef.layout.Apps()) + string(filepath.Separator)
	target = strings.TrimPrefix(target, `\??\`)
	if runtime.GOOS == "windows" {
		return strings.HasPrefix(strings.ToLower(filepath.Clean(target)+string(filepath.Separator)), strings.ToLower(apps))
	}
	return strings.HasPrefix(filepath.Clean(target)+string(filepath.Separator), apps)
}

// makeLink points path at target: a new link renamed over the old one,
// so a program looking finds one or the other, never none; anything at
// path but a link of appkatalog's own is refused.
func (thisRef *Service) makeLink(path, target string) error {
	if _, err := os.Lstat(path); err == nil && !thisRef.ours(path) {
		return refused("%s is there already, and not App Katalog's: it is left as it is", path)
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	fresh := path + ".appkatalog-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	if err := newFolderLink(target, fresh); err != nil {
		return fmt.Errorf("the runtime's link %s: %w", path, err)
	}
	if err := replaceLink(fresh, path); err != nil {
		os.Remove(fresh)
		return fmt.Errorf("the runtime's link %s: %w", path, err)
	}
	return nil
}

// removeLink takes a link of appkatalog's away, and the folders it made
// for it that are left empty, up to the library place.
func (thisRef *Service) removeLink(path string) {
	if !thisRef.ours(path) {
		return
	}
	os.Remove(path)
	place := filepath.Clean(thisRef.options.LibraryPlace)
	for folder := filepath.Dir(path); strings.HasPrefix(folder, place+string(filepath.Separator)); folder = filepath.Dir(folder) {
		if os.Remove(folder) != nil {
			return
		}
	}
}

// unneededRuntimes are the installed runtimes installed for others that
// nothing needs any more; under the lock.
func (thisRef *Service) unneededRuntimes() []string {
	var ids []string
	for id, app := range thisRef.installed.Apps {
		if !app.Auto || !isRuntime(app) {
			continue
		}
		if apps, edition := thisRef.needers(id); len(apps) == 0 && !edition {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

// EnsureEdition starts the installs of what App Katalog's own UI needs
// here and has not (spec 2.5), or gives the ones running.
func (thisRef *Service) EnsureEdition(ctx context.Context) ([]akapi.Job, error) {
	jobs := []akapi.Job{}
	if len(thisRef.options.EditionNeeds) == 0 {
		return jobs, nil
	}
	thisRef.loadNew(ctx)
	for _, requirement := range thisRef.options.EditionNeeds {
		want, _ := format.ParseRange(requirement.Versions)
		thisRef.lock.Lock()
		dep := thisRef.installed.Apps[requirement.App]
		if dep != nil && want.Allows(dep.Active) {
			thisRef.lock.Unlock()
			continue
		}
		running := thisRef.jobs.current(requirement.App)
		thisRef.lock.Unlock()
		if running != "" {
			for _, job := range thisRef.jobs.all() {
				if job.ID == running {
					jobs = append(jobs, job)
				}
			}
			continue
		}
		thisRef.lock.Lock()
		version, err := thisRef.pickRuntime(requirement.App, "", want)
		thisRef.lock.Unlock()
		if err != nil {
			return jobs, fmt.Errorf("App Katalog's desktop UI needs %s %s: %w", requirement.App, want.String(), err)
		}
		request := akapi.InstallRequest{ID: requirement.App, Version: version, Use: true, For: editionFor}
		jobs = append(jobs, thisRef.jobs.start("install", requirement.App, version, func(ctx context.Context, current *job) error {
			return thisRef.install(ctx, current, request, false)
		}))
	}
	return jobs, nil
}

// ensureEditionQuietly is the refresh's: what App Katalog needs, started
// in the background as soon as a registry lists it.
func (thisRef *Service) ensureEditionQuietly(ctx context.Context) {
	if len(thisRef.options.EditionNeeds) == 0 {
		return
	}
	if _, err := thisRef.EnsureEdition(ctx); err != nil {
		thisRef.logf("info", "%v (tried again at the next refresh)", err)
	}
}
