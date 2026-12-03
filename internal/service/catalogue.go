package service

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/codemodify/appkatalog/akapi"
	"github.com/codemodify/appkatalog/internal/format"
	"github.com/codemodify/appkatalog/internal/registry"
	"github.com/codemodify/appkatalog/internal/sign"
)

// listed is an app as one registry lists it.
type listed struct {
	registry *loadedRegistry
	parsed   format.Parsed
}

// listings are the enabled registries listing id, in the registries'
// order; under the lock.
func (thisRef *Service) listings(id string) []listed {
	var found []listed
	for _, state := range thisRef.registries.Registries {
		loaded, ok := thisRef.loaded[state.ID]
		if !ok || !thisRef.registryVisible(state) {
			continue
		}
		if parsed, ok := loaded.manifests[id]; ok {
			found = append(found, listed{registry: loaded, parsed: parsed})
		}
	}
	return found
}

// source is the registry an app's installs and updates come from: its
// source when set and listing it, else the first enabled registry listing
// it; under the lock.
func (thisRef *Service) source(id string) (listed, bool) {
	all := thisRef.listings(id)
	if app, ok := thisRef.installed.Apps[id]; ok && app.Source != "" {
		for _, each := range all {
			if each.registry.state.ID == app.Source {
				return each, true
			}
		}
		return listed{}, false // its source is off or gone: no updates
	}
	if len(all) == 0 {
		return listed{}, false
	}
	return all[0], true
}

// allowed are the channels a subscription to channel takes versions from:
// it and every more stable one (the app's list is most stable first).
func allowed(app format.AppRecord, channel string) []string {
	if channel == "" {
		return app.Channels[:1]
	}
	i := slices.Index(app.Channels, channel)
	if i < 0 {
		return app.Channels[:1]
	}
	return app.Channels[:i+1]
}

// yanked is whether a registry yanked a version.
func yanked(body format.IndexBody, app, version string) bool {
	for _, yank := range body.Yanked {
		if yank.App == app && yank.Version == version {
			return true
		}
	}
	return false
}

// revokedVersion is the reason a registry revoked a version, "" when not.
func revokedVersion(body format.IndexBody, app, version, lang string) string {
	for _, revoked := range body.Revoked.Versions {
		if revoked.App == app && revoked.Version == version {
			if reason := revoked.Reason.In(lang); reason != "" {
				return reason
			}
			return "revoked"
		}
	}
	return ""
}

// runsHere is whether a release has a build for this platform that this
// OS is new enough for, and why not.
func (thisRef *Service) runsHere(release format.Release) (format.Platform, error) {
	build, ok := release.Platforms[thisRef.platform()]
	if !ok {
		var platforms []string
		for platform := range release.Platforms {
			platforms = append(platforms, platform)
		}
		sort.Strings(platforms)
		return build, fmt.Errorf("%s %s has no build for %s (only %s)", release.App, release.Version, thisRef.platform(), strings.Join(platforms, ", "))
	}
	if running := thisRef.options.OSVersion(); !newEnough(running, build.MinOS) {
		return build, fmt.Errorf("%s %s needs %s %s, this is %s", release.App, release.Version, thisRef.options.GOOS, build.MinOS, running)
	}
	return build, nil
}

// latest is the newest version of a listing for a subscription: the
// highest seq in an allowed channel, not yanked, not revoked, running
// here; -1 when none.
func (thisRef *Service) latest(each listed, channel string) int {
	channels := allowed(each.parsed.App, channel)
	body := each.registry.verified.Body
	for i := len(each.parsed.Releases) - 1; i >= 0; i-- {
		release := each.parsed.Releases[i]
		if !slices.ContainsFunc(release.Channels, func(c string) bool { return slices.Contains(channels, c) }) {
			continue
		}
		if yanked(body, release.App, release.Version) || revokedVersion(body, release.App, release.Version, "") != "" {
			continue
		}
		if _, err := thisRef.runsHere(release); err != nil {
			continue
		}
		if release.Runtime != nil && !servesAll(release.Version, thisRef.rangesOn(release.App, "")) {
			continue // a version an installed app's need forbids (spec 2.5)
		}
		return i
	}
	return -1
}

// approvalKeys are the approval keys trusted for a registry: its keyring's
// and the user's own.
func (thisRef *Service) approvalKeys(loaded *loadedRegistry) []sign.Public {
	keys := registry.ApprovalKeys(loaded.verified.Keyring)
	for _, text := range thisRef.settings.ApprovalKeys {
		if key, err := sign.ParseIDPublic(text); err == nil {
			keys = append(keys, key)
		}
	}
	return keys
}

