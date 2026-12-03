package main

import (
	"context"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/codemodify/appkatalog/akapi"
	colors "goframework.io/terminal-colors"
	ui "goframework.io/terminal-ui"
	widgets "goframework.io/terminal-ui-widgets"
	"goframework.io/terminal-ui-widgets/owntheme"
	disk "goframework.io/vfs-source-disk"
)

// The terminal's theme is the TUI's own (spec 6.5's Appearance, the UI group; the
// suite's rule: Light, the default, or Dark), applied at once and kept in
// ~/.config/appkatalog/appkatalog-tui-theme.json through
// terminal-ui-widgets/owntheme; the other settings are the daemon's.

// themeFileName is the file the theme picked is kept in, in the user's
// settings folder for appkatalog.
const themeFileName = "appkatalog-tui-theme.json"

// themeFile is where the theme picked is kept; "" where the folder is not
// known (the pick then holds for the run).
func themeFile() string {
	places, err := disk.UserPlaces("appkatalog")
	if err != nil || places.Config == "" {
		return ""
	}
	return filepath.Join(places.Config, themeFileName)
}

// settingsView is Settings (spec 6.5, the parts the daemon has): groups in
// one scroll as the GUI's and the WUI's (agoratool's look, the owner,
// 2026-11-22), each a title bar over its body: UI, Registries, Updates,
// Storage, Trust, Organisation, About. The TUI keeps Light and Dark.
type settingsView struct {
	view     *view
	dialog   *widgets.Dialog
	settings akapi.Settings
	loaded   bool

	themes    *owntheme.Page
	language  *widgets.Input
	registers *ui.Flex
	regRows   map[string]*registryRow
	addURL    *widgets.Input
	addKey    *widgets.Input
	check     *widgets.Input
	policy    *widgets.SelectField
	cache     *widgets.Input
	trust     *ui.Flex
	orgGroup  *ui.Flex
	about     *widgets.Label
	self      *widgets.Label // App Katalog itself: its version, its update, the runtimes (the owner, 2026-12-03)
	credit    *widgets.Label
	ownOnly   *widgets.Label
	addRows   []ui.Widget
	org       *ui.Flex
	setting   bool
}

// openSettings opens Settings over the list (Ctrl+,).
func (thisRef *view) openSettings() *settingsView {
	if thisRef.settings != nil {
		return thisRef.settings
	}
	made := &settingsView{view: thisRef, regRows: map[string]*registryRow{}}
	made.show()
	thisRef.settings = made
	made.reload()
	return made
}

// groupTitle is a group's title bar: the title on a bar the width of the
// group, as the GUI's and the WUI's groups have it.
type groupTitle struct {
	ui.Node
	title string
}

func (thisRef *groupTitle) Measure(constraints ui.Constraints) ui.Size {
	return constraints.Constrain(ui.Size{Width: constraints.Max.Width, Height: 1})
}

func (thisRef *groupTitle) Paint(painter *ui.Painter) {
	style := painter.Theme().Selection
	style.Attributes |= colors.Bold
	painter.Fill(ui.Rect{Width: painter.Size().Width, Height: 1}, style)
	painter.Text(1, 0, thisRef.title, style)
}

// settingsGroup is a group of Settings: its title bar, then its lines indented.
func settingsGroup(title string, children ...ui.Widget) *ui.Flex {
	body := ui.Column(children...)
	body.SetPadding(ui.Edges{Left: 2})
	made := ui.Column(&groupTitle{title: title}, body)
	return made
}

