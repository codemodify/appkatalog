package main

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"slices"
	"sort"
	"strings"

	"github.com/codemodify/appkatalog/akapi"
	colors "goframework.io/terminal-colors"
	ui "goframework.io/terminal-ui"
	widgets "goframework.io/terminal-ui-widgets"
	"goframework.io/terminal-ui-widgets/markdown"
)

// decodePNG reads a picture the daemon made (Media: always a PNG).
func decodePNG(data []byte) (image.Image, error) { return png.Decode(bytes.NewReader(data)) }

// details is the details window (spec 6.4) as a dialog over the list, in
// agoratool's look as the page has it (the owner, 2026-11-22): the app's
// icon, its title, "by" its publisher and its install line, with Install
// or Update at the right; its job's progress; then two tabs, Overview (the
// publisher, the registries, the key among the facts) and Versions. Open
// and Remove… are not in the head: Open is the row's (and Ctrl+Enter),
// removing each version's Remove (and Delete).
type details struct {
	view   *view
	id     string
	data   akapi.Details
	loaded bool
	dialog *widgets.Dialog

	icon      *widgets.Image
	tile      *widgets.Label // the letter tile while the icon loads, or when there is none
	iconBox   *ui.Flex
	appTitle  *widgets.Label
	publisher *widgets.Label
	main      *widgets.Button // Install <size>, Update to <v>
	phase     *widgets.Label
	bar       *widgets.ProgressBar
	cancelJob *widgets.Button
	progress  *ui.Flex
	failure   *widgets.Label
	retry     *widgets.Button
	failed    *ui.Flex
	tabs      *widgets.Tabs

	// Overview
	summary     *widgets.Label
	description *markdown.Markdown
	shots       *ui.Flex
	shotIDs     []string
	permissions *widgets.Label
	dataLabel   *widgets.Label
	facts       *ui.Flex // the publisher, the app, the licence, the links, the registries
	factsShown  string   // what facts shows, so a refresh keeps its buttons
	keyButtons  *ui.Flex

	// Versions
	channel     *widgets.SelectField
	channels    []string
	source      *widgets.SelectField
	sources     []string
	policyBox   *ui.Flex
	policy      *widgets.RadioGroup
	policyHold  string // the version "Hold at" holds at
	allChannels *widgets.Checkbox
	versionList *ui.Flex
	versionRows map[string]*versionRow
	setting     bool // the fields are being set to the daemon's, not chosen
}

// openDetails opens an app's details over the list.
func (thisRef *view) openDetails(id string) *details {
	if thisRef.details != nil {
		thisRef.details.dialog.Close()
	}
	made := &details{view: thisRef, id: id, versionRows: map[string]*versionRow{}}
	for _, row := range thisRef.rows {
		if row.ID == id {
			made.data.Row = row
		}
	}
	made.show()
	thisRef.details = made
	made.reload()
	return made
}

