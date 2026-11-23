package main

import (
	"context"
	"errors"
	"image"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/codemodify/appkatalog/akapi"
	"github.com/codemodify/appkatalog/internal/launch"
	"github.com/codemodify/appkatalog/internal/open"
	sysopen "goframework.io/system-open"
	colors "goframework.io/terminal-colors"
	ui "goframework.io/terminal-ui"
	widgets "goframework.io/terminal-ui-widgets"
	"goframework.io/terminal-ui-widgets/owntheme"
)

// view is the one list page and what it shows: the daemon's catalogue,
// patched in place as its states change (spec 6.2: no reloads).
type view struct {
	app       *ui.App
	themePath string
	katalog   akapi.Katalog // nil until connected
	// brand is the edition (spec 8.5): appkatalog's own until the daemon
	// tells (Brand, asked once connected)
	brand     akapi.BrandInfo
	brandName *widgets.Label

	catalogue  akapi.CatalogueState
	jobs       []akapi.Job
	rows       []akapi.Row // as shown, in order
	registries []akapi.Registry
	storage    akapi.Storage
	revision   int64 // the catalogue's revision fetched last
	fetching   bool  // a fetch is under way
	again      bool  // and another is asked for after it
	failure    string
	refreshing bool
	selected   string // the selected row's app ID

	tips           *widgets.Tooltips
	root           *ui.Flex
	updateAll      *widgets.Button
	refresh        *widgets.Button
	settingsButton *widgets.Button
	search         *widgets.Input
	searchTimer    *ui.Timer
	installed      *widgets.Checkbox
	registry       *widgets.SelectField
	registryIDs    []string // the filter's choices: "" (All), then each registry's ID
	strip          *ui.Flex
	list           *ui.Flex
	scroll         *widgets.ScrollView
	empty          *widgets.Label
	storageLabel   *widgets.Label
	footer         *ui.Flex
	clearCache     *widgets.Button
	rowsByID       map[string]*appRow

	details  *details
	settings *settingsView

	media        map[string]image.Image
	mediaWaiting map[string][]func(image.Image)
	// openCommand starts an installed app's main command (Open); tests
	// stand in for it.
	openCommand func(command string) error
	// sortBy is the list's order, "name" or "id" (the package name),
	// sortField its choice in the toolbar; lastWords the search shown
	sortBy    string
	sortField *widgets.SelectField
	lastWords string
	// openURL opens a web address in the system's browser (system-open:
	// the framework's opener for a terminal UI's link); tests stand in.
	openURL func(url string) error
}

func newView(app *ui.App, themePath string) *view {
	return &view{app: app, themePath: themePath, brand: akapi.BrandInfo{Name: "App Katalog", PoweredBy: true, UserRegistries: true}, rowsByID: map[string]*appRow{}, media: map[string]image.Image{},
		mediaWaiting: map[string][]func(image.Image){}, openCommand: openShim,
		openURL: func(url string) error { return sysopen.URI(url, "https", "http") }}
}

// openShim starts command through its shim in the user's ~/.appkatalog.
func openShim(command string) error {
	layout, err := launch.UserLayout()
	if err != nil {
		return err
	}
	return open.Command(layout, command)
}

// The keys (spec 6.8) and their commands' names. The list's keys are the
// page's (root), so that a dialog over it does not take them.
var pageKeys = []struct{ name, title, key string }{
	{"page.search", "Search", "ctrl+f"},
	{"page.main", "Install, Update or Open", "ctrl+enter"},
	{"page.installed", "Installed", "ctrl+i"},
	{"page.sort", "Sort by name or package", "ctrl+shift+s"},
	{"page.updateAll", "Update all", "ctrl+shift+u"},
	{"page.refresh", "Refresh", "f5"},
	{"page.settings", "Settings", "ctrl+,"},
	{"page.remove", "Remove…", "delete"},
	{"page.cancel", "Cancel", "ctrl+."},
}