func (thisRef *settingsView) show() {
	view := thisRef.view
	// UI: Light or Dark, the TUI's own; the language, the daemon's
	thisRef.themes = owntheme.New(view.app, view.themePath, "this terminal UI")
	thisRef.themes.Note().SetText("A theme picked here is this terminal UI's alone and applies at once. Until one is picked it is light.")
	thisRef.language = widgets.NewInput("en")
	thisRef.language.SetWidth(ui.Cells(12))
	commitLanguage := func(text string) {
		text = strings.TrimSpace(text)
		if thisRef.loaded && text != thisRef.settings.Language {
			thisRef.change(func(settings *akapi.Settings) { settings.Language = text })
		}
	}
	thisRef.language.OnSubmit(commitLanguage)
	thisRef.language.OnFocusLost(commitLanguage)
	language := ui.Row(widgets.NewLabel("Language (a code: en, de, …)"), thisRef.language)
	language.SetGap(1)

	// Registries: the order is the priority for an app's source
	thisRef.registers = ui.Column()
	thisRef.addURL = widgets.NewInput("https://… or file://…")
	thisRef.addURL.SetWidth(ui.Fill(1))
	thisRef.addKey = widgets.NewInput("<id>:ed25519:<key>, or empty")
	thisRef.addKey.SetWidth(ui.Fill(1))
	add := widgets.NewButton("Add registry", thisRef.addRegistry)
	addRow := ui.Row(widgets.NewLabel("URL"), thisRef.addURL)
	addRow.SetGap(1)
	keyRow := ui.Row(widgets.NewLabel("Root key"), thisRef.addKey, add)
	keyRow.SetGap(1)

	// Updates: how often, and a new install's policy
	thisRef.check = widgets.NewInput("6")
	thisRef.check.SetWidth(ui.Cells(6))
	commitHours := func(text string) {
		hours, err := strconv.Atoi(strings.TrimSpace(text))
		if err != nil || hours < 1 {
			if thisRef.loaded {
				thisRef.check.SetText(strconv.Itoa(thisRef.settings.CheckHours))
			}
			return
		}
		if thisRef.loaded && hours != thisRef.settings.CheckHours {
			thisRef.change(func(settings *akapi.Settings) { settings.CheckHours = hours })
		}
	}
	thisRef.check.OnSubmit(commitHours)
	thisRef.check.OnFocusLost(commitHours)
	thisRef.policy = widgets.NewSelectField("Tell me", "Install automatically")
	thisRef.policy.OnChange(func(any) {
		if thisRef.setting || !thisRef.loaded {
			return
		}
		policy := policies[max(thisRef.policy.Index(), 0)]
		thisRef.change(func(settings *akapi.Settings) { settings.Policy = policy })
	})
	checkRow := ui.Row(widgets.NewLabel("Check for updates every"), thisRef.check, widgets.NewLabel("hours"))
	checkRow.SetGap(1)
	policyRow := ui.Row(widgets.NewLabel("For new installs:"), thisRef.policy)
	policyRow.SetGap(1)

	// Storage: the cache's cap (the totals are in the footer)
	thisRef.cache = widgets.NewInput("2048")
	thisRef.cache.SetWidth(ui.Cells(8))
	commitCache := func(text string) {
		mib, err := strconv.ParseInt(strings.TrimSpace(text), 10, 64)
		if err != nil || mib < 1 {
			if thisRef.loaded {
				thisRef.cache.SetText(strconv.FormatInt(thisRef.settings.CacheMB, 10))
			}
			return
		}
		if thisRef.loaded && mib != thisRef.settings.CacheMB {
			thisRef.change(func(settings *akapi.Settings) { settings.CacheMB = mib })
		}
	}
	thisRef.cache.OnSubmit(commitCache)
	thisRef.cache.OnFocusLost(commitCache)
	cacheRow := ui.Row(widgets.NewLabel("Keep the cache under"), thisRef.cache, widgets.NewLabel("MB"))
	cacheRow.SetGap(1)

	// Trust: the publishers pinned, the key changes waiting
	thisRef.trust = ui.Column()

	// Organisation: only while a fleet's rules apply here (spec 6.5)
	thisRef.org = ui.Column()
	thisRef.orgGroup = settingsGroup("Organisation", thisRef.org)
	thisRef.orgGroup.SetHidden(true)

	thisRef.about = widgets.NewLabel("")
	thisRef.about.SetWrap(true)
	thisRef.self = widgets.NewLabel("App Katalog")
	thisRef.self.SetWrap(true)
	thisRef.credit = widgets.NewLabel("Powered by App Katalog")
	thisRef.credit.SetTone(widgets.ToneMuted)
	thisRef.ownOnly = widgets.NewLabel("This edition adds only its own registries.")
	thisRef.ownOnly.SetTone(widgets.ToneMuted)
	thisRef.addRows = []ui.Widget{addRow, keyRow}
	thisRef.themes.OnChange(func(string) { view.brandAccent() })

	page := ui.Column(
		settingsGroup("UI", thisRef.themes, language),
		settingsGroup("Registries", thisRef.registers, thisRef.ownOnly, addRow, keyRow),
		settingsGroup("Updates", checkRow, policyRow),
		settingsGroup("Storage", cacheRow),
		settingsGroup("Trust", thisRef.trust),
		thisRef.orgGroup,
		settingsGroup("About", thisRef.about, thisRef.self, thisRef.credit),
	)
	thisRef.showBrand()
	page.SetGap(1)
	page.SetPadding(ui.Symmetric(0, 1))
	scroll := widgets.NewScrollView(page)
	scroll.SetHeight(ui.Fill(1))
	done := widgets.NewButton("Close", func() { thisRef.dialog.Close() })
	thisRef.dialog = widgets.ShowDialog(view.app, "Settings", scroll, done)
	thisRef.dialog.SetClosable(true)
	size := view.app.Size()
	thisRef.dialog.SetWidth(ui.Cells(min(max(size.Width-4, 40), 100)))
	thisRef.dialog.SetHeight(ui.Cells(min(max(size.Height-2, 16), 40)))
	thisRef.dialog.OnClose(func() {
		if view.settings == thisRef {
			view.settings = nil
		}
	})
}