func (thisRef *details) show() {
	view := thisRef.view
	// the head: the icon, the title, "by" the publisher
	thisRef.tile = widgets.NewLabel(" " + strings.ToUpper(firstLetter(titleOf(thisRef.data.Row))) + " ")
	thisRef.tile.SetTone(widgets.ToneAccent)
	thisRef.icon = widgets.NewImage(nil)
	thisRef.icon.SetWidth(ui.Cells(6))
	thisRef.icon.SetHeight(ui.Cells(3))
	thisRef.icon.SetHidden(true)
	thisRef.iconBox = ui.Column(thisRef.tile, thisRef.icon)
	thisRef.iconBox.SetWidth(ui.Cells(6))
	thisRef.appTitle = widgets.NewLabel(titleOf(thisRef.data.Row))
	thisRef.appTitle.SetTextStyle(ui.Style{Attributes: colors.Bold})
	thisRef.publisher = widgets.NewLabel("")
	thisRef.publisher.SetTone(widgets.ToneMuted)
	// (no install line: the row has it; the owner, 2026-11-22)
	names := ui.Column(thisRef.appTitle, thisRef.publisher)
	names.SetWidth(ui.Fill(1))
	// the app's action at the right: Install or Update; its job under the head
	thisRef.main = widgets.NewButton("Install", thisRef.mainPressed)
	head := ui.Row(thisRef.iconBox, names, thisRef.main)
	head.SetGap(2)

	thisRef.phase = widgets.NewLabel("")
	thisRef.bar = widgets.NewProgressBar()
	thisRef.bar.SetWidth(ui.Cells(20))
	thisRef.cancelJob = widgets.NewButton("Cancel", func() {
		if job := view.jobFor(thisRef.id); job != nil && !job.Over() {
			view.cancel(job.ID)
		}
	})
	thisRef.progress = ui.Row(thisRef.phase, thisRef.bar, thisRef.cancelJob)
	thisRef.progress.SetGap(2)
	thisRef.progress.SetHidden(true)
	thisRef.failure = widgets.NewLabel("")
	thisRef.failure.SetTone(widgets.ToneDanger)
	thisRef.failure.SetWrap(true)
	thisRef.failure.SetWidth(ui.Fill(1))
	thisRef.retry = widgets.NewButton("Retry", func() {
		if job := view.jobFor(thisRef.id); job != nil {
			view.retry(*job)
		}
	})
	thisRef.failed = ui.Row(thisRef.failure, thisRef.retry)
	thisRef.failed.SetGap(2)
	thisRef.failed.SetHidden(true)

	thisRef.tabs = widgets.NewTabs()
	thisRef.tabs.AddTab("Overview", thisRef.buildOverview())
	thisRef.tabs.AddTab("Versions", thisRef.buildVersions())
	thisRef.tabs.SetHeight(ui.Fill(1))
	thisRef.tabs.SetTabTip(0, "Overview: the description, screenshots, permissions, data, links (Left, Right)")
	thisRef.tabs.SetTabTip(1, "Versions: the channel, updates, every version (Left, Right)")

	content := ui.Column(head, thisRef.progress, thisRef.failed, thisRef.tabs)
	content.SetGap(1)
	content.SetHeight(ui.Fill(1))
	close := widgets.NewButton("Close", func() { thisRef.dialog.Close() })
	thisRef.dialog = widgets.ShowDialog(view.app, titleOf(thisRef.data.Row), content, close)
	thisRef.dialog.SetClosable(true)
	size := view.app.Size()
	thisRef.dialog.SetWidth(ui.Cells(min(max(size.Width-4, 40), 110)))
	thisRef.dialog.SetHeight(ui.Cells(min(max(size.Height-2, 16), 42)))
	thisRef.dialog.OnClose(func() {
		if view.details == thisRef {
			view.details = nil
		}
	})
	// the row's keys, for the app shown (spec 6.8)
	for _, each := range []struct {
		name, key string
		run       func()
	}{
		{"details.main", "ctrl+enter", thisRef.mainPressed},
		{"details.remove", "delete", func() {
			if len(thisRef.data.Installed) > 0 && !required(thisRef.data.Row) {
				view.openRemove(thisRef.id)
			}
		}},
		{"details.cancel", "ctrl+.", func() {
			if job := view.jobFor(thisRef.id); job != nil && !job.Over() {
				view.cancel(job.ID)
			}
		}},
	} {
		thisRef.dialog.AddCommand(ui.Command{Name: each.name, Keys: view.withLegacy(each.key), Hidden: true, Run: each.run})
	}
	thisRef.tabs.Focus() // Left and Right switch the tabs from the start
	thisRef.showRow()
	thisRef.showJob()
}

// firstLetter is the letter of a title's tile.
func firstLetter(text string) string {
	for _, r := range text {
		return string(r)
	}
	return "?"
}

// reload asks the daemon for the app's details again.
func (thisRef *details) reload() {
	id := thisRef.id
	thisRef.view.call(func(ctx context.Context, katalog akapi.Katalog) error {
		data, err := katalog.App(ctx, id)
		if err != nil {
			return err
		}
		thisRef.view.app.Do(func() {
			if thisRef.view.details == thisRef {
				thisRef.data = data
				thisRef.loaded = true
				thisRef.showRow()
				thisRef.showOverview()
				thisRef.showVersions()
				thisRef.showJob()
			}
		})
		return nil
	}, nil)
}