func (thisRef *view) build() ui.Widget {
	app := thisRef.app
	thisRef.tips = widgets.AddTooltips(app)
	// the page's keys alone (spec 6.8): no Ctrl+C quit, no Ctrl+L, no
	// Ctrl+Z; Alt+X quits, every TUI's quit
	app.Bind("app.quit", "alt+x")
	app.Bind("app.redraw")
	app.Bind("app.suspend")

	// the title bar: appkatalog, then Update all (N) while updates wait,
	// Refresh and Settings at its right (spec 6.6, 6.9)
	name := widgets.NewLabel(thisRef.brand.Name)
	name.SetTextStyle(ui.Style{Attributes: colors.Bold})
	thisRef.brandName = name
	thisRef.updateAll = widgets.NewButton("Update all", thisRef.updateAllNow)
	thisRef.updateAll.SetHidden(true)
	thisRef.refresh = widgets.NewButton("Refresh", thisRef.refreshNow)
	thisRef.settingsButton = widgets.NewButton("Settings", func() { thisRef.openSettings() })
	top := ui.Row(name, ui.NewSpacer(), thisRef.updateAll, thisRef.refresh, thisRef.settingsButton)
	top.SetGap(2)
	top.SetHeight(ui.Cells(1))

	// Registries, Installed (N), Sort, Search filling the rest (the
	// owner, 2026-11-23)
	thisRef.search = widgets.NewInput("Search apps")
	thisRef.search.SetWidth(ui.Fill(1))
	thisRef.search.OnChange(func(string) { thisRef.searchSoon() })
	thisRef.search.OnSubmit(func(string) {
		if row, ok := thisRef.current(); ok {
			thisRef.openDetails(row.ID)
		}
	})
	thisRef.installed = widgets.NewCheckbox("Installed (0)", false, func(bool) { thisRef.fetch() })
	thisRef.sortField = widgets.NewSelectField(sortTitles...)
	thisRef.sortBy = loadSort(thisRef.prefsPath())
	thisRef.sortField.SetValue(slices.Index(sortKeys, thisRef.sortBy))
	thisRef.sortField.OnChange(func(any) {
		if index := thisRef.sortField.Index(); index >= 0 && sortKeys[index] != thisRef.sortBy {
			thisRef.setSort(sortKeys[index])
		}
	})
	thisRef.registry = widgets.NewSelectField("All")
	thisRef.registry.SetValue(0)
	thisRef.registryIDs = []string{""}
	thisRef.registry.OnChange(func(any) { thisRef.fetch() })
	registriesLabel := widgets.NewLabel("Registries:")
	registriesLabel.SetWidth(ui.Cells(len("Registries:"))) // the select gives way, not the label
	choices := ui.Row(registriesLabel, thisRef.registry, thisRef.installed, thisRef.sortField)
	choices.SetGap(1)
	filters := newToolbar(choices, thisRef.search)

	// the problems, while they last (spec 6.6)
	thisRef.strip = ui.Column()
	thisRef.strip.SetHidden(true)

	// the list
	thisRef.empty = widgets.NewLabel("Connecting to appkatalogd…")
	thisRef.empty.SetTone(widgets.ToneMuted)
	thisRef.list = ui.Column(thisRef.empty)
	thisRef.scroll = widgets.NewScrollView(thisRef.list)
	thisRef.scroll.SetHeight(ui.Fill(1))
	listBox := ui.Column(thisRef.scroll)
	listBox.SetHeight(ui.Fill(1))
	listBox.SetBorder(true, "")
	thisRef.addListKeys(&thisRef.list.Node, "rows")

	// the storage footer (spec 6.2, the owner's answer 13)
	thisRef.storageLabel = widgets.NewLabel("")
	thisRef.clearCache = widgets.NewButton("Clear cache", thisRef.clearCacheNow)
	footer := ui.Row(thisRef.storageLabel, ui.NewSpacer(), thisRef.clearCache)
	footer.SetHeight(ui.Cells(1))
	footer.SetHidden(true)
	thisRef.footer = footer

	thisRef.root = ui.Column(top, filters, thisRef.strip, listBox, footer)
	thisRef.root.SetPadding(ui.Symmetric(0, 1))
	thisRef.addListKeys(&thisRef.root.Node, "list")
	thisRef.root.AddCommand(ui.Command{Name: "page.clear", Title: "Clear search", Keys: []string{"escape"}, Hidden: true, Handle: func() bool {
		if thisRef.search.Text() == "" {
			return false
		}
		thisRef.search.SetText("")
		thisRef.fetch()
		return true
	}})
	actions := map[string]func(){
		"page.search":    func() { thisRef.search.Focus() },
		"page.main":      func() { thisRef.mainAction() },
		"page.installed": thisRef.toggleInstalled,
		"page.sort":      thisRef.toggleSort,
		"page.updateAll": thisRef.updateAllNow,
		"page.refresh":   thisRef.refreshNow,
		"page.settings":  func() { thisRef.openSettings() },
		"page.remove":    func() { thisRef.removeSelected() },
		"page.cancel":    func() { thisRef.cancelSelected() },
	}
	for _, each := range pageKeys {
		thisRef.root.AddCommand(ui.Command{Name: each.name, Title: each.title, Keys: []string{each.key}, Hidden: true, Run: actions[each.name]})
	}
	app.After(0, thisRef.bindLegacy)
	// A terminal slow to answer at start (one just opened, a busy
	// machine) is known later: its answers decide the keys again.
	app.OnCapabilities(thisRef.bindLegacy)
	thisRef.setTips()
	app.Do(func() { thisRef.search.Focus() })
	return thisRef.root
}