// showBrand shows the edition's parts of Settings (spec 8.5): its About
// and the credit, unless it removed it; Add registry only where users may
// add registries; its locked registries without Remove.
func (thisRef *settingsView) showBrand() {
	brand := thisRef.view.brand
	about := "App Katalog: apps from signed registries."
	if brand.ID != "" {
		about = brand.About
		if about == "" {
			about = brand.Name
		}
	}
	thisRef.about.SetText(about)
	thisRef.credit.SetHidden(!brand.PoweredBy)
	thisRef.ownOnly.SetHidden(brand.UserRegistries)
	for _, row := range thisRef.addRows {
		ui.NodeOf(row).SetHidden(!brand.UserRegistries)
	}
	for _, row := range thisRef.regRows {
		row.showLocked()
	}
}

// reload asks the daemon for the settings, the registries and the trust.
func (thisRef *settingsView) reload() {
	view := thisRef.view
	view.call(func(ctx context.Context, katalog akapi.Katalog) error {
		settings, err := katalog.Settings(ctx)
		if err != nil {
			return err
		}
		registries, err := katalog.Registries(ctx)
		if err != nil {
			return err
		}
		trust, err := katalog.Trust(ctx)
		if err != nil {
			return err
		}
		fleet, err := katalog.Fleet(ctx)
		if err != nil {
			return err
		}
		self, err := katalog.Self(ctx)
		if err != nil {
			return err
		}
		view.app.Do(func() {
			if view.settings == thisRef {
				thisRef.self.SetText(strings.TrimSpace(aboutText(self) + "\n" + runtimesText(self)))
				thisRef.showSettings(settings)
				view.setRegistries(registries)
				thisRef.showRegistries(registries)
				thisRef.showTrust(trust)
				thisRef.showFleet(fleet)
			}
		})
		return nil
	}, nil)
}

// showSettings shows the daemon's settings, the fields being typed in
// left alone.
func (thisRef *settingsView) showSettings(settings akapi.Settings) {
	thisRef.settings, thisRef.loaded = settings, true
	thisRef.setting = true
	defer func() { thisRef.setting = false }()
	if !thisRef.language.Focused() {
		thisRef.language.SetText(settings.Language)
	}
	if !thisRef.check.Focused() {
		thisRef.check.SetText(strconv.Itoa(settings.CheckHours))
	}
	if !thisRef.cache.Focused() {
		thisRef.cache.SetText(strconv.FormatInt(settings.CacheMB, 10))
	}
	thisRef.policy.SetValue(min(policyIndex(settings.Policy), 1))
}