// showRow shows the head and the actions as the app stands.
func (thisRef *details) showRow() {
	view, row := thisRef.view, thisRef.data.Row
	thisRef.appTitle.SetText(titleOf(row))
	thisRef.dialog.SetTitle(titleOf(row))
	publisher := row.PublisherName
	if publisher == "" {
		publisher = row.Publisher
	}
	thisRef.publisher.SetText("by " + publisher)
	if row.Icon != "" && thisRef.icon.Source() == nil {
		view.picture(row.Icon, func(picture image.Image) {
			thisRef.icon.SetImage(picture)
			thisRef.icon.SetAlt(titleOf(row) + "'s icon")
			thisRef.icon.SetHidden(false)
			thisRef.tile.SetHidden(true)
		})
	}
	installed := len(row.Installed) > 0
	main := ""
	switch {
	case installed && row.Update:
		main = "Update to " + row.Latest
	case !installed && row.Latest != "":
		main = "Install"
		if row.Size > 0 {
			main += " " + sizeText(row.Size)
		}
	}
	thisRef.main.SetTitle(main)
	thisRef.main.SetHidden(main == "")
	view.tips.Set(thisRef.main, main+" ("+view.keyName("ctrl+enter")+")")
}

// mainPressed is the app's main action: Install, Update, Open.
func (thisRef *details) mainPressed() {
	job := thisRef.view.jobFor(thisRef.id)
	if job != nil && job.Phase == akapi.PhaseFailed {
		job = nil
	}
	thisRef.view.act(thisRef.data.Row, job)
}

// showJob shows the app's job: its phase, bar and Cancel while it runs,
// its error and Retry once it failed (spec 6.4: progress here too).
func (thisRef *details) showJob() {
	job := thisRef.view.jobFor(thisRef.id)
	running := job != nil && !job.Over()
	failed := job != nil && job.Phase == akapi.PhaseFailed
	if thisRef.progress.Hidden() == running {
		thisRef.progress.SetHidden(!running)
	}
	if running {
		thisRef.phase.SetText(phaseText(*job))
		thisRef.bar.SetProgress(progressOf(*job))
	}
	if thisRef.failed.Hidden() == failed {
		thisRef.failed.SetHidden(!failed)
	}
	if failed {
		thisRef.failure.SetText(failureText(*job))
	}
}

// buildOverview makes the Overview tab's page (spec 6.4).
func (thisRef *details) buildOverview() ui.Widget {
	thisRef.summary = widgets.NewLabel(thisRef.data.Summary)
	thisRef.summary.SetWrap(true)
	thisRef.description = markdown.New("")
	thisRef.description.SetFocusable(false) // Tab goes on to the screenshots and the buttons; the page scrolls
	thisRef.description.SetLinkMode(markdown.LinksShown)
	thisRef.shots = ui.Row()
	thisRef.shots.SetGap(2)
	thisRef.shots.SetHidden(true)
	thisRef.permissions = widgets.NewLabel("")
	thisRef.permissions.SetWrap(true)
	thisRef.dataLabel = widgets.NewLabel("")
	thisRef.dataLabel.SetWrap(true)
	thisRef.facts = ui.Column()
	accept := widgets.NewButton("Accept new key", thisRef.acceptKey)
	keep := widgets.NewButton("Keep blocking", func() {
		widgets.Notify(thisRef.view.app, "Updates from "+thisRef.data.Publisher+" stay stopped.", widgets.Info)
	})
	thisRef.keyButtons = ui.Row(accept, keep)
	thisRef.keyButtons.SetGap(2)
	thisRef.keyButtons.SetHidden(true)
	page := ui.Column(thisRef.summary, thisRef.description, thisRef.facts, thisRef.keyButtons, thisRef.permissions, thisRef.dataLabel, thisRef.shots)
	page.SetGap(1)
	page.SetPadding(ui.Symmetric(1, 1))
	scroll := widgets.NewScrollView(page)
	scroll.SetHeight(ui.Fill(1))
	return scroll
}