// row is an app's row; under the lock.
func (thisRef *Service) row(id string) (akapi.Row, bool) {
	lang := thisRef.settings.Language
	row := akapi.Row{ID: id}
	all := thisRef.listings(id)
	app, installed := thisRef.installed.Apps[id]
	everyone, forEveryone := thisRef.systemApps()[id]
	if len(all) == 0 && !installed && !forEveryone {
		return row, false
	}
	for _, each := range all {
		row.Registries = append(row.Registries, each.registry.state.ID)
	}
	var record format.AppRecord
	if len(all) > 0 {
		record = all[0].parsed.App
	} else if installed && app.App != nil {
		record, _ = format.ParseAppRecord(format.Raw(app.App))
	} else if forEveryone && everyone.App != nil {
		record, _ = format.ParseAppRecord(format.Raw(everyone.App))
	}
	row.Title, row.Summary, row.Publisher, row.Tags = record.Title.In(lang), record.Summary.In(lang), record.Publisher.ID, record.Tags
	row.PublisherName = record.Publisher.Name.In(lang)
	if row.Publisher == "" {
		row.Publisher, _, _ = format.SplitAppID(id)
	}
	channel := ""
	if installed {
		channel = app.Channel
		row.Policy, row.Hold, row.Active, row.Source = app.Policy, app.Hold, app.Active, app.Source
		row.Installed = installedVersions(app)
	}
	if channel == "" {
		channel = thisRef.settings.Channel
	}
	if source, ok := thisRef.source(id); ok {
		row.Channel = allowed(source.parsed.App, channel)[len(allowed(source.parsed.App, channel))-1]
		if source.registry.expired(thisRef.now()) {
			row.Marks = append(row.Marks, "registry-expired")
		}
		if i := thisRef.latest(source, channel); i >= 0 {
			release := source.parsed.Releases[i]
			row.Latest = release.Version
			if build, ok := release.Platforms[thisRef.platform()]; ok {
				row.Size, row.Unpacked = build.File.Size, build.File.Unpacked
			}
			if !installed {
				main := release.MainCommand()
				row.Command, row.Menu = main.Name, main.Menu != nil
				row.UIs = uisOf(release)
				row.Asks = asksOf(release, lang)
			}
			if !installed || row.Policy != akapi.PolicyHold && app.Versions[app.Active] != nil && release.Seq > app.Versions[app.Active].Seq {
				// what an install or the update takes needs
				row.Needs = thisRef.needsOf(row.Title, release, false)
			}
			row.Approved = registry.Approved(source.parsed.Manifest.Versions[i], release, source.registry.verified.Body.Registry.ID, thisRef.approvalKeys(source.registry))
			if installed && row.Policy != akapi.PolicyHold {
				if active, ok := app.Versions[app.Active]; ok && release.Seq > active.Seq {
					row.Update = true
				}
			}
		}
		if installed {
			body := source.registry.verified.Body
			for version := range app.Versions {
				if revokedVersion(body, id, version, lang) != "" && !slices.Contains(row.Marks, "revoked") {
					row.Marks = append(row.Marks, "revoked")
				}
				if yanked(body, id, version) && !slices.Contains(row.Marks, "yanked") {
					row.Marks = append(row.Marks, "yanked")
				}
			}
		}
	} else if installed {
		row.Marks = append(row.Marks, "source-unavailable")
	}
	row.Icon = thisRef.iconOf(id, all)
	if installed {
		row.Answers = &akapi.Answers{Defaults: app.Defaults, Handlers: app.Handlers, Autostart: app.Autostart}
		if active, ok := app.Versions[app.Active]; ok {
			main := releaseOf(active).MainCommand()
			row.Command, row.Menu = main.Name, main.Menu != nil
			row.UIs = uisOf(releaseOf(active))
		}
	}
	if rules := thisRef.machineRules(); rules != nil {
		if rules.IsRequired(id) {
			row.Marks = append(row.Marks, "required")
		}
		if pinned := rules.PinnedVersion(id); pinned != "" {
			// held there: the system daemon makes it the active one
			row.Marks, row.Hold, row.Update = append(row.Marks, "org-pinned"), pinned, false
		}
	}
	if thisRef.keyState(row.Publisher) == "changed" {
		row.Marks = append(row.Marks, "key-changed")
	}
	if forEveryone && !installed {
		everyoneRow(&row, everyone)
	}
	// runtimes and what an app needs (spec 2.5)
	var shown *format.Release
	if installed {
		if active, ok := app.Versions[app.Active]; ok {
			release := releaseOf(active)
			shown = &release
		}
	}
	if shown == nil {
		if source, ok := thisRef.source(id); ok {
			if i := thisRef.latest(source, channel); i >= 0 {
				shown = &source.parsed.Releases[i]
			} else if n := len(source.parsed.Releases); n > 0 {
				shown = &source.parsed.Releases[n-1]
			}
		}
	}
	if shown != nil && shown.Runtime != nil {
		row.Runtime = true
		row.Command, row.Menu, row.UIs, row.Asks = "", false, nil, nil
		if installed {
			row.NeededBy = thisRef.neederTitles(id)
		}
	} else if shown != nil {
		row.Requires = thisRef.requiresText(*shown)
	}
	row.Job = thisRef.jobs.current(id)
	return row, true
}