// change changes the daemon's settings.
func (thisRef *settingsView) change(edit func(*akapi.Settings)) {
	settings := thisRef.settings
	edit(&settings)
	thisRef.view.call(func(ctx context.Context, katalog akapi.Katalog) error {
		changed, err := katalog.SetSettings(ctx, settings)
		if err == nil {
			thisRef.view.app.Do(func() { thisRef.showSettings(changed) })
		}
		return err
	}, nil)
}

// showRegistries shows the registries in order, each row kept and patched.
func (thisRef *settingsView) showRegistries(registries []akapi.Registry) {
	registries = userRegistries(registries)
	shown := make([]ui.Widget, 0, len(registries))
	seen := map[string]bool{}
	for index, registry := range registries {
		seen[registry.ID] = true
		row := thisRef.regRows[registry.ID]
		if row == nil {
			row = newRegistryRow(thisRef, registry.ID)
			thisRef.regRows[registry.ID] = row
		}
		row.set(registry, index, len(registries))
		shown = append(shown, row)
	}
	for id := range thisRef.regRows {
		if !seen[id] {
			delete(thisRef.regRows, id)
		}
	}
	if len(shown) == 0 {
		none := widgets.NewLabel("No registries yet: add one below.")
		none.SetTone(widgets.ToneMuted)
		shown = append(shown, none)
	}
	if !slices.Equal(shown, thisRef.registers.Children()) {
		for _, child := range slices.Clone(thisRef.registers.Children()) {
			if !slices.Contains(shown, child) {
				thisRef.registers.Remove(child)
			}
		}
		for index, child := range shown {
			if children := thisRef.registers.Children(); index >= len(children) || children[index] != child {
				thisRef.registers.Insert(index, child)
			}
		}
	}
}

// registries runs a call that changes the registries, and shows them.
func (thisRef *settingsView) registries(do func(ctx context.Context, katalog akapi.Katalog) ([]akapi.Registry, error)) {
	view := thisRef.view
	view.call(func(ctx context.Context, katalog akapi.Katalog) error {
		registries, err := do(ctx, katalog)
		if err == nil {
			view.app.Do(func() {
				view.setRegistries(registries)
				if view.settings == thisRef {
					thisRef.showRegistries(registries)
				}
			})
		}
		return err
	}, func(error) { view.fetch() })
}

// addRegistry adds the registry typed in; with no root key it warns first
// (trust on first use, spec 6.5).
func (thisRef *settingsView) addRegistry() {
	url, key := strings.TrimSpace(thisRef.addURL.Text()), strings.TrimSpace(thisRef.addKey.Text())
	if url == "" {
		widgets.Notify(thisRef.view.app, "Type the registry's URL first.", widgets.Warning)
		thisRef.addURL.Focus()
		return
	}
	add := func() {
		thisRef.view.call(func(ctx context.Context, katalog akapi.Katalog) error {
			registry, err := katalog.AddRegistry(ctx, akapi.AddRegistryRequest{URL: url, Key: key})
			if err == nil {
				thisRef.view.app.Do(func() {
					thisRef.addURL.SetText("")
					thisRef.addKey.SetText("")
					widgets.Notify(thisRef.view.app, "Added "+registryName(registry)+".", widgets.Info)
				})
			}
			return err
		}, func(error) {
			if thisRef.view.settings == thisRef {
				thisRef.reload()
			}
			thisRef.view.fetch()
		})
	}
	if key != "" {
		add()
		return
	}
	widgets.Confirm(thisRef.view.app, "No root key",
		"Without its root key, the key the registry shows now is trusted from now on (trust on first use): "+
			"anyone between you and it today could stand in for it. Add it anyway?",
		[]string{"Add anyway", "Cancel"}, func(index int) {
			if index == 0 {
				add()
			}
		})
}