// showOverview shows the details on the Overview tab.
func (thisRef *details) showOverview() {
	data := thisRef.data
	thisRef.summary.SetText(data.Summary)
	thisRef.summary.SetHidden(data.Summary == "")
	if thisRef.description.Markdown() != data.Description {
		thisRef.description.SetMarkdown(data.Description)
	}
	thisRef.description.SetHidden(data.Description == "")
	thisRef.permissions.SetText(permissionsText(data.Permissions))
	if len(data.Data) > 0 {
		folders := make([]string, len(data.Data))
		for index, folder := range data.Data {
			folders[index] = strings.ReplaceAll(folder, "{home}", "~") // the manifest's place for the home folder
		}
		text := "Data: " + strings.Join(folders, ", ")
		if data.DataSize > 0 {
			text += " (" + sizeText(data.DataSize) + ")"
		}
		thisRef.dataLabel.SetText(text)
	} else {
		thisRef.dataLabel.SetText("Data: none declared")
	}
	thisRef.showFacts()
	changed := data.Key == "changed" || data.Trust.Changed != nil
	if thisRef.keyButtons.Hidden() == changed {
		thisRef.keyButtons.SetHidden(!changed)
	}
	// the screenshots, a strip of pictures (spec 6.4)
	var ids []string
	for _, shot := range data.Screenshots {
		ids = append(ids, shot.Media)
	}
	if !slices.Equal(ids, thisRef.shotIDs) {
		thisRef.shotIDs = ids
		thisRef.shots.Clear()
		for index := range data.Screenshots {
			thisRef.shots.Add(newThumb(thisRef, index))
		}
		thisRef.shots.SetHidden(len(ids) == 0)
	}
}

// fact is a label and value line of Overview's facts; a part that is a
// URL is its text and an Open button (the system's browser).
type fact struct {
	name  string
	parts []factPart
}

type factPart struct {
	text string
	url  bool
	tone widgets.LabelTone
	tip  string
}

// showFacts draws the facts (the owner, 2026-11-22): the publisher (a
// status mark, ✓ proven by its proof location or ! not, its name and
// ID), Proof (its location, Open, what reading it gave), Vouched by (the
// registry, its URL, when it checked; only when vouching was used), Key
// (short ID, pinned date), the app (title and ID), the licence (its
// readable name, its URL), the links, the registries.
func (thisRef *details) showFacts() {
	data, view := thisRef.data, thisRef.view
	trust := data.Trust
	var facts []fact
	reason := trustReason(data)
	mark, tone := "!", widgets.ToneWarning
	if reason == "proven" {
		mark, tone = "✓", widgets.ToneSuccess
	}
	facts = append(facts, fact{"Status", []factPart{{text: mark + " " + reason, tone: tone}}})
	name := data.PublisherName
	if name == "" {
		name = data.Publisher
	}
	publisher := []factPart{{text: name}}
	if data.Publisher != name {
		publisher = append(publisher, factPart{text: data.Publisher, tone: widgets.ToneMuted})
	}
	facts = append(facts, fact{"Publisher", publisher})
	if trust.Proof != "" {
		// its problem is the Status line's reason (80 columns hold the URL
		// and Open, not both); a read shows its date here
		parts := []factPart{{text: trust.Proof, url: true}}
		if trust.ProofError == "" {
			parts = append(parts, factPart{text: proofResult(data), tone: widgets.ToneMuted})
		}
		facts = append(facts, fact{"Proof", parts})
	}
	if trust.Vouched != "" {
		parts := []factPart{{text: trust.Vouched}}
		for _, registry := range view.registries {
			if registry.ID == trust.Vouched && registry.URL != "" {
				parts = append(parts, factPart{text: registry.URL, url: true})
			}
		}
		if trust.VouchedChecked != "" {
			parts = append(parts, factPart{text: "checked " + shortDate(trust.VouchedChecked), tone: widgets.ToneMuted})
		}
		facts = append(facts, fact{"Vouched by", parts})
	}
	keys := 0
	for _, key := range trust.Keys {
		if key.Retired != "" {
			continue
		}
		keys++
		parts := []factPart{{text: keyShort(key.ID), tip: key.ID}, {text: "pinned " + shortDate(trust.Pinned), tone: widgets.ToneMuted}}
		if key.Revoked != "" {
			parts = append(parts, factPart{text: "revoked " + shortDate(key.Revoked), tone: widgets.ToneWarning})
		}
		facts = append(facts, fact{"Key", parts})
	}
	if keys == 0 {
		facts = append(facts, fact{"Key", []factPart{{text: "not pinned", tone: widgets.ToneMuted}}})
	}
	if trust.Changed != nil {
		facts = append(facts, fact{"Changed", []factPart{{text: keyShort(trust.Changed.ID), tone: widgets.ToneWarning, tip: trust.Changed.ID}}})
	}
	facts = append(facts, fact{"App", []factPart{{text: titleOf(data.Row) + " (" + data.ID + ")"}}})
	if data.License != "" || data.LicenseURL != "" {
		var parts []factPart
		if data.License != "" {
			parts = append(parts, factPart{text: licenceName(data.License), tip: data.License})
		}
		if url := licenceURL(data.License, data.LicenseURL); url != "" {
			parts = append(parts, factPart{text: url, url: true})
		}
		facts = append(facts, fact{"Licence", parts})
	}
	keysOf := make([]string, 0, len(data.Links))
	for key := range data.Links {
		keysOf = append(keysOf, key)
	}
	sort.Strings(keysOf)
	for _, key := range keysOf {
		facts = append(facts, fact{strings.ToUpper(key[:1]) + key[1:], []factPart{{text: data.Links[key], url: true}}})
	}
	for _, id := range data.Registries {
		parts := []factPart{{text: view.registryNamed(id)}}
		for _, registry := range view.registries {
			if registry.ID == id && registry.URL != "" {
				parts = append(parts, factPart{text: registry.URL, url: true})
			}
		}
		facts = append(facts, fact{"Registry", parts})
	}

	shown := fmt.Sprint(facts)
	if shown == thisRef.factsShown {
		return
	}
	thisRef.factsShown = shown
	thisRef.facts.Clear()
	for _, each := range facts {
		label := widgets.NewLabel(each.name)
		label.SetTone(widgets.ToneMuted)
		label.SetWidth(ui.Cells(11))
		line := ui.Row(label)
		line.SetGap(1)
		for _, part := range each.parts {
			text := widgets.NewLabel(part.text)
			if !part.url {
				text.SetWidth(ui.Cells(len([]rune(part.text)))) // a name keeps its width; a URL gives way
			}
			if part.tone != 0 {
				text.SetTone(part.tone)
			}
			if part.tip != "" {
				view.tips.Set(text, part.tip)
			}
			line.Add(text)
			if part.url && (strings.HasPrefix(part.text, "https://") || strings.HasPrefix(part.text, "http://")) {
				url := part.text
				open := widgets.NewButton("Open", func() { view.openLink(url) })
				open.SetFlat(true)
				view.tips.Set(open, "Open "+url+" in the browser")
				line.Add(open)
			}
		}
		thisRef.facts.Add(line)
	}
}