// addListKeys gives node the list's moves (spec 6.8): Up, Down, Page Up,
// Page Down, Home and End, and Enter for the details. The rows' own, so
// the scroll view's Page Up and Page Down do not take them, and the
// page's, from the search or the filters.
func (thisRef *view) addListKeys(node *ui.Node, prefix string) {
	page := func() int { return max(thisRef.scroll.Content().Height/rowLines-1, 1) } // rows of three lines
	moves := []struct {
		name, key string
		to        func(at int) int
	}{
		{"up", "up", func(at int) int { return at - 1 }},
		{"down", "down", func(at int) int { return at + 1 }},
		{"pageUp", "pageup", func(at int) int { return at - page() }},
		{"pageDown", "pagedown", func(at int) int { return at + page() }},
		{"first", "home", func(int) int { return 0 }},
		{"last", "end", func(int) int { return len(thisRef.rows) - 1 }},
	}
	for _, move := range moves {
		key := move.key
		node.AddCommand(ui.Command{Name: prefix + "." + move.name, Keys: []string{move.key}, Hidden: true, Handle: func() bool {
			to := move.to
			if len(thisRef.rows) == 0 {
				return false
			}
			if at := thisRef.selectedIndex(); at >= 0 {
				if !thisRef.list.HasFocus() && (key == "up" || key == "down") {
					to = func(at int) int { return at } // into the list, at the row selected
				}
				thisRef.selectIndex(to(at), true)
			} else {
				thisRef.selectIndex(0, true)
			}
			return true
		}})
	}
}

// legacy tells the terminal does not speak the kitty keyboard protocol,
// so it cannot send every key of the page's (known once the app runs).
func (thisRef *view) legacy() bool { return !thisRef.app.Terminal().Capabilities.KittyKeyboard }

// withLegacy are keys and, in a terminal without the kitty keyboard
// protocol, the same keys on Alt where it cannot send them (legacyKey;
// the owner, 2026-11-18).
func (thisRef *view) withLegacy(keys ...string) []string {
	made := slices.Clone(keys)
	if !thisRef.legacy() {
		return made
	}
	for _, key := range keys {
		if alt := legacyKey(key); alt != "" && !slices.Contains(made, alt) {
			made = append(made, alt)
		}
	}
	return made
}

// bindLegacy gives the page's commands their Alt stand-ins where the
// terminal needs them, once it is known, and the tips that say so.
func (thisRef *view) bindLegacy() {
	for _, each := range pageKeys {
		thisRef.app.Bind(each.name, thisRef.withLegacy(each.key)...)
	}
	thisRef.setTips()
}

// legacyKey is a key's stand-in on Alt where an older terminal cannot
// send it, "" where it can: Ctrl with Enter, a digit or a punctuation
// mark, Ctrl+Shift with a letter, Ctrl+I (it arrives as Tab), Ctrl+H and
// Ctrl+M (Backspace, Enter).
func legacyKey(key string) string {
	lower := strings.ToLower(key)
	rest, ok := strings.CutPrefix(lower, "ctrl+")
	if !ok || strings.HasPrefix(rest, "alt+") {
		return ""
	}
	letter, shifted := strings.CutPrefix(rest, "shift+")
	switch {
	case rest == "enter" || rest == "shift+enter":
	case rest == "h" || rest == "i" || rest == "m":
	case shifted && len(letter) == 1 && letter[0] >= 'a' && letter[0] <= 'z':
	case len(rest) == 1 && !(rest[0] >= 'a' && rest[0] <= 'z'):
	default:
		return ""
	}
	return "alt+" + rest
}

// keyName is a key as the tips write it: "Ctrl+Shift+U", and its Alt
// stand-in where the terminal needs one ("Ctrl+Enter or Alt+Enter").
func (thisRef *view) keyName(key string) string {
	written := func(key string) string {
		parts := strings.Split(key, "+")
		for index, part := range parts {
			switch {
			case part == "":
				parts[index] = "+"
			case len(part) == 1:
				parts[index] = strings.ToUpper(part)
			case part == "pageup":
				parts[index] = "Page Up"
			case part == "pagedown":
				parts[index] = "Page Down"
			default:
				parts[index] = strings.ToUpper(part[:1]) + part[1:]
			}
		}
		return strings.Join(parts, "+")
	}
	text := written(key)
	if thisRef.app.Terminal().Capabilities.Answered && thisRef.legacy() {
		if alt := legacyKey(key); alt != "" {
			text += " or " + written(alt)
		}
	}
	return text
}

