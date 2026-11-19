package main

import (
	"bytes"
	"context"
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

// details is the details window (spec 6.4) as a dialog over the list: the
// app's icon and title, the publisher and its key, the app's actions and
// its job's progress, then two tabs, Overview and Versions.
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
	appID     *widgets.Label
	publisher *widgets.Label
	main      *widgets.Button // Install <size>, Update to <v>
	open      *widgets.Button
	removeApp *widgets.Button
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
	links       *widgets.Label
	idLine      *widgets.Label
	copy        *widgets.Button
	keyLabel    *widgets.Label
	keyButtons  *ui.Flex

	// Versions
	channel     *widgets.SelectField
	channels    []string
	source      *widgets.SelectField
	sources     []string
	policyBox   *ui.Flex
	policy      *widgets.RadioGroup
	policyWords []string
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
	// the head: the icon, the title, the full ID, the publisher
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
	thisRef.appID = widgets.NewLabel(thisRef.id)
	thisRef.publisher = widgets.NewLabel("")
	thisRef.publisher.SetTone(widgets.ToneMuted)
	names := ui.Column(thisRef.appTitle, thisRef.appID, thisRef.publisher)
	names.SetWidth(ui.Fill(1))
	head := ui.Row(thisRef.iconBox, names)
	head.SetGap(2)

	// the app's actions, its job
	thisRef.main = widgets.NewButton("Install", thisRef.mainPressed)
	thisRef.open = widgets.NewButton("Open", func() { view.openApp(thisRef.data.Row) })
	thisRef.removeApp = widgets.NewButton("Remove…", func() { view.openRemove(thisRef.id) })
	actions := ui.Row(thisRef.main, thisRef.open, thisRef.removeApp)
	actions.SetGap(2)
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

	content := ui.Column(head, actions, thisRef.progress, thisRef.failed, thisRef.tabs)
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
	var who []string
	publisher := row.PublisherName
	if publisher == "" {
		publisher = row.Publisher
	}
	var about []string
	if row.Publisher != "" && row.Publisher != publisher {
		about = append(about, row.Publisher)
	}
	key := map[string]string{"pinned": "key verified", "changed": "key changed", "first-install": "key not pinned yet"}[thisRef.data.Key]
	if thisRef.data.Key == "pinned" && thisRef.data.Trust.Vouched != "" {
		key = "key vouched by " + thisRef.data.Trust.Vouched // as the page says
	}
	if thisRef.loaded && key != "" {
		about = append(about, key)
	}
	switch {
	case publisher != "" && len(about) > 0:
		who = append(who, publisher+" ("+strings.Join(about, ", ")+")")
	case publisher != "":
		who = append(who, publisher)
	case len(about) > 0:
		who = append(who, strings.Join(about, ", "))
	}
	for _, id := range row.Registries {
		who = append(who, view.registryNamed(id))
	}
	for _, each := range badges(row) {
		who = append(who, each.text)
	}
	thisRef.publisher.SetText(strings.Join(who, "   "))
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
	thisRef.open.SetHidden(!(installed && row.Menu && row.Command != ""))
	thisRef.removeApp.SetHidden(!installed || required(row))
	view.tips.Set(thisRef.main, main+" ("+view.keyName("ctrl+enter")+")")
	view.tips.Set(thisRef.removeApp, "Remove versions of "+titleOf(row)+", and its data if you say so ("+view.keyName("delete")+")")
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
	thisRef.links = widgets.NewLabel("")
	thisRef.links.SetWrap(true)
	thisRef.idLine = widgets.NewLabel("App ID " + thisRef.id)
	thisRef.copy = widgets.NewButton("Copy install command", thisRef.copyCommand)
	thisRef.view.tips.Set(thisRef.copy, installCommand(thisRef.id))
	idRow := ui.Row(thisRef.idLine, thisRef.copy)
	idRow.SetGap(2)
	thisRef.keyLabel = widgets.NewLabel("")
	thisRef.keyLabel.SetWrap(true)
	accept := widgets.NewButton("Accept new key", thisRef.acceptKey)
	keep := widgets.NewButton("Keep blocking", func() {
		widgets.Notify(thisRef.view.app, "Updates from "+thisRef.data.Publisher+" stay stopped.", widgets.Info)
	})
	thisRef.keyButtons = ui.Row(accept, keep)
	thisRef.keyButtons.SetGap(2)
	thisRef.keyButtons.SetHidden(true)
	page := ui.Column(thisRef.summary, thisRef.description, thisRef.shots, thisRef.permissions, thisRef.dataLabel,
		thisRef.links, idRow, thisRef.keyLabel, thisRef.keyButtons)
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
	var links []string
	if data.License != "" {
		links = append(links, "Licence "+data.License)
	}
	keys := make([]string, 0, len(data.Links))
	for key := range data.Links {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		links = append(links, strings.ToUpper(key[:1])+key[1:]+" "+data.Links[key])
	}
	thisRef.links.SetText(strings.Join(links, " · "))
	thisRef.links.SetHidden(len(links) == 0)
	thisRef.keyLabel.SetText(keyText(data))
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

// copyCommand copies the install command (through the terminal, OSC 52,
// where it takes it) and shows it.
func (thisRef *details) copyCommand() {
	command := installCommand(thisRef.id)
	app := thisRef.view.app
	app.Clipboard().Copy(command)
	if app.Terminal().Capabilities.Clipboard {
		widgets.Notify(app, "Copied: "+command, widgets.Info)
		return
	}
	widgets.Alert(app, "Install command", "This terminal may not take copies. The command:\n\n"+command, nil)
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
	if words := policyWords(hold); !slices.Equal(words, thisRef.policyWords) || thisRef.policy == nil {
		thisRef.policyWords = words
		had := thisRef.policy != nil && thisRef.policy.HasFocus()
		if thisRef.policy != nil {
			thisRef.policyBox.Remove(thisRef.policy)
		}
		thisRef.policy = widgets.NewRadioGroup(words, policyIndex(data.Policy), func(index int) {
			if thisRef.setting {
				return
			}
			request := akapi.PolicyRequest{ID: thisRef.id, Policy: policies[index]}
			if policies[index] == akapi.PolicyHold {
				request.Hold = hold
			}
			thisRef.view.call(func(ctx context.Context, katalog akapi.Katalog) error {
				_, err := katalog.SetPolicy(ctx, request)
				return err
			}, func(error) { thisRef.reload() })
		})
		thisRef.policyBox.Add(thisRef.policy)
		if had {
			thisRef.policy.Focus()
		}
	} else if thisRef.policy.Selected() != policyIndex(data.Policy) {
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
		row.set(version, data.Pins)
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

// set shows the version as the daemon describes it.
func (thisRef *versionRow) set(version akapi.VersionInfo, pins []akapi.Pin) {
	parts := []string{version.Version}
	if len(version.Channels) > 0 {
		parts = append(parts, strings.Join(version.Channels, ","))
	}
	if version.Published != "" {
		parts = append(parts, shortDate(version.Published))
	}
	if version.Size > 0 {
		parts = append(parts, sizeText(version.Size))
	}
	parts = append(parts, versionState(version)...)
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