// acceptKey accepts the publisher's new key (spec 6.4).
func (thisRef *details) acceptKey() {
	data := thisRef.data
	if data.Trust.Changed == nil {
		return
	}
	request := akapi.AcceptRequest{Publisher: data.Publisher, Key: data.Trust.Changed.ID}
	thisRef.view.call(func(ctx context.Context, katalog akapi.Katalog) error {
		_, err := katalog.AcceptKey(ctx, request)
		return err
	}, func(err error) {
		if err == nil {
			widgets.Notify(thisRef.view.app, "The new key of "+data.Publisher+" is accepted.", widgets.Info)
			thisRef.view.fetch()
		}
	})
}

// buildVersions makes the Versions tab's page (spec 6.4).
func (thisRef *details) buildVersions() ui.Widget {
	thisRef.channel = widgets.NewSelectField()
	thisRef.channel.OnChange(func(any) {
		if index := thisRef.channel.Index(); !thisRef.setting && index >= 0 && index < len(thisRef.channels) {
			request := akapi.ChannelRequest{ID: thisRef.id, Channel: thisRef.channels[index]}
			thisRef.view.call(func(ctx context.Context, katalog akapi.Katalog) error {
				_, err := katalog.SetChannel(ctx, request)
				return err
			}, func(error) { thisRef.reload() })
		}
	})
	thisRef.source = widgets.NewSelectField()
	thisRef.source.OnChange(func(any) {
		if index := thisRef.source.Index(); !thisRef.setting && index >= 0 && index < len(thisRef.sources) {
			request := akapi.SourceRequest{ID: thisRef.id, Registry: thisRef.sources[index]}
			thisRef.view.call(func(ctx context.Context, katalog akapi.Katalog) error {
				_, err := katalog.SetSource(ctx, request)
				return err
			}, func(error) { thisRef.reload() })
		}
	})
	selectors := ui.Row(widgets.NewLabel("Channel"), thisRef.channel, widgets.NewLabel("Updates from"), thisRef.source)
	selectors.SetGap(1)
	thisRef.policyBox = ui.Row(widgets.NewLabel("Updates:"))
	thisRef.policyBox.SetGap(1)
	thisRef.allChannels = widgets.NewCheckbox("Show all channels", false, func(bool) { thisRef.showVersions() })
	thisRef.versionList = ui.Column()
	page := ui.Column(selectors, thisRef.policyBox, thisRef.allChannels, thisRef.versionList)
	page.SetGap(1)
	page.SetPadding(ui.Symmetric(1, 1))
	scroll := widgets.NewScrollView(page)
	scroll.SetHeight(ui.Fill(1))
	return scroll
}