// setTips gives the top's controls their tips: what each does, its key.
func (thisRef *view) setTips() {
	tip := func(widget ui.Widget, text, key string) { thisRef.tips.Set(widget, text+" ("+thisRef.keyName(key)+")") }
	tip(thisRef.updateAll, "Update every app with an update waiting", "ctrl+shift+u")
	tip(thisRef.refresh, "Read every registry again", "f5")
	tip(thisRef.settingsButton, "Settings: appearance, registries, updates, storage, trust", "ctrl+,")
	tip(thisRef.search, "Search by title, summary, publisher, tags and ID", "ctrl+f")
	tip(thisRef.installed, "Show installed apps only; the count is the updates waiting", "ctrl+i")
	thisRef.tips.Set(thisRef.registry, "Show one registry's apps, or all")
	thisRef.tips.Set(thisRef.clearCache, "Empty the download and picture cache")
}

// copyCommand copies an app's install command (through the terminal,
// OSC 52, where it takes it) and says so; where the terminal may not take
// copies, it shows the command to copy by hand.
func (thisRef *view) copyCommand(id string) {
	command := installCommand(id)
	app := thisRef.app
	app.Clipboard().Copy(command)
	if app.Terminal().Capabilities.Clipboard {
		widgets.Notify(app, "Copied: "+command, widgets.Info)
		return
	}
	widgets.Alert(app, "Install command", "This terminal may not take copies. The command:\n\n"+command, nil)
}

// connected starts showing the daemon's catalogue.
func (thisRef *view) connected(katalog akapi.Katalog) {
	thisRef.katalog = katalog
	thisRef.failure = ""
	thisRef.empty.SetText("Loading the catalogue…")
	thisRef.fetch()
	thisRef.app.Go(func(ctx context.Context) {
		brand, err := katalog.Brand(ctx)
		if err == nil {
			thisRef.app.Do(func() { thisRef.showBrand(brand) })
		}
	})
}

// showBrand shows the edition: its name in the title bar, in its accent
// colour where it has one for the theme shown (Settings' About, its
// registries and its credit are Settings').
func (thisRef *view) showBrand(brand akapi.BrandInfo) {
	thisRef.brand = brand
	if brand.ID == "" {
		return // appkatalog's own edition
	}
	thisRef.brandName.SetText(brand.Name)
	thisRef.app.SetTitle(brand.Name)
	thisRef.brandAccent()
	if thisRef.settings != nil {
		thisRef.settings.showBrand()
	}
}

// brandAccent draws the edition's name in its accent: AccentDark on the
// dark theme, Accent on the light one; the text's colour without one.
func (thisRef *view) brandAccent() {
	style := ui.Style{Attributes: colors.Bold}
	accent := thisRef.brand.Accent
	if owntheme.Read(thisRef.themePath) == owntheme.Dark && thisRef.settings == nil || thisRef.settings != nil && thisRef.settings.themes.Chosen() == owntheme.Dark {
		accent = thisRef.brand.AccentDark
	}
	if color, err := colors.Hex(accent); err == nil && accent != "" {
		style.Foreground = color
	}
	thisRef.brandName.SetTextStyle(style)
}

// unreachable says the daemon could not be reached.
func (thisRef *view) unreachable(err error) {
	thisRef.failure = "appkatalogd does not answer: " + err.Error()
	thisRef.empty.SetText("Not connected to appkatalogd.")
	thisRef.showProblems()
}

// call runs a call to the daemon off the UI goroutine; a failure is told
// in a toast. done, when given, runs on the UI goroutine after it.
func (thisRef *view) call(do func(ctx context.Context, katalog akapi.Katalog) error, done func(err error)) {
	katalog := thisRef.katalog
	if katalog == nil {
		widgets.Notify(thisRef.app, "Not connected to appkatalogd yet.", widgets.Warning)
		return
	}
	thisRef.app.Go(func(ctx context.Context) {
		err := do(ctx, katalog)
		thisRef.app.Do(func() {
			if err != nil && !errors.Is(err, context.Canceled) {
				widgets.Notify(thisRef.app, err.Error(), widgets.Failure)
			}
			if done != nil {
				done(err)
			}
		})
	})
}