// registryRow is a registry in Settings: its name, URL, root key, status,
// on/off, Refresh, Remove, Move up and Move down.
type registryRow struct {
	*ui.Flex
	settings *settingsView
	id       string
	line     *widgets.Label
	status   *widgets.Label
	enabled  *widgets.Checkbox
	up, down *widgets.Button
	remove   *widgets.Button
	locked   *widgets.Label // in Remove's place for the edition's own registries
	position int
}

func newRegistryRow(settings *settingsView, id string) *registryRow {
	made := &registryRow{settings: settings, id: id}
	made.line = widgets.NewLabel(id)
	made.line.SetWrap(true)
	made.status = widgets.NewLabel("")
	made.status.SetWrap(true)
	made.enabled = widgets.NewCheckbox("On", true, func(on bool) {
		settings.registries(func(ctx context.Context, katalog akapi.Katalog) ([]akapi.Registry, error) {
			return katalog.EnableRegistry(ctx, akapi.EnableRequest{ID: id, Enabled: on})
		})
	})
	refresh := widgets.NewButton("Refresh", func() {
		settings.registries(func(ctx context.Context, katalog akapi.Katalog) ([]akapi.Registry, error) {
			return katalog.Refresh(ctx, id)
		})
	})
	made.remove = widgets.NewButton("Remove", func() {
		widgets.Confirm(settings.view.app, "Remove registry", "Remove "+made.line.Text()+"? The apps installed from it stay.",
			[]string{"Remove", "Cancel"}, func(index int) {
				if index == 0 {
					settings.registries(func(ctx context.Context, katalog akapi.Katalog) ([]akapi.Registry, error) {
						return katalog.RemoveRegistry(ctx, id)
					})
				}
			}, widgets.PrimaryButton(0), widgets.DefaultButton(1)) // Remove keeps the accent, Cancel the default (goframework R211, R363)
	})
	move := func(by int) func() {
		return func() {
			position := made.position + by
			settings.registries(func(ctx context.Context, katalog akapi.Katalog) ([]akapi.Registry, error) {
				return katalog.MoveRegistry(ctx, akapi.MoveRequest{ID: id, Position: position})
			})
		}
	}
	made.up = widgets.NewButton("Move up", move(-1))
	made.down = widgets.NewButton("Move down", move(+1))
	made.locked = widgets.NewLabel("Locked")
	made.locked.SetTone(widgets.ToneMuted)
	settings.view.tips.Set(made.locked, "This edition's own registry: it stays")
	buttons := ui.Row(made.enabled, refresh, made.remove, made.locked, made.up, made.down)
	buttons.SetGap(2)
	made.Flex = ui.Column(made.line, made.status, buttons)
	made.SetBorder(true, "")
	made.SetPadding(ui.Symmetric(0, 1))
	return made
}

// showLocked shows Locked in Remove's place for a registry the edition
// keeps.
func (thisRef *registryRow) showLocked() {
	locked := slices.Contains(thisRef.settings.view.brand.Locked, thisRef.id)
	thisRef.remove.SetHidden(locked)
	thisRef.locked.SetHidden(!locked)
}

// set shows a registry as the daemon describes it, at position of count.
func (thisRef *registryRow) set(registry akapi.Registry, position, count int) {
	thisRef.position = position
	thisRef.showLocked()
	root := registry.Root
	if id, _, ok := strings.Cut(root, ":"); ok {
		root = id
	}
	parts := []string{registryName(registry), registry.URL}
	if root != "" {
		parts = append(parts, "root key "+root)
	}
	parts = append(parts, strconv.Itoa(registry.Apps)+" apps")
	thisRef.line.SetText(strings.Join(parts, "  ·  "))
	var status string
	switch {
	case !registry.Enabled:
		status = "off: its apps are not offered (those installed stay)"
	case registry.Problem != "":
		status = "could not be refreshed: " + registry.Problem + "; showing the last good copy"
	case registry.Refreshed != "":
		status = "refreshed " + timeText(registry.Refreshed)
		if registry.Expires != "" {
			status += ", index valid until " + timeText(registry.Expires)
		}
	default:
		status = "not refreshed yet"
	}
	if registry.FirstUse {
		status += "; its root key was trusted on first use"
	}
	thisRef.status.SetText(status)
	if registry.Problem != "" && registry.Enabled {
		thisRef.status.SetTone(widgets.ToneDanger)
	} else {
		thisRef.status.SetTone(widgets.ToneMuted)
	}
	if thisRef.enabled.Checked() != registry.Enabled {
		thisRef.enabled.SetChecked(registry.Enabled)
	}
	thisRef.up.SetDisabled(position == 0)
	thisRef.down.SetDisabled(position == count-1)
}