// asksOf is what a first install of release asks (spec 6.4): its
// file types and URL schemes whose default is "ask", its autostart.
func asksOf(release format.Release, lang string) *akapi.Asks {
	asks := &akapi.Asks{}
	for _, command := range release.Commands {
		if command.Opens != nil {
			for _, kind := range command.Opens.FileTypes {
				if kind.Default != "ask" {
					continue
				}
				words := kind.Description.In(lang)
				if words == "" {
					words = kind.MIME
				}
				var extensions []string
				for _, extension := range kind.Extensions {
					extensions = append(extensions, "."+extension)
				}
				if len(extensions) > 0 {
					words += " (" + strings.Join(extensions, ", ") + ")"
				}
				asks.FileTypes = append(asks.FileTypes, words)
			}
			for _, scheme := range command.Opens.URLSchemes {
				if scheme.Default == "ask" {
					asks.Schemes = append(asks.Schemes, scheme.Scheme)
				}
			}
		}
		if command.Autostart != nil && command.Autostart.Ask {
			asks.Autostart = true
		}
	}
	if len(asks.FileTypes) == 0 && len(asks.Schemes) == 0 && !asks.Autostart {
		return nil
	}
	return asks
}

// iconOf is an app's icon: the active version's, else the newest
// release's that has one, else its listing's; under the lock.
func (thisRef *Service) iconOf(id string, all []listed) string {
	if app, ok := thisRef.installed.Apps[id]; ok {
		if active, ok := app.Versions[app.Active]; ok && active.Icon != "" {
			return active.Icon
		}
	}
	for _, each := range all {
		for i := len(each.parsed.Releases) - 1; i >= 0; i-- {
			if icon := each.parsed.Releases[i].Media.Icon; icon != nil {
				return icon.SHA256
			}
		}
		for _, entry := range each.registry.listing.Apps {
			if entry.ID == id && entry.Icon != nil {
				return entry.Icon.SHA256
			}
		}
	}
	return ""
}

func installedVersions(app *installedApp) []string {
	var versions []string
	for version := range app.Versions {
		versions = append(versions, version)
	}
	sort.Slice(versions, func(i, j int) bool { return app.Versions[versions[i]].Seq < app.Versions[versions[j]].Seq })
	return versions
}