// filter is what the list asks the daemon for.
func (thisRef *view) filter() akapi.Filter {
	filter := akapi.Filter{Words: strings.TrimSpace(thisRef.search.Text()), Installed: thisRef.installed.Checked()}
	if index := thisRef.registry.Index(); index > 0 && index < len(thisRef.registryIDs) {
		filter.Registry = thisRef.registryIDs[index]
	}
	return filter
}

// searchSoon asks again 80 ms after the last key typed (spec 6.2).
func (thisRef *view) searchSoon() {
	if thisRef.searchTimer != nil {
		thisRef.searchTimer.Stop()
	}
	thisRef.searchTimer = thisRef.app.After(80*time.Millisecond, thisRef.fetch)
}

// fetch asks the daemon for the catalogue, the registries and the sizes,
// one ask at a time (one more after it when asked meanwhile), and shows
// them once they come: off the UI goroutine.
func (thisRef *view) fetch() {
	if thisRef.katalog == nil {
		return
	}
	if thisRef.fetching {
		thisRef.again = true
		return
	}
	thisRef.fetching = true
	filter, revision, katalog := thisRef.filter(), thisRef.catalogue.Revision, thisRef.katalog
	thisRef.app.Go(func(ctx context.Context) {
		rows, err := katalog.Catalogue(ctx, filter)
		registries, registriesErr := katalog.Registries(ctx)
		storage, storageErr := katalog.Storage(ctx)
		thisRef.app.Do(func() {
			thisRef.fetching = false
			switch {
			case err != nil:
				thisRef.failure = "The catalogue could not be read: " + err.Error()
			case registriesErr != nil:
				thisRef.failure = "The registries could not be read: " + registriesErr.Error()
			default:
				thisRef.failure = ""
			}
			if err == nil {
				thisRef.revision = revision
				thisRef.showRows(rows, filter.Words)
			}
			if registriesErr == nil {
				thisRef.setRegistries(registries)
			}
			if storageErr == nil {
				thisRef.showStorage(storage)
			}
			thisRef.showProblems()
			if thisRef.details != nil {
				thisRef.details.reload()
			}
			if thisRef.settings != nil {
				thisRef.settings.reload()
			}
			if thisRef.again {
				thisRef.again = false
				thisRef.fetch()
			}
		})
	})
}

// catalogueState takes the daemon's catalogue state: the counts at once,
// the rows asked again when it changed.
func (thisRef *view) catalogueState(state akapi.CatalogueState) {
	changed := state.Revision != thisRef.catalogue.Revision
	thisRef.catalogue = state
	thisRef.showCounts()
	thisRef.showProblems()
	if changed {
		thisRef.fetch()
	}
}

// jobsState takes the jobs' state: each row's progress patched in place.
func (thisRef *view) jobsState(state akapi.JobsState) {
	thisRef.jobs = state.Jobs
	for _, row := range thisRef.rowsByID {
		row.setJobs(thisRef.jobFor(row.row.ID))
	}
	if thisRef.details != nil {
		thisRef.details.showJob()
	}
}

// jobFor is an app's last job: the one running, else the last that ended.
func (thisRef *view) jobFor(id string) *akapi.Job {
	var last *akapi.Job
	for index := range thisRef.jobs {
		job := &thisRef.jobs[index]
		if job.App != id {
			continue
		}
		if !job.Over() {
			return job
		}
		last = job
	}
	return last
}

// showCounts shows the updates waiting: Update all (N), only while some
// do, and the count on Installed (spec 6.2).
func (thisRef *view) showCounts() {
	count := thisRef.catalogue.Updates
	thisRef.updateAll.SetTitle("Update all (" + strconv.Itoa(count) + ")")
	if thisRef.updateAll.Hidden() != (count == 0) {
		thisRef.updateAll.SetHidden(count == 0)
	}
	if title := "Installed (" + strconv.Itoa(count) + ")"; thisRef.installed.Title() != title {
		thisRef.installed.SetTitle(title) // the count in the box's own title (goframework R319)
	}
}

// showProblems shows the daemon's problems, and the TUI's own, in the
// strip while they last.
func (thisRef *view) showProblems() {
	var texts []string
	if thisRef.failure != "" {
		texts = append(texts, thisRef.failure)
	}
	for _, problem := range thisRef.catalogue.Problems {
		texts = append(texts, problem.Text)
	}
	thisRef.strip.Clear()
	for _, text := range texts {
		label := widgets.NewLabel(text)
		label.SetTone(widgets.ToneDanger)
		label.SetWrap(true)
		thisRef.strip.Add(label)
	}
	thisRef.strip.SetHidden(len(texts) == 0)
}