// showVersions shows the channel, the source, the policy and the versions,
// newest first, each row kept and patched in place.
func (thisRef *details) showVersions() {
	data := thisRef.data
	thisRef.setting = true
	defer func() { thisRef.setting = false }()
	// an app installed for everyone: its policy is the administrator's
	thisRef.policyBox.SetHidden(slices.Contains(data.Marks, "system"))
	channels := slices.Clone(data.Channels)
	if !slices.Equal(channels, thisRef.channels) {
		thisRef.channels = channels
		thisRef.channel.SetOptions(channels...)
	}
	if at := slices.Index(channels, data.Channel); at >= 0 {
		thisRef.channel.SetValue(at)
	} else if len(channels) > 0 {
		thisRef.channel.SetValue(0)
	}
	sources := slices.Clone(data.Registries)
	if !slices.Equal(sources, thisRef.sources) {
		thisRef.sources = sources
		names := make([]string, len(sources))
		for index, id := range sources {
			names[index] = thisRef.view.registryNamed(id)
		}
		thisRef.source.SetOptions(names...)
	}
	if at := slices.Index(sources, data.Source); at >= 0 {
		thisRef.source.SetValue(at)
	} else if len(sources) > 0 { // none chosen: the first in the registries' order that lists it (spec 6.3)
		thisRef.source.SetValue(0)
	}
	hold := data.Hold
	if hold == "" {
		hold = data.Active
	}
	thisRef.policyHold = hold
	words := policyWords(hold)
	if thisRef.policy == nil {
		thisRef.policy = widgets.NewRadioGroup(words, policyIndex(data.Policy), func(index int) {
			if thisRef.setting {
				return
			}
			request := akapi.PolicyRequest{ID: thisRef.id, Policy: policies[index]}
			if policies[index] == akapi.PolicyHold {
				request.Hold = thisRef.policyHold
			}
			thisRef.view.call(func(ctx context.Context, katalog akapi.Katalog) error {
				_, err := katalog.SetPolicy(ctx, request)
				return err
			}, func(error) { thisRef.reload() })
		})
		thisRef.policyBox.Add(thisRef.policy)
	} else if !slices.Equal(words, thisRef.policy.Options()) {
		thisRef.policy.SetOptions(words) // "Hold at <version>" follows the version (goframework R320)
	}
	if thisRef.policy.Selected() != policyIndex(data.Policy) {
		thisRef.policy.SetSelected(policyIndex(data.Policy))
	}

	// every version of the subscribed channel and the more stable ones,
	// the rest with Show all channels; newest first by seq
	subscribed := slices.Index(channels, data.Channel)
	if subscribed < 0 {
		subscribed = 0
	}
	versions := slices.Clone(data.Versions)
	sort.SliceStable(versions, func(i, j int) bool { return versions[i].Seq > versions[j].Seq })
	shown := make([]ui.Widget, 0, len(versions))
	seen := map[string]bool{}
	for _, version := range versions {
		if !thisRef.allChannels.Checked() && version.State == "available" && !inChannel(version, channels, subscribed) {
			continue
		}
		seen[version.Version] = true
		row := thisRef.versionRows[version.Version]
		if row == nil {
			row = newVersionRow(thisRef, version.Version)
			thisRef.versionRows[version.Version] = row
		}
		row.set(version, data.Pins, data.Latest)
		shown = append(shown, row)
	}
	for key := range thisRef.versionRows {
		if !seen[key] {
			delete(thisRef.versionRows, key)
		}
	}
	if len(shown) == 0 {
		empty := widgets.NewLabel("No versions listed.")
		empty.SetTone(widgets.ToneMuted)
		shown = append(shown, empty)
	}
	if !slices.Equal(shown, thisRef.versionList.Children()) {
		for _, child := range slices.Clone(thisRef.versionList.Children()) {
			if !slices.Contains(shown, child) {
				thisRef.versionList.Remove(child)
			}
		}
		for index, child := range shown {
			if children := thisRef.versionList.Children(); index >= len(children) || children[index] != child {
				thisRef.versionList.Insert(index, child)
			}
		}
	}
}