// timeText is an RFC 3339 time as Settings writes it: "2026-11-18 10:42".
func timeText(text string) string {
	if len(text) >= 16 && text[10] == 'T' {
		return text[:10] + " " + text[11:16]
	}
	return text
}

// showTrust shows the pinned publishers and the key changes waiting.
func (thisRef *settingsView) showTrust(publishers []akapi.Publisher) {
	thisRef.trust.Clear()
	if len(publishers) == 0 {
		none := widgets.NewLabel("No publisher pinned yet: a publisher's key is pinned at its first install.")
		none.SetTone(widgets.ToneMuted)
		none.SetWrap(true)
		thisRef.trust.Add(none)
		return
	}
	for _, publisher := range publishers {
		var keys []string
		for _, key := range publisher.Keys {
			text := key.ID
			switch {
			case key.Revoked != "":
				text += " (revoked)"
			case key.Retired != "":
				text += " (retired)"
			}
			keys = append(keys, text)
		}
		text := publisher.ID + "  ·  keys " + strings.Join(keys, ", ")
		if publisher.Pinned != "" {
			text += "  ·  since " + shortDate(publisher.Pinned)
		}
		if publisher.Vouched != "" {
			text += "  ·  vouched by " + publisher.Vouched
		}
		line := widgets.NewLabel(text)
		line.SetWrap(true)
		thisRef.trust.Add(line)
		if changed := publisher.Changed; changed != nil {
			warning := widgets.NewLabel("Key changed to " + changed.ID + " without a signed rotation: its updates stop until you accept it.")
			warning.SetTone(widgets.ToneDanger)
			warning.SetWrap(true)
			id, key := publisher.ID, changed.ID
			accept := widgets.NewButton("Accept new key", func() {
				thisRef.view.call(func(ctx context.Context, katalog akapi.Katalog) error {
					_, err := katalog.AcceptKey(ctx, akapi.AcceptRequest{Publisher: id, Key: key})
					return err
				}, func(error) {
					if thisRef.view.settings == thisRef {
						thisRef.reload()
					}
					thisRef.view.fetch()
				})
			})
			row := ui.Row(warning, accept)
			row.SetGap(2)
			ui.NodeOf(warning).SetWidth(ui.Fill(1))
			thisRef.trust.Add(row)
		}
	}
}

// showFleet shows the Organisation part while a fleet's rules apply here,
// the page's words.
func (thisRef *settingsView) showFleet(status akapi.FleetStatus) {
	thisRef.org.Clear()
	thisRef.orgGroup.SetHidden(!status.Managed)
	if !status.Managed {
		return
	}
	line := func(text string, tone widgets.LabelTone) {
		label := widgets.NewLabel(text)
		label.SetWrap(true)
		label.SetTone(tone)
		thisRef.org.Add(label)
	}
	line("Managed by "+status.Fleet+" (policy "+strconv.FormatInt(status.Serial, 10)+")", widgets.ToneNormal)
	if status.Enrolled {
		text := "Enrolled as " + status.Machine + " in " + strings.Join(status.Groups, ", ") + " at " + status.URL
		if status.Contact != "" {
			text += ", last contact " + status.Contact
		}
		line(text, widgets.ToneMuted)
	}
	if status.Expired {
		line("The policy has expired: its rules stay, required installs wait for a new one.", widgets.ToneDanger)
	}
	if status.Problem != "" {
		line(status.Problem, widgets.ToneDanger)
	}
}