// showStorage shows the sizes in the footer.
func (thisRef *view) showStorage(storage akapi.Storage) {
	thisRef.storage = storage
	thisRef.storageLabel.SetText(storageText(storage))
	thisRef.footer.SetHidden(false)
}

// setRegistries keeps the registries and offers them in the filter, by
// name (spec 6.3: never the URL).
func (thisRef *view) setRegistries(registries []akapi.Registry) {
	thisRef.registries = registries
	chosen := ""
	if index := thisRef.registry.Index(); index > 0 && index < len(thisRef.registryIDs) {
		chosen = thisRef.registryIDs[index]
	}
	names, ids := []string{"All"}, []string{""}
	for _, registry := range registries {
		names = append(names, registryName(registry))
		ids = append(ids, registry.ID)
	}
	if slices.Equal(ids, thisRef.registryIDs) && thisRef.registry.Index() >= 0 {
		return
	}
	thisRef.registryIDs = ids
	thisRef.registry.SetOptions(names...)
	at := max(slices.Index(ids, chosen), 0)
	thisRef.registry.SetValue(at)
	if at == 0 && chosen != "" { // the registry filtered on is gone: All
		thisRef.fetch()
	}
}

// registryName is a registry's name, its ID where it has none.
func registryName(registry akapi.Registry) string {
	if registry.Name != "" {
		return registry.Name
	}
	return registry.ID
}

// registryNamed is the name of the registry of an ID.
func (thisRef *view) registryNamed(id string) string {
	for _, registry := range thisRef.registries {
		if registry.ID == id {
			return registryName(registry)
		}
	}
	return id
}

// showRows shows the rows in the list's order, each row's widget kept and
// patched in place, the selection and the focus kept on their app.
func (thisRef *view) showRows(rows []akapi.Row, words string) {
	thisRef.lastWords = words
	sortRows(rows, words, thisRef.sortBy)
	focusedRow := thisRef.focusedRow()
	thisRef.rows = rows
	seen := map[string]bool{}
	order := make([]ui.Widget, 0, len(rows))
	for _, row := range rows {
		seen[row.ID] = true
		widget := thisRef.rowsByID[row.ID]
		if widget == nil {
			widget = newAppRow(thisRef)
			thisRef.rowsByID[row.ID] = widget
		}
		widget.set(row, thisRef.jobFor(row.ID))
		order = append(order, widget)
	}
	for id := range thisRef.rowsByID {
		if !seen[id] {
			delete(thisRef.rowsByID, id)
		}
	}
	if len(rows) == 0 {
		switch {
		case thisRef.filter().Words != "":
			thisRef.empty.SetText("No app matches the search.")
		case thisRef.installed.Checked():
			thisRef.empty.SetText("No app is installed.")
		default:
			thisRef.empty.SetText("No apps yet: add a registry in Settings.")
		}
		order = append(order, thisRef.empty)
	}
	if !slices.Equal(order, thisRef.list.Children()) {
		hadFocus := thisRef.list.HasFocus()
		for _, child := range slices.Clone(thisRef.list.Children()) {
			if !slices.Contains(order, child) {
				thisRef.list.Remove(child)
			}
		}
		for index, child := range order {
			if children := thisRef.list.Children(); index >= len(children) || children[index] != child {
				thisRef.list.Insert(index, child)
			}
		}
		if hadFocus && focusedRow != nil && thisRef.rowsByID[focusedRow.row.ID] == focusedRow {
			focusedRow.Focus()
		} else if hadFocus && len(rows) > 0 && !thisRef.list.HasFocus() {
			thisRef.selectIndex(0, true)
		}
	}
	if thisRef.selectedIndex() < 0 && len(rows) > 0 {
		thisRef.selected = rows[0].ID
	}
	thisRef.list.Invalidate()
}

// focusedRow is the row holding the focus, nil for none.
func (thisRef *view) focusedRow() *appRow {
	for node := thisRef.app.Focused(); node != nil; node = ui.NodeOf(node).Parent() {
		if row, ok := node.(*appRow); ok {
			return row
		}
	}
	return nil
}

// selectedIndex is the selected row's place, -1 for none.
func (thisRef *view) selectedIndex() int {
	if row := thisRef.focusedRow(); row != nil {
		thisRef.selected = row.row.ID
	}
	return slices.IndexFunc(thisRef.rows, func(row akapi.Row) bool { return row.ID == thisRef.selected })
}