// inChannel says a version is on the subscribed channel or a more stable
// one (the app's channels are listed most stable first).
func inChannel(version akapi.VersionInfo, channels []string, subscribed int) bool {
	if len(version.Channels) == 0 {
		return true
	}
	for _, channel := range version.Channels {
		if at := slices.Index(channels, channel); at >= 0 && at <= subscribed {
			return true
		}
	}
	return false
}

// versionRow is a version on the Versions tab: its line, its buttons
// (Install, Make active, Remove), its notes folded, its pins.
type versionRow struct {
	*ui.Flex
	details    *details
	version    string
	line       *widgets.Label
	install    *widgets.Button
	makeActive *widgets.Button
	remove     *widgets.Button
	notesShown bool
	toggle     *widgets.Button
	notes      *widgets.Label
	pins       *widgets.Label
}

func newVersionRow(details *details, version string) *versionRow {
	made := &versionRow{details: details, version: version}
	view := details.view
	made.line = widgets.NewLabel(version)
	made.line.SetWidth(ui.Fill(1))
	made.install = widgets.NewButton("Install", func() { view.install(details.id, version, false) })
	made.makeActive = widgets.NewButton("Make active", func() {
		request := akapi.SetActiveRequest{ID: details.id, Version: version}
		view.call(func(ctx context.Context, katalog akapi.Katalog) error {
			result, err := katalog.SetActive(ctx, request)
			if err == nil && result.Held {
				view.app.Do(func() {
					widgets.Notify(view.app, version+" is active; updates are held at it until you change the policy.", widgets.Info)
				})
			}
			return err
		}, func(error) { view.fetch() })
	})
	made.remove = widgets.NewButton("Remove", func() { view.remove(details.id, []string{version}, false, false) })
	made.toggle = widgets.NewButton("Notes", func() {
		made.notesShown = !made.notesShown
		made.notes.SetHidden(!made.notesShown)
		made.toggle.SetOn(made.notesShown)
	})
	head := ui.Row(made.line, made.install, made.makeActive, made.remove, made.toggle)
	head.SetGap(1)
	made.notes = widgets.NewLabel("")
	made.notes.SetWrap(true)
	made.notes.SetHidden(true)
	made.notes.SetMargin(ui.Edges{Left: 3})
	made.pins = widgets.NewLabel("")
	made.pins.SetTone(widgets.ToneMuted)
	made.pins.SetMargin(ui.Edges{Left: 3})
	made.Flex = ui.Column(head, made.notes, made.pins)
	return made
}

// set shows the version as the daemon describes it, as agoratool's
// Versions does: the number with (latest), (active) or (installed),
// "released:" its date, its channels and size, its other states.
func (thisRef *versionRow) set(version akapi.VersionInfo, pins []akapi.Pin, latest string) {
	number := version.Version
	if version.Version == latest {
		number += " (latest)"
	}
	switch version.State {
	case "active":
		number += " (active)"
	case "installed":
		number += " (installed)"
	}
	parts := []string{number}
	if version.Published != "" {
		parts = append(parts, "released: "+shortDate(version.Published))
	}
	if len(version.Channels) > 0 {
		parts = append(parts, strings.Join(version.Channels, ","))
	}
	if version.Size > 0 {
		parts = append(parts, sizeText(version.Size))
	}
	for _, word := range versionState(version) {
		if word != "Active" && word != "Installed" {
			parts = append(parts, word)
		}
	}
	thisRef.line.SetText(strings.Join(parts, "  "))
	if version.Revoked != "" {
		thisRef.line.SetTone(widgets.ToneDanger)
	} else {
		thisRef.line.SetTone(widgets.ToneNormal)
	}
	onDisk := version.State == "active" || version.State == "installed"
	thisRef.install.SetHidden(onDisk || !version.Runs || version.Yanked || version.Revoked != "")
	thisRef.makeActive.SetHidden(version.State != "installed")
	thisRef.remove.SetHidden(!onDisk)
	thisRef.toggle.SetHidden(version.Notes == "")
	thisRef.notes.SetText(version.Notes)
	var dirs []string
	for _, pin := range pins {
		if pin.Version == version.Version {
			dirs = append(dirs, "pinned in "+pin.Dir)
		}
	}
	thisRef.pins.SetText(strings.Join(dirs, "\n"))
	thisRef.pins.SetHidden(len(dirs) == 0)
}