// knownIDs are every app a registry lists or that is installed; under the
// lock.
func (thisRef *Service) knownIDs() []string {
	seen := map[string]bool{}
	for _, state := range thisRef.registries.Registries {
		if loaded, ok := thisRef.loaded[state.ID]; ok && thisRef.registryVisible(state) {
			for id := range loaded.manifests {
				seen[id] = true
			}
		}
	}
	for id := range thisRef.installed.Apps {
		seen[id] = true
	}
	for id := range thisRef.systemApps() {
		seen[id] = true
	}
	ids := make([]string, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// hidden is whether a row is never listed: App Katalog itself (Settings'
// About and the CLI's self show it) and a runtime (it comes with what
// needs it: an app's details and About show it; spec 2.5).
func (thisRef *Service) hidden(row akapi.Row) bool {
	return row.Runtime || row.ID == thisRef.options.SelfApp && row.ID != ""
}

// Catalogue is the merged list (spec 6.3).
func (thisRef *Service) Catalogue(ctx context.Context, filter akapi.Filter) ([]akapi.Row, error) {
	thisRef.loadNew(ctx)
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	words := strings.Fields(strings.ToLower(filter.Words))
	rows := []akapi.Row{}
	for _, id := range thisRef.knownIDs() {
		row, ok := thisRef.row(id)
		if !ok {
			continue
		}
		if filter.Installed && len(row.Installed) == 0 || filter.Updates && !row.Update ||
			filter.Registry != "" && !slices.Contains(row.Registries, filter.Registry) {
			continue
		}
		if thisRef.hidden(row) {
			continue // App Katalog itself and runtimes are never apps of its list (the owner, 2026-12-03)
		}
		text := strings.ToLower(row.ID + " " + row.Title + " " + row.Summary + " " + strings.Join(row.Tags, " "))
		if !slices.ContainsFunc(words, func(word string) bool { return !strings.Contains(text, word) }) {
			rows = append(rows, row)
		}
	}
	return rows, nil
}

// Find is the full IDs a name names.
func (thisRef *Service) Find(_ context.Context, name string) ([]string, error) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	found := []string{}
	for _, id := range thisRef.knownIDs() {
		if id == name {
			return []string{id}, nil
		}
		if _, base, err := format.SplitAppID(id); err == nil && base == name {
			found = append(found, id)
		}
	}
	return found, nil
}

// App is an app's details.
func (thisRef *Service) App(_ context.Context, id string) (akapi.Details, error) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	row, ok := thisRef.row(id)
	if !ok {
		return akapi.Details{}, fmt.Errorf("no app %s in the registries or installed", id)
	}
	lang := thisRef.settings.Language
	details := akapi.Details{Row: row, Versions: []akapi.VersionInfo{}, Key: thisRef.keyState(row.Publisher)}
	if pin := thisRef.trust.Publishers[row.Publisher]; pin != nil {
		details.Trust = publisherRow(row.Publisher, pin)
	} else {
		details.Trust = akapi.Publisher{Keys: []akapi.Key{}}
		details.Trust.Proof, _ = format.ProofURL(row.Publisher)
		if check, ok := thisRef.proofChecks[row.Publisher]; ok {
			details.Trust.Checked, details.Trust.ProofError = check.checked, check.problem
			_, _, details.Trust.Places = placeRows(row.Publisher, check.places, false)
		}
	}
	thisRef.checkProofLater(row.Publisher) // never read: read it now, in the background
	app := thisRef.installed.Apps[id]
	seen := map[string]bool{}
	if source, ok := thisRef.source(id); ok {
		record := source.parsed.App
		details.Description, details.Links, details.Channels = record.Description.In(lang), record.Links, record.Channels
		details.DescriptionHTML = pictureHTML(details.Description)
		if record.License != nil {
			details.License, details.LicenseURL = record.License.SPDX, record.License.URL
		}
		body := source.registry.verified.Body
		for i, release := range source.parsed.Releases {
			info := akapi.VersionInfo{Version: release.Version, Seq: release.Seq, Channels: release.Channels, Published: release.Published,
				State: "available", Yanked: yanked(body, id, release.Version), Revoked: revokedVersion(body, id, release.Version, lang),
				Notes: release.Notes.In(lang)}
			info.NotesHTML = pictureHTML(info.Notes)
			info.Approved = registry.Approved(source.parsed.Manifest.Versions[i], release, body.Registry.ID, thisRef.approvalKeys(source.registry))
			if build, err := thisRef.runsHere(release); err == nil {
				info.Runs, info.Size = true, build.File.Size
			}
			thisRef.versionState(id, app, &info)
			details.Versions = append(details.Versions, info)
			seen[release.Version] = true
			if i == len(source.parsed.Releases)-1 {
				for _, folders := range [][]string{release.Data["*"], release.Data[thisRef.options.GOOS]} {
					for _, folder := range folders {
						if path := thisRef.expandData(folder); path != "" {
							details.Data = append(details.Data, path)
						}
					}
				}
				details.Permissions = release.Permissions
				for _, shot := range release.Media.Screenshots {
					details.Screenshots = append(details.Screenshots, akapi.Picture{Media: shot.File.SHA256, Caption: shot.Caption.In(lang),
						Width: shot.File.Width, Height: shot.File.Height})
				}
			}
		}
	}
	if app != nil {
		for _, version := range installedVersions(app) {
			if seen[version] {
				continue
			}
			info := akapi.VersionInfo{Version: version, Seq: app.Versions[version].Seq, Runs: true}
			thisRef.versionState(id, app, &info)
			details.Versions = append(details.Versions, info)
		}
		sort.Slice(details.Versions, func(i, j int) bool { return details.Versions[i].Seq < details.Versions[j].Seq })
	}
	details.DataSize = thisRef.dataSize(details.Data)
	for _, pin := range thisRef.pins.Pins {
		if pin.App == id {
			details.Pins = append(details.Pins, thisRef.pinRow(pin))
		}
	}
	return details, nil
}

func (thisRef *Service) versionState(id string, app *installedApp, info *akapi.VersionInfo) {
	if app == nil {
		return
	}
	if _, ok := app.Versions[info.Version]; ok {
		info.State = "installed"
		info.Folder = thisRef.layout.Version(id, info.Version)
		if app.Active == info.Version {
			info.State = "active"
		}
	}
}