// selectIndex selects the row at index (kept within the rows), and gives
// it the focus when focus says so.
func (thisRef *view) selectIndex(index int, focus bool) {
	if len(thisRef.rows) == 0 {
		return
	}
	index = min(max(index, 0), len(thisRef.rows)-1)
	thisRef.selected = thisRef.rows[index].ID
	if widget := thisRef.rowsByID[thisRef.selected]; widget != nil && focus {
		widget.Focus()
	}
	thisRef.list.Invalidate()
}

// current is the selected row.
func (thisRef *view) current() (akapi.Row, bool) {
	if index := thisRef.selectedIndex(); index >= 0 {
		return thisRef.rows[index], true
	}
	return akapi.Row{}, false
}

// toolbar is the filters (the owner, 2026-11-23): Registries, Installed,
// Sort and the search on one line where the terminal is wide, the search
// alone on a second line where it is not.
type toolbar struct {
	ui.Node
	choices *ui.Flex
	search  ui.Widget
}

// toolbarOneLine is the width from which the toolbar takes one line.
const toolbarOneLine = 110

func newToolbar(choices *ui.Flex, search ui.Widget) *toolbar {
	made := &toolbar{choices: choices, search: search}
	made.Add(choices, search)
	return made
}

func (thisRef *toolbar) Measure(constraints ui.Constraints) ui.Size {
	height := 2
	if constraints.Max.Width >= toolbarOneLine {
		height = 1
	}
	return constraints.Constrain(ui.Size{Width: constraints.Max.Width, Height: height})
}

func (thisRef *toolbar) Paint(*ui.Painter) {}

func (thisRef *toolbar) Arrange(content ui.Rect) {
	if content.Width >= toolbarOneLine {
		width := min(ui.Measure(thisRef.choices, ui.Loose(ui.Size{Width: content.Width, Height: 1})).Width, content.Width)
		ui.Place(thisRef.choices, ui.Rect{X: content.X, Y: content.Y, Width: width, Height: 1})
		ui.Place(thisRef.search, ui.Rect{X: content.X + width + 2, Y: content.Y, Width: max(content.Width-width-2, 0), Height: 1})
		return
	}
	ui.Place(thisRef.choices, ui.Rect{X: content.X, Y: content.Y, Width: content.Width, Height: 1})
	ui.Place(thisRef.search, ui.Rect{X: content.X, Y: content.Y + 1, Width: content.Width, Height: 1})
}

// toggleSort turns the sort from the app's name to its package name and
// back (Ctrl+Shift+S, the same key in the GUI and the WUI).
func (thisRef *view) toggleSort() {
	next := "id"
	if thisRef.sortBy == "id" {
		next = "name"
	}
	thisRef.sortField.SetValue(slices.Index(sortKeys, next))
	thisRef.setSort(next)
}

// setSort orders the list again and keeps the choice (this TUI's own, as
// its theme is).
func (thisRef *view) setSort(by string) {
	thisRef.sortBy = by
	saveSort(thisRef.prefsPath(), by)
	thisRef.showRows(slices.Clone(thisRef.rows), thisRef.lastWords)
}

// prefsPath is the file this TUI's own choices are kept in, beside its
// theme's; "" when the theme's is not known (tests).
func (thisRef *view) prefsPath() string {
	if thisRef.themePath == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(thisRef.themePath), "appkatalog-tui.json")
}

// toggleInstalled turns Installed (Ctrl+I).
func (thisRef *view) toggleInstalled() {
	thisRef.installed.SetChecked(!thisRef.installed.Checked())
	thisRef.fetch()
}

// mainAction is the selected row's main action (Ctrl+Enter): Install,
// Update or Open; Retry after a failure.
func (thisRef *view) mainAction() {
	row, ok := thisRef.current()
	if !ok {
		return
	}
	thisRef.act(row, thisRef.jobFor(row.ID))
}

// act does a row's main action.
func (thisRef *view) act(row akapi.Row, job *akapi.Job) {
	switch action := mainOf(row, job); action {
	case actionCancel, actionNone:
	case actionRetry:
		thisRef.retry(*job)
	case actionInstall:
		thisRef.install(row.ID, "", false)
	case actionUpdate:
		thisRef.update(row.ID)
	case actionOpen:
		thisRef.openApp(row)
	case actionRemove:
		thisRef.openRemove(row.ID)
	}
}

// update starts an app's update.
func (thisRef *view) update(id string) {
	thisRef.call(func(ctx context.Context, katalog akapi.Katalog) error {
		_, err := katalog.Update(ctx, akapi.UpdateRequest{IDs: []string{id}})
		return err
	}, nil)
}

// retry starts a failed job again.
func (thisRef *view) retry(job akapi.Job) {
	switch job.Kind {
	case "update":
		thisRef.update(job.App)
	case "remove":
		thisRef.remove(job.App, []string{job.Version}, false, false)
	default:
		thisRef.install(job.App, job.Version, false)
	}
}