// thumb is a screenshot in the Overview's strip: a picture, focusable;
// Enter or a click opens it large.
type thumb struct {
	*ui.Flex
	details *details
	index   int
	picture *widgets.Image
}

func newThumb(details *details, index int) *thumb {
	shot := details.data.Screenshots[index]
	made := &thumb{details: details, index: index, picture: widgets.NewImage(nil)}
	made.picture.SetWidth(ui.Cells(24))
	made.picture.SetHeight(ui.Cells(7))
	caption := shot.Caption
	if caption == "" {
		caption = "Screenshot"
	}
	made.picture.SetAlt(caption)
	made.Flex = ui.Column(made.picture)
	made.SetBorder(true, caption)
	made.SetFocusable(true)
	details.view.picture(shot.Media, made.picture.SetImage)
	return made
}

func (thisRef *thumb) Handle(event ui.Event) bool {
	switch event := event.(type) {
	case ui.Key:
		if event.Matches("enter") || event.Matches("space") {
			thisRef.details.openShot(thisRef.index)
			return true
		}
	case ui.Mouse:
		if event.Button == ui.MouseLeft && event.Action == ui.MouseRelease {
			thisRef.details.openShot(thisRef.index)
			return true
		}
		return event.Button == ui.MouseLeft
	}
	return false
}

// openShot opens a screenshot large, inside the window (spec 6.4), with
// its caption; Left and Right show the one before and after.
func (thisRef *details) openShot(index int) *widgets.Dialog {
	view := thisRef.view
	shots := thisRef.data.Screenshots
	if index < 0 || index >= len(shots) {
		return nil
	}
	size := view.app.Size()
	picture := widgets.NewImage(nil)
	picture.SetWidth(ui.Fill(1))
	picture.SetHeight(ui.Fill(1))
	caption := widgets.NewLabel("")
	caption.SetAlign(ui.Center)
	caption.SetWidth(ui.Fill(1))
	at := index
	var dialog *widgets.Dialog
	show := func() {
		shot := shots[at]
		text := shot.Caption
		if text == "" {
			text = "Screenshot"
		}
		caption.SetText(text + "  (" + itoa(at+1) + " of " + itoa(len(shots)) + ")")
		picture.SetAlt(text)
		picture.SetImage(nil)
		view.picture(shot.Media, picture.SetImage)
	}
	step := func(by int) {
		at = (at + by + len(shots)) % len(shots)
		show()
	}
	previous := widgets.NewButton("Previous", func() { step(-1) })
	next := widgets.NewButton("Next", func() { step(+1) })
	close := widgets.NewButton("Close", func() { dialog.Close() })
	content := ui.Column(picture, caption)
	content.SetHeight(ui.Fill(1))
	dialog = widgets.ShowDialog(view.app, "Screenshots of "+titleOf(thisRef.data.Row), content, previous, next, close)
	dialog.SetClosable(true)
	dialog.SetWidth(ui.Cells(min(max(size.Width-2, 30), 140)))
	dialog.SetHeight(ui.Cells(min(max(size.Height-2, 10), 50)))
	dialog.AddCommand(ui.Command{Name: "shot.previous", Keys: []string{"left"}, Hidden: true, Run: func() { step(-1) }})
	dialog.AddCommand(ui.Command{Name: "shot.next", Keys: []string{"right"}, Hidden: true, Run: func() { step(+1) }})
	show()
	return dialog
}

// itoa is a number in words' digits.
func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}