// remove removes versions of an app, or the whole app (all), with its
// data when asked.
func (thisRef *view) remove(id string, versions []string, all, data bool) {
	thisRef.call(func(ctx context.Context, katalog akapi.Katalog) error {
		if all {
			_, err := katalog.Remove(ctx, akapi.RemoveRequest{ID: id, Data: data})
			return err
		}
		for _, version := range versions {
			if _, err := katalog.Remove(ctx, akapi.RemoveRequest{ID: id, Version: version}); err != nil {
				return err
			}
		}
		return nil
	}, nil)
}

// openApp starts the app's main command (Open), through its shim, as a
// process of this program's own, detached (spec 6.2).
func (thisRef *view) openApp(row akapi.Row) {
	if err := thisRef.openCommand(row.Command); err != nil {
		widgets.Notify(thisRef.app, "Could not open "+titleOf(row)+": "+err.Error(), widgets.Failure)
		return
	}
	widgets.Notify(thisRef.app, "Opened "+titleOf(row), widgets.Info)
}

// openLink opens a URL the details show in the system's browser.
func (thisRef *view) openLink(url string) {
	if err := thisRef.openURL(url); err != nil {
		widgets.Notify(thisRef.app, "Could not open "+url+": "+err.Error(), widgets.Failure)
	}
}

// cancel cancels a job.
func (thisRef *view) cancel(job string) {
	thisRef.call(func(ctx context.Context, katalog akapi.Katalog) error {
		_, err := katalog.Cancel(ctx, job)
		return err
	}, nil)
}

// cancelSelected cancels the selected row's job (Ctrl+.).
func (thisRef *view) cancelSelected() {
	if row, ok := thisRef.current(); ok {
		if job := thisRef.jobFor(row.ID); job != nil && !job.Over() {
			thisRef.cancel(job.ID)
		}
	}
}

// removeSelected asks to remove the selected app (Delete).
func (thisRef *view) removeSelected() {
	if row, ok := thisRef.current(); ok && len(row.Installed) > 0 && !required(row) {
		thisRef.openRemove(row.ID)
	}
}

// updateAllNow updates every app with an update waiting (Ctrl+Shift+U).
func (thisRef *view) updateAllNow() {
	if thisRef.catalogue.Updates == 0 {
		return
	}
	thisRef.call(func(ctx context.Context, katalog akapi.Katalog) error {
		_, err := katalog.Update(ctx, akapi.UpdateRequest{All: true})
		return err
	}, nil)
}

// refreshNow reads every registry again (F5), the button saying so
// meanwhile; the catalogue's state brings the rows.
func (thisRef *view) refreshNow() {
	if thisRef.refreshing || thisRef.katalog == nil {
		return
	}
	thisRef.refreshing = true
	thisRef.refresh.SetTitle("Refreshing…")
	thisRef.call(func(ctx context.Context, katalog akapi.Katalog) error {
		_, err := katalog.Refresh(ctx, "")
		return err
	}, func(error) {
		thisRef.refreshing = false
		thisRef.refresh.SetTitle("Refresh")
		thisRef.fetch()
	})
}

// clearCacheNow empties the cache.
func (thisRef *view) clearCacheNow() {
	thisRef.call(func(ctx context.Context, katalog akapi.Katalog) error {
		storage, err := katalog.ClearCache(ctx)
		if err == nil {
			thisRef.app.Do(func() { thisRef.showStorage(storage) })
		}
		return err
	}, nil)
}

// picture gets a picture the daemon made (Media), once, and gives it to
// show on the UI goroutine.
func (thisRef *view) picture(id string, show func(image.Image)) {
	if id == "" || thisRef.katalog == nil {
		return
	}
	if picture, ok := thisRef.media[id]; ok {
		show(picture)
		return
	}
	waiting, asked := thisRef.mediaWaiting[id]
	thisRef.mediaWaiting[id] = append(waiting, show)
	if asked {
		return
	}
	katalog := thisRef.katalog
	thisRef.app.Go(func(ctx context.Context) {
		data, err := katalog.Media(ctx, id)
		var picture image.Image
		if err == nil {
			picture, err = decodePNG(data)
		}
		thisRef.app.Do(func() {
			shows := thisRef.mediaWaiting[id]
			delete(thisRef.mediaWaiting, id)
			if err != nil {
				return // the letter tile, or the caption, stays
			}
			thisRef.media[id] = picture
			for _, show := range shows {
				show(picture)
			}
		})
	})
}
