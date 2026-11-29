package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/codemodify/appkatalog/akapi"
	ui "goframework.io/terminal-ui"
	widgets "goframework.io/terminal-ui-widgets"
	"goframework.io/terminal-ui-widgets/owntheme"
	"goframework.io/terminal-ui/uitest"
	"goframework.io/terminal/input"
)

// start runs the view against a fake daemon, connected, its catalogue
// shown.
func start(t *testing.T, options ...uitest.Option) (*uitest.Driver, *view, *fakeKatalog) {
	t.Helper()
	return startWith(t, newFake(), options...)
}

// startWith is start against the fake daemon given.
func startWith(t *testing.T, fake *fakeKatalog, options ...uitest.Option) (*uitest.Driver, *view, *fakeKatalog) {
	t.Helper()
	driver := uitest.NewDriver(t, append([]uitest.Option{uitest.Size(110, 34), uitest.WithOptions(ui.Options{Mouse: ui.MouseAll})}, options...)...)
	thisRef := newView(driver.App, "")
	owntheme.Apply(driver.App, "") // Light, as the program starts
	thisRef.openCommand = func(kind, command string) error {
		fake.lock.Lock()
		defer fake.lock.Unlock()
		fake.note("open %s %s", kind, command)
		return nil
	}
	thisRef.openURL = func(url string) error {
		fake.lock.Lock()
		defer fake.lock.Unlock()
		fake.note("open %s", url)
		return nil
	}
	driver.Start(thisRef.build())
	driver.App.Do(func() {
		thisRef.connected(fake)
		thisRef.catalogueState(akapi.CatalogueState{Revision: 1, Updates: 1, Problems: []akapi.Problem{}})
	})
	driver.Wait(func() bool { return len(thisRef.rows) == 4 && strings.Contains(driver.Screen(), "Cache 412 MB") })
	return driver, thisRef, fake
}

// screenshot keeps the screen as text where SCREENSHOTS names a folder.
func screenshot(t *testing.T, driver *uitest.Driver, name string) {
	if folder := os.Getenv("SCREENSHOTS"); folder != "" {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(driver.Screen()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// line is the screen's line holding text.
func line(driver *uitest.Driver, text string) (string, int) {
	for y, each := range driver.Lines() {
		if strings.Contains(each, text) {
			return each, y
		}
	}
	return "", -1
}

// rowOf is an app's row on the screen: its two lines (the title, the
// install command with the versions after it), versions the second again
// (the owner, 2026-11-23), and the first one's y.
func rowOf(driver *uitest.Driver, id string) (title, command, versions string, y int) {
	lines := driver.Lines()
	for at, each := range lines {
		if strings.Contains(each, "appk install "+id+" ") && at > 0 {
			return lines[at-1], each, each, at - 1
		}
	}
	// the install line cut before the versions: "appk install exa…"
	for at, each := range lines {
		_, after, found := strings.Cut(each, "appk install ")
		token, _, _ := strings.Cut(after, " ")
		token = strings.TrimSuffix(token, "…")
		if found && at > 0 && token != "" && strings.HasPrefix(id, token) {
			return lines[at-1], each, each, at - 1
		}
	}
	return "", "", "", -1
}

// TestTheList: the title bar, the filters, the rows in order (updates
// first, then installed, then the rest, each by title), each with its full
// ID, the version pair (the installed one red, and Update), "not
// installed" with Install and the download size, the badges in words, the
// storage footer.
func TestTheList(t *testing.T) {
	driver, thisRef, _ := start(t)
	screen := driver.Screen()
	top := driver.Lines()[0]
	if !inOrder(top, "App Katalog", "Update all (1)", "Refresh", "Settings") {
		t.Fatalf("the title bar: %q", top)
	}
	for _, want := range []string{"Search apps", "[ ] installed", "All registries",
		"Apps 1.4 GB (old versions 310 MB) · Cache 412 MB", "Clear cache"} {
		if !strings.Contains(screen, want) {
			t.Errorf("%q not shown:\n%s", want, screen)
		}
	}
	var order []string
	for _, row := range thisRef.rows {
		order = append(order, row.Title)
	}
	if !slices.Equal(order, []string{"Commander", "Hello", "Old Tool", "Zeta"}) {
		t.Fatalf("the order: %v", order)
	}
	commander, command, versions, y := rowOf(driver, "codemodify.net/commander")
	if !inOrder(commander, "Commander", "Update") || !inOrder(command, "$ appk install codemodify.net/commander", "Copy") ||
		!inOrder(versions, "Approved", "2026.11.18 -> 2026.11.01") {
		t.Fatalf("the update's row:\n%s\n%s\n%s", commander, command, versions)
	}
	at := strings.Index(versions, "2026.11.01")
	x := len([]rune(versions[:at]))
	if cell := driver.Cell(x, y+1); cell.Style.Foreground == driver.Cell(x-5, y+1).Style.Foreground {
		t.Errorf("the installed version waiting for an update is not in its own colour (red): %+v", cell.Style)
	}
	// the owner, 2026-11-22: title / install line / versions; no ID line, no summary, no registry
	if zeta, command, versions, zy := rowOf(driver, "example.com/zeta"); !inOrder(zeta, "Zeta", "Install 3.1 MB") ||
		!inOrder(command, "$ appk install example.com/zeta", "Copy") || !inOrder(versions, "1.4.0 -> ×·×·×") {
		t.Fatalf("the row not installed:\n%s\n%s\n%s", zeta, command, versions)
	} else if row := zeta + command + versions; strings.Contains(row, "Searches files") || strings.Contains(row, "test.example") || strings.Contains(row, "not installed") {
		t.Fatalf("the row shows the summary, the registry or words for not installed:\n%s\n%s\n%s", zeta, command, versions)
	} else if lines := driver.Lines(); zy+3 < len(lines) && strings.TrimSpace(lines[zy+3]) == "example.com/zeta" {
		t.Fatalf("an ID line under the row")
	} else {
		at := strings.Index(versions, "×")
		x := len([]rune(versions[:at]))
		if cell := driver.Cell(x, zy+1); cell.Style.Foreground == driver.Cell(x-5, zy+1).Style.Foreground {
			t.Errorf("the crosses for not installed are not red: %+v", cell.Style)
		}
	}
	if hello, _, versions, _ := rowOf(driver, "example.com/hello"); !inOrder(hello, "Hello", "Run") || !strings.Contains(versions, "2.0 -> 2.0") || strings.Contains(hello, "Update") {
		t.Fatalf("the installed row: %q %q", hello, versions)
	}
	if old, _, versions, _ := rowOf(driver, "example.com/old"); !inOrder(old, "Old Tool") || !inOrder(versions, "Withdrawn", "source unavailable", "2.1.0") {
		t.Fatalf("the withdrawn row:\n%s\n%s", old, versions)
	}
	// the row's Copy: exactly its install command
	_, _, _, zetaY := rowOf(driver, "example.com/zeta")
	copyX := strings.Index(driver.Lines()[zetaY+1], "Copy")
	driver.Click(len([]rune(driver.Lines()[zetaY+1][:copyX]))+1, zetaY+1)
	driver.Wait(func() bool { return driver.App.Clipboard().Paste() == "appk install example.com/zeta" })
	// the page's keys alone: no key hints, no Ctrl+C quit
	driver.Press("ctrl+c", "ctrl+l", "ctrl+q")
	driver.Settle()
	select {
	case <-driver.App.Done():
		t.Fatal("a key the page has not quit the TUI")
	default:
	}
	screenshot(t, driver, "tui-list.txt")
	t.Logf("\n%s", driver.Screen())
}

// inOrder says each of words is in text, each after the one before.
func inOrder(text string, words ...string) bool {
	at := -1
	for _, word := range words {
		next := strings.Index(text[max(at, 0):], word)
		if next < 0 {
			return false
		}
		at = max(at, 0) + next + len(word)
	}
	return true
}

// TestKeys: Ctrl+F, the moves, Ctrl+Enter's main action per row, Ctrl+I,
// Ctrl+Shift+U, F5, Delete, Ctrl+., Escape, Alt+X.
func TestKeys(t *testing.T) {
	driver, thisRef, fake := start(t)
	driver.Press("ctrl+f")
	if !thisRef.search.Focused() {
		t.Fatal("Ctrl+F did not focus Search")
	}
	driver.Press("down") // from the search, into the list: the first row
	driver.Wait(func() bool { return thisRef.selected == "codemodify.net/commander" && thisRef.list.HasFocus() })
	driver.Press("ctrl+enter")
	driver.Wait(func() bool { return fake.called("update codemodify.net/commander") })
	driver.Press("down", "ctrl+enter") // Hello: Run
	driver.Wait(func() bool { return fake.called("open gui hello") })
	driver.Press("end", "ctrl+enter") // Zeta: Install
	driver.Wait(func() bool { return thisRef.selected == "example.com/zeta" && fake.called("install example.com/zeta ") })
	driver.Press("home")
	driver.Wait(func() bool { return thisRef.selected == "codemodify.net/commander" })
	driver.Press("pagedown")
	driver.Wait(func() bool { return thisRef.selected == "example.com/zeta" })
	driver.Press("ctrl+shift+u")
	driver.Wait(func() bool { return fake.called("update all") })
	driver.Press("f5")
	driver.Wait(func() bool { return fake.called("refresh ") })

	// a job running: Ctrl+. cancels it
	driver.App.Do(func() {
		thisRef.jobsState(akapi.JobsState{Jobs: []akapi.Job{{ID: "j1", App: "example.com/zeta", Kind: "install", Phase: akapi.PhaseDownload, Done: 8_100_000, Total: 24_000_000}}})
	})
	driver.Wait(func() bool { return strings.Contains(driver.Screen(), "Downloading 8.1 of 24 MB") })
	if zeta, _, versions, _ := rowOf(driver, "example.com/zeta"); !inOrder(zeta, "Zeta", "Cancel") || !strings.Contains(versions, "Downloading 8.1 of 24 MB") || strings.Contains(versions, "×") {
		t.Fatalf("the row's progress: %q %q", zeta, versions)
	}
	screenshot(t, driver, "tui-progress.txt")
	driver.Press("ctrl+.")
	driver.Wait(func() bool { return fake.called("cancel j1") })

	// Ctrl+I: installed only, the daemon asked again
	driver.Press("ctrl+i")
	driver.Wait(func() bool { return thisRef.installed.Checked() && len(thisRef.rows) == 3 })
	driver.Press("ctrl+i")
	driver.Wait(func() bool { return !thisRef.installed.Checked() && len(thisRef.rows) == 4 })

	// Delete asks first
	driver.Press("home", "down", "delete")
	driver.Wait(func() bool { return strings.Contains(driver.Screen(), "Which versions of Hello to remove") })
	if screen := driver.Screen(); !strings.Contains(screen, "[x] 2.0 (active)") || !strings.Contains(screen, "[x] 1.0") || !strings.Contains(screen, "[ ] Also delete its data (12 MB)") {
		t.Fatalf("the Remove dialog:\n%s", screen)
	}
	screenshot(t, driver, "tui-remove.txt")
	driver.Press("escape")
	driver.Wait(func() bool { return !strings.Contains(driver.Screen(), "Which versions") })
	if fake.called("remove example.com/hello  data=false") {
		t.Fatal("removed without being asked")
	}

	// Escape clears the search
	driver.Press("ctrl+f")
	driver.Type("zet")
	driver.Wait(func() bool { return len(thisRef.rows) == 1 })
	driver.Press("escape")
	driver.Wait(func() bool { return thisRef.search.Text() == "" && len(thisRef.rows) == 4 })

	driver.Press("alt+x")
	driver.Wait(func() bool {
		select {
		case <-driver.App.Done():
			return true
		default:
			return false
		}
	})
}

// TestLegacyStandIns: a terminal without the kitty keyboard protocol gets
// Alt with the same key where it cannot send Ctrl's, and its tips say so;
// one with the protocol has the page's keys alone.
func TestLegacyStandIns(t *testing.T) {
	driver, thisRef, fake := start(t, uitest.Legacy())
	driver.Press("ctrl+f", "down", "alt+enter")
	driver.Wait(func() bool { return fake.called("update codemodify.net/commander") })
	driver.Press("alt+,")
	driver.Wait(func() bool { return thisRef.settings != nil })
	if tip := thisRef.tips.Tooltip(thisRef.settingsButton); !strings.Contains(tip, "Ctrl+, or Alt+,") {
		t.Fatalf("the tip in an old terminal: %q", tip)
	}

	driver2, thisRef2, fake2 := start(t)
	driver2.Press("ctrl+f", "down", "alt+enter", "alt+,")
	driver2.Settle()
	if fake2.called("update codemodify.net/commander") || thisRef2.settings != nil {
		t.Fatal("an Alt stand-in in a terminal that sends the page's keys")
	}
	if tip := thisRef2.tips.Tooltip(thisRef2.settingsButton); strings.Contains(tip, "Alt") {
		t.Fatalf("the tip names Alt: %q", tip)
	}
}

// TestFailedJob: a failed job's error in red under its row, with Retry,
// which starts it again.
func TestFailedJob(t *testing.T) {
	driver, thisRef, fake := start(t)
	driver.App.Do(func() {
		thisRef.jobsState(akapi.JobsState{Jobs: []akapi.Job{{ID: "j2", App: "example.com/zeta", Kind: "install", Version: "1.4.0", Phase: akapi.PhaseFailed,
			Error: "every mirror refused"}}})
	})
	driver.Wait(func() bool { return strings.Contains(driver.Screen(), "Install failed: every mirror refused") })
	text, y := line(driver, "Install failed")
	if !strings.Contains(text, "Retry") {
		t.Fatalf("no Retry by the error: %q", text)
	}
	x := strings.Index(text, "Install failed")
	if driver.Cell(x+1, y).Style.Foreground == driver.Cell(0, 0).Style.Foreground {
		t.Error("the error is not in red")
	}
	retry := strings.Index(text, "Retry")
	driver.Click(len([]rune(text[:retry]))+1, y)
	driver.Wait(func() bool { return fake.called("install example.com/zeta 1.4.0") })
	screenshot(t, driver, "tui-failed.txt")
}

// TestPatchedInPlace: a new catalogue revision patches the rows, the
// selection and the focus kept on their app.
func TestPatchedInPlace(t *testing.T) {
	driver, thisRef, fake := start(t)
	driver.Press("ctrl+f", "down", "down") // Hello
	driver.Wait(func() bool { return thisRef.selected == "example.com/hello" })
	hello := thisRef.rowsByID["example.com/hello"]
	fake.setRow("codemodify.net/commander", func(row *akapi.Row) {
		row.Installed, row.Active, row.Update = []string{"2026.11.01", "2026.11.18"}, "2026.11.18", false
	})
	driver.App.Do(func() { thisRef.catalogueState(akapi.CatalogueState{Revision: 2}) })
	driver.Wait(func() bool { return strings.Contains(driver.Screen(), "2026.11.18 -> 2026.11.18") })
	if thisRef.rowsByID["example.com/hello"] != hello || !hello.HasFocus() || thisRef.selected != "example.com/hello" {
		t.Fatal("the selected row was not kept")
	}
	if !thisRef.updateAll.Hidden() {
		t.Fatalf("Update all shows with no update waiting:\n%s", driver.Screen())
	}
}

// TestDetails: Enter opens the details titled "App Katalog - <app> -
// <publisher>" (no head: the tabs under the title), Overview
// (the description, the screenshots as pictures, permissions, data,
// links, the app ID, Copy install command, the key), Right shows Versions
// (newest first, the states in words), Make active asks the daemon,
// Escape closes.
func TestDetails(t *testing.T) {
	driver, thisRef, fake := start(t, uitest.WithGraphics(input.GraphicsKitty, 10, 20), uitest.Size(110, 60))
	driver.Press("ctrl+f", "down", "down", "enter")
	driver.Wait(func() bool {
		return thisRef.details != nil && thisRef.details.loaded && strings.Contains(driver.Screen(), "Says hello") &&
			len(thisRef.details.shots.Children()) == 2
	})
	driver.Wait(func() bool { return driver.Terminal.Images() >= 1 }) // one under the other: the second below the fold
	screen := driver.Screen()
	for _, want := range []string{"Hello", "example.com/hello", "Overview", "Versions", "Asks for: network, your home folder's files",
		"Data: ~/.config/hello (12 MB)", "Licence", "MIT", "App", "Hello (example.com/hello)", "Status", "! proof host unreachable: no such host", "Publisher", "Example example.com",
		"Proof", "https://example.com/.well-known/appkatalog.json  Open", "Also at     github.com/example  Open  does not count: different key", "Vouched by", "Key", "pinned 2026-11-01", "Screen 1", "App Katalog - Hello - Example", "Registry "} {
		if !strings.Contains(screen, want) {
			t.Errorf("%q not in the details:\n%s", want, screen)
		}
	}
	screenshot(t, driver, "tui-details-overview.txt")
	// a description's raw HTML is left out (terminal-ui-widgets' markdown, goframework R321)
	if strings.Contains(screen, "<script>") || strings.Contains(screen, "alert(1)") || strings.Contains(screen, "<b>") || !strings.Contains(screen, "goodbye") {
		t.Errorf("the description's HTML shows:\n%s", screen)
	}

	// no install line in the details (the row has it); a URL's Open opens it in the browser
	if strings.Contains(screen, "appk install example.com/hello   Copy") {
		t.Errorf("an install line in the details:\n%s", screen)
	}
	openX, openY := columnOf(driver, "appkatalog.json  Open")
	driver.Click(openX+len("appkatalog.json  "), openY)
	driver.Wait(func() bool { return fake.called("open https://example.com/.well-known/appkatalog.json") })

	// no head: the tabs' bar is the dialog's first line under its title
	if strings.Contains(screen, "by Example") {
		t.Errorf("the head's \"by\" line in the details:\n%s", screen)
	}
	// a screenshot opens nothing: a click on it leaves the details as they are
	shotX, shotY := columnOf(driver, "Screen 1")
	driver.Click(shotX, shotY+2)
	time.Sleep(200 * time.Millisecond)
	if strings.Contains(driver.Screen(), "Screenshots of") || strings.Contains(driver.Screen(), "(1 of 2)") {
		t.Errorf("a click on a screenshot opened something:\n%s", driver.Screen())
	}

	thisRef.details.tabs.Focus()
	driver.Press("right")
	driver.Wait(func() bool {
		return thisRef.details.tabs.Selected() == 1 && strings.Contains(driver.Screen(), "Make active")
	})
	screen = driver.Screen()
	for _, want := range []string{"Channel", "stable", "Updates from", "Test", "Tell me", "Install automatically", "Hold at 2.0", "2.0 (latest) (active)", "stable", "1.0 (installed)", "Show all channels"} {
		if !strings.Contains(screen, want) {
			t.Errorf("%q not on Versions:\n%s", want, screen)
		}
	}
	if strings.Contains(screen, "3.0-beta") {
		t.Errorf("a beta version shown on stable:\n%s", screen)
	}
	if _, y2 := line(driver, "2.0 (latest)"); y2 < 0 {
		t.Fatal("no 2.0")
	} else if _, y1 := line(driver, "1.0 (installed)"); y1 < y2 {
		t.Error("the versions are not newest first")
	}
	screenshot(t, driver, "tui-details-versions.txt")
	driver.Click(columnOf(driver, "Make active"))
	driver.Wait(func() bool { return fake.called("active example.com/hello 1.0") })
	driver.Wait(func() bool { return strings.Contains(driver.Screen(), "updates are held") })
	// "Hold at <version>" follows the hold in the same group (SetOptions, R320)
	group := thisRef.details.policy
	fake.lock.Lock()
	for i := range fake.rows {
		if fake.rows[i].ID == "example.com/hello" {
			fake.rows[i].Active, fake.rows[i].Hold, fake.rows[i].Policy = "1.0", "1.0", akapi.PolicyHold
		}
	}
	fake.lock.Unlock()
	driver.App.Do(func() { thisRef.details.reload() })
	driver.Wait(func() bool { return strings.Contains(driver.Screen(), "Hold at 1.0") })
	if thisRef.details.policy != group || thisRef.details.policy.Selected() != policyIndex(akapi.PolicyHold) {
		t.Fatalf("the policy group rebuilt or its choice lost: %v", thisRef.details.policy.Selected())
	}
	driver.Press("escape")
	driver.Wait(func() bool { return thisRef.details == nil })
	if !strings.Contains(driver.Screen(), "Update all") {
		t.Fatalf("the list is not back:\n%s", driver.Screen())
	}
}

// columnOf is where text is on the screen, for a click.
func columnOf(driver *uitest.Driver, text string) (int, int) {
	for y, each := range driver.Lines() {
		if at := strings.Index(each, text); at >= 0 {
			return len([]rune(each[:at])) + 1, y
		}
	}
	return -1, -1
}

// TestSettings: the registries with their status, Add registry with no
// key warns first, the updates' and the cache's settings, the trust.
func TestSettings(t *testing.T) {
	driver, thisRef, fake := start(t)
	driver.Press("ctrl+,")
	driver.Wait(func() bool {
		return thisRef.settings != nil && thisRef.settings.loaded && strings.Contains(driver.Screen(), "file:///registry/")
	})
	screen := driver.Screen()
	for _, want := range []string{" UI ", "Language", "Light", "Dark", "Registries", "Updates", "Storage", "Trust", "About", "Test", "root key abc123", "4 apps",
		"refreshed 2026-11-18 10:00, index valid until 2026-11-25 10:00", "[x] On", "Move up", "Move down", "Add registry"} {
		if !strings.Contains(screen, want) {
			t.Errorf("%q not in Settings:\n%s", want, screen)
		}
	}
	screenshot(t, driver, "tui-settings.txt")
	settings := thisRef.settings
	driver.App.Do(func() {
		settings.addURL.SetText("file:///second/")
		settings.addRegistry()
	})
	driver.Wait(func() bool { return strings.Contains(driver.Screen(), "trust on first use") })
	driver.Press("enter") // Add anyway, the first button
	driver.Wait(func() bool { return fake.called("add file:///second/ key=") })
	driver.Wait(func() bool { return len(thisRef.registryIDs) == 3 })
	driver.App.Do(func() {
		settings.check.SetText("12")
		settings.check.Focus()
	})
	driver.Settle()
	driver.Press("enter")
	driver.Wait(func() bool { return fake.called("settings check=12 cache=2048 policy=notify") })

	// a registry's Remove asks first, Cancel the default: Enter removes
	// nothing (goframework R211)
	driver.App.Do(func() { settings.regRows["test.example"].remove.Press() })
	driver.Wait(func() bool { return strings.Contains(driver.Screen(), "The apps installed from it stay") })
	driver.Press("enter")
	driver.Wait(func() bool { return !strings.Contains(driver.Screen(), "The apps installed from it stay") })
	driver.Settle()
	if fake.called("remove registry test.example") {
		t.Fatal("Enter on Remove registry removed it")
	}
	// Remove itself, before Cancel, still removes (drawn as the action, R363)
	driver.App.Do(func() { settings.regRows["test.example"].remove.Press() })
	driver.Wait(func() bool { return strings.Contains(driver.Screen(), "The apps installed from it stay") })
	driver.Press("shift+tab", "enter")
	driver.Wait(func() bool { return fake.called("remove registry test.example") })
	driver.Press("escape")
	driver.Wait(func() bool { return thisRef.settings == nil })
}

func TestWords(t *testing.T) {
	for _, each := range []struct {
		bytes int64
		want  string
	}{{3_100_000, "3.1 MB"}, {24_000_000, "24 MB"}, {1_400_000_000, "1.4 GB"}, {310_000_000, "310 MB"}, {512, "512 bytes"}, {3_000_000, "3 MB"}} {
		if got := sizeText(each.bytes); got != each.want {
			t.Errorf("sizeText(%d) = %q, want %q", each.bytes, got, each.want)
		}
	}
	if got := phaseText(akapi.Job{Phase: akapi.PhaseDownload, Done: 8_100_000, Total: 24_000_000}); got != "Downloading 8.1 of 24 MB" {
		t.Errorf("phase: %q", got)
	}
	for key, want := range map[string]string{"ctrl+enter": "alt+enter", "ctrl+,": "alt+,", "ctrl+.": "alt+.", "ctrl+i": "alt+i", "ctrl+shift+u": "alt+shift+u", "ctrl+f": "", "f5": "", "delete": ""} {
		if got := legacyKey(key); got != want {
			t.Errorf("legacyKey(%q) = %q, want %q", key, got, want)
		}
	}
}

// TestRemoveProblemsAndFilters: Remove... removes the whole app when
// every version is checked, its data only when asked; the daemon's
// problems show in the strip while they last; the Registries filter asks
// the daemon for one registry's apps.
func TestRemoveProblemsAndFilters(t *testing.T) {
	driver, thisRef, fake := start(t)
	driver.Press("ctrl+f", "down", "down", "delete")
	driver.Wait(func() bool { return strings.Contains(driver.Screen(), "Which versions of Hello to remove") })
	driver.Press("enter") // Cancel, the default (goframework R211): nothing removed
	driver.Wait(func() bool { return !strings.Contains(driver.Screen(), "Which versions of Hello to remove") })
	driver.Settle()
	if fake.called("remove example.com/hello  data=false") || fake.called("remove example.com/hello 1.0 data=false") {
		t.Fatal("Enter in Remove... removed")
	}
	driver.Press("delete")
	driver.Wait(func() bool { return strings.Contains(driver.Screen(), "Which versions of Hello to remove") })
	driver.Press("tab", "tab", "space") // the data box, after the two versions
	driver.Press("tab", "enter")        // Remove itself
	driver.Wait(func() bool { return fake.called("remove example.com/hello  data=true") })

	driver.App.Do(func() {
		thisRef.catalogueState(akapi.CatalogueState{Revision: 1, Updates: 1, Problems: []akapi.Problem{{Kind: "registry", Subject: "test.example",
			Text: "Test could not be refreshed: offline; showing the last good copy."}}})
	})
	driver.Wait(func() bool { return strings.Contains(driver.Screen(), "Test could not be refreshed: offline") })
	driver.App.Do(func() {
		thisRef.catalogueState(akapi.CatalogueState{Revision: 1, Updates: 1, Problems: []akapi.Problem{}})
	})
	driver.Wait(func() bool { return !strings.Contains(driver.Screen(), "could not be refreshed") })

	driver.App.Do(func() {
		thisRef.registry.SetValue(1)
		thisRef.fetch()
	})
	driver.Wait(func() bool {
		fake.lock.Lock()
		defer fake.lock.Unlock()
		return len(fake.filters) > 0 && fake.filters[len(fake.filters)-1].Registry == "test.example"
	})
	driver.Wait(func() bool { return len(thisRef.rows) == 3 }) // Old Tool is listed by none
}

// TestDark: Settings' Dark applies at once and is kept in the TUI's own
// file.
func TestDark(t *testing.T) {
	driver, thisRef, _ := start(t)
	thisRef.themePath = filepath.Join(t.TempDir(), "appkatalog", themeFileName)
	light := driver.Cell(0, 0).Style.Background
	driver.Press("ctrl+,")
	driver.Wait(func() bool { return thisRef.settings != nil && strings.Contains(driver.Screen(), "( ) Dark") })
	driver.App.Do(func() { thisRef.settings.themes.Use(owntheme.Dark) })
	driver.Wait(func() bool { return owntheme.Read(thisRef.themePath) == owntheme.Dark })
	driver.Press("escape")
	driver.Wait(func() bool { return thisRef.settings == nil && driver.Cell(0, 0).Style.Background != light })
}

// TestNarrow: at 80 by 24 every row keeps its full ID and its action, the
// title bar and the filters their controls.
func TestNarrow(t *testing.T) {
	driver, thisRef, _ := start(t, uitest.Size(80, 24))
	screen := driver.Screen()
	for _, want := range []string{"Update all (1)", "Refresh", "Settings", "[ ] installed", "All registries",
		"appk install codemodify.net", "example.com/hello", "example.com/zeta", "Install 3.1 MB", "Update", "Run", "Clear cache"} {
		if !strings.Contains(screen, want) {
			t.Errorf("%q not shown at 80 columns:\n%s", want, screen)
		}
	}
	screenshot(t, driver, "tui-narrow.txt")
	driver.Press("ctrl+f", "down", "down", "enter")
	driver.Wait(func() bool {
		return thisRef.details != nil && thisRef.details.loaded && strings.Contains(driver.Screen(), "Says hello")
	})
	screenshot(t, driver, "tui-narrow-details.txt")
}

// TestFirstInstallAsks: a first install of an app that asks something
// asks it first, the page's words, nothing ticked, Install focused;
// Cancel and Escape install nothing; Install sends what was ticked; every
// install path asks (Ctrl+Enter, the details' Install).
func TestFirstInstallAsks(t *testing.T) {
	driver, thisRef, fake := start(t)
	fake.setRow("example.com/zeta", func(row *akapi.Row) {
		row.Asks = &akapi.Asks{FileTypes: []string{"Zeta files (.zeta)"}, Schemes: []string{"zeta"}, Autostart: true}
	})
	driver.App.Do(func() { thisRef.catalogueState(akapi.CatalogueState{Revision: 2, Updates: 1}) })
	driver.Wait(func() bool { row, _ := thisRef.rowOf("example.com/zeta"); return row.Asks != nil })
	installs := func() int {
		fake.lock.Lock()
		defer fake.lock.Unlock()
		count := 0
		for _, call := range fake.calls {
			if strings.HasPrefix(call, "install ") {
				count++
			}
		}
		return count
	}

	driver.Press("ctrl+f", "down", "end", "ctrl+enter")
	driver.Wait(func() bool { return strings.Contains(driver.Screen(), "Zeta asks:") })
	screen := driver.Screen()
	for _, want := range []string{"Install Zeta", "[ ] Open Zeta files (.zeta) with Zeta by default", "[ ] Handle zeta: links with Zeta",
		"[ ] Start Zeta at login", "Cancel", "Install"} {
		if !strings.Contains(screen, want) {
			t.Errorf("%q not in the first install's dialog:\n%s", want, screen)
		}
	}
	screenshot(t, driver, "tui-first-install.txt")
	driver.Press("escape")
	driver.Wait(func() bool { return !strings.Contains(driver.Screen(), "Zeta asks:") })
	driver.Press("ctrl+enter")
	driver.Wait(func() bool { return strings.Contains(driver.Screen(), "Zeta asks:") })
	driver.Click(columnOf(driver, "Cancel"))
	driver.Wait(func() bool { return !strings.Contains(driver.Screen(), "Zeta asks:") })
	if installs() != 0 {
		t.Fatal("Escape or Cancel installed")
	}

	// the details' Install: tick the file types and the login, Install
	driver.Press("enter")
	driver.Wait(func() bool { return thisRef.details != nil && thisRef.details.loaded })
	driver.Press("ctrl+enter") // no Install in the details' head (the owner, 2026-11-23): the key installs
	driver.Wait(func() bool { return strings.Contains(driver.Screen(), "Zeta asks:") })
	// from Install (focused): Open… ticked, Handle… not, Start… ticked, Cancel, Install
	driver.Press("tab", "space", "tab", "tab", "space", "tab", "tab", "enter")
	driver.Wait(func() bool { return fake.called("install example.com/zeta ") })
	if !fake.called("answers defaults=true handlers=false autostart=true") {
		fake.lock.Lock()
		defer fake.lock.Unlock()
		t.Fatalf("the answers sent: %v", fake.calls)
	}
}

// TestOrganisation: an app the fleet's policy requires says so and offers
// no Remove…, nor Delete; one it pins says where; Settings shows the
// Organisation part only while a fleet's rules apply.
func TestOrganisation(t *testing.T) {
	driver, thisRef, fake := start(t)
	driver.Press("ctrl+,")
	driver.Wait(func() bool { return thisRef.settings != nil && thisRef.settings.loaded })
	if !thisRef.settings.orgGroup.Hidden() {
		t.Fatal("Organisation shown with no fleet")
	}
	driver.Press("escape")
	driver.Wait(func() bool { return thisRef.settings == nil })

	fake.setRow("example.com/hello", func(row *akapi.Row) { row.Marks = []string{"required"} })
	fake.setRow("codemodify.net/commander", func(row *akapi.Row) {
		row.Marks, row.Policy, row.Hold = []string{"org-pinned"}, akapi.PolicyHold, "2026.11.01"
	})
	fake.lock.Lock()
	fake.fleet = akapi.FleetStatus{Enrolled: true, Managed: true, Fleet: "ACME", URL: "https://fleet.acme.example", Machine: "desk-7",
		Groups: []string{"design", "office"}, Serial: 12, Expired: true, Contact: "2026-11-18 10:00", Problem: "the fleet does not answer"}
	fake.lock.Unlock()
	driver.App.Do(func() { thisRef.catalogueState(akapi.CatalogueState{Revision: 2, Updates: 1}) })
	driver.Wait(func() bool { return strings.Contains(driver.Screen(), "Required by your organisation") })
	row, _ := thisRef.rowOf("codemodify.net/commander")
	var words []string
	for _, each := range badges(row) {
		words = append(words, each.text)
	}
	if !slices.Contains(words, "Pinned by your organisation at 2026.11.01") || slices.Contains(words, "Held at 2026.11.01") {
		t.Fatalf("the pinned row's badges: %v", words)
	}
	if _, _, versions, _ := rowOf(driver, "codemodify.net/commander"); !strings.Contains(versions, "Pinned by your organ") {
		t.Fatalf("the pinned row's versions line: %q", versions)
	}

	// Delete asks nothing for the required app, and its details offer no Remove…
	driver.Press("ctrl+f", "down", "down")
	driver.Wait(func() bool { return thisRef.selected == "example.com/hello" })
	driver.Press("delete")
	driver.Settle()
	if strings.Contains(driver.Screen(), "Which versions") {
		t.Fatal("Delete offered to remove a required app")
	}
	driver.Press("enter")
	driver.Wait(func() bool { return thisRef.details != nil && thisRef.details.loaded })
	if strings.Contains(driver.Screen(), "Remove…") {
		t.Fatal("Remove… offered for a required app")
	}
	driver.Press("delete")
	driver.Settle()
	if strings.Contains(driver.Screen(), "Which versions") {
		t.Fatal("Delete in the details offered to remove a required app")
	}
	driver.Press("escape")
	driver.Wait(func() bool { return thisRef.details == nil })

	driver.Press("ctrl+,")
	// the part is at the scroll's end: read its lines
	shown := func() string {
		if thisRef.settings == nil || thisRef.settings.org.Hidden() {
			return ""
		}
		var texts []string
		for _, child := range thisRef.settings.org.Children() {
			texts = append(texts, child.(*widgets.Label).Text())
		}
		return strings.Join(texts, "\n")
	}
	driver.Wait(func() bool { return strings.Contains(shown(), "Managed by ACME (policy 12)") })
	for _, want := range []string{"Enrolled as desk-7 in design, office at https://fleet.acme.example, last contact 2026-11-18 10:00",
		"The policy has expired: its rules stay, required installs wait for a new one.", "the fleet does not answer"} {
		if !strings.Contains(shown(), want) {
			t.Errorf("%q not in Organisation:\n%s", want, shown())
		}
	}
	if thisRef.settings.orgGroup.Hidden() {
		t.Error("the Organisation heading is hidden")
	}
}

// TestBrand: a brand's edition (spec 8.5): its name in the title bar in its
// accent, its About in Settings and no credit where it removed it, Locked
// in Remove's place for its own registry, no Add registry where users add
// none; appkatalog's own edition as ever.
func TestBrand(t *testing.T) {
	driver, thisRef, _ := start(t)
	if top := driver.Lines()[0]; !strings.HasPrefix(strings.TrimSpace(top), "App Katalog") {
		t.Fatalf("appkatalog's edition's title bar: %q", top)
	}
	driver.Press("ctrl+,")
	driver.Wait(func() bool { return thisRef.settings != nil && thisRef.settings.loaded })
	settings := thisRef.settings
	if settings.about.Text() != "App Katalog: apps from signed registries." || settings.credit.Hidden() || !settings.ownOnly.Hidden() ||
		settings.regRows["test.example"].remove.Hidden() {
		t.Fatalf("appkatalog's own edition's Settings: %q, credit hidden %v", settings.about.Text(), settings.credit.Hidden())
	}
	driver.Press("escape")

	fake := newFake()
	fake.brand = akapi.BrandInfo{ID: "acme", Name: "ACME Apps", About: "ACME's apps, checked by ACME IT.", PoweredBy: false,
		Accent: "#c03030", AccentDark: "#ff8080", Locked: []string{"test.example"}, UserRegistries: false}
	driver, thisRef, _ = startWith(t, fake)
	driver.Wait(func() bool { return strings.Contains(driver.Lines()[0], "ACME Apps") })
	x := strings.Index(driver.Lines()[0], "ACME")
	if cell := driver.Cell(x, 0); cell.Style.Foreground != "#c03030" {
		t.Errorf("the brand's name not in its accent: %+v", cell.Style)
	}
	driver.Press("ctrl+,")
	driver.Wait(func() bool {
		return thisRef.settings != nil && thisRef.settings.loaded && thisRef.settings.regRows["test.example"] != nil
	})
	settings = thisRef.settings
	row := settings.regRows["test.example"]
	if settings.about.Text() != "ACME's apps, checked by ACME IT." || !settings.credit.Hidden() || settings.ownOnly.Hidden() ||
		!row.remove.Hidden() || row.locked.Hidden() || !ui.NodeOf(settings.addRows[0]).Hidden() {
		t.Fatalf("the brand's Settings: about %q, credit hidden %v, own only hidden %v, Remove hidden %v, Locked hidden %v",
			settings.about.Text(), settings.credit.Hidden(), settings.ownOnly.Hidden(), row.remove.Hidden(), row.locked.Hidden())
	}
	if screen := driver.Screen(); !strings.Contains(screen, "Locked") || !strings.Contains(screen, "This edition adds only its own registries.") || strings.Contains(screen, "Add registry") {
		t.Fatalf("the brand's Settings:\n%s", screen)
	}
	screenshot(t, driver, "tui-brand-settings.txt")
}

// TestLicenceAndProof: the licence's readable name, the key's short ID,
// the publisher proven or not (as the page's words.test.ts).
func TestLicenceAndProof(t *testing.T) {
	for spdx, want := range map[string]string{"LicenseRef-The-Free-License": "The Free License", "MIT": "MIT", "Apache-2.0": "Apache-2.0", "MIT OR LicenseRef-Own-Terms": "MIT OR Own Terms"} {
		if got := licenceName(spdx); got != want {
			t.Errorf("licenceName(%q) = %q, want %q", spdx, got, want)
		}
	}
	if got := keyShort("abcdef0123456789"); got != "abcdef01…" {
		t.Errorf("keyShort: %q", got)
	}
	details := func(trust akapi.Publisher, key string) akapi.Details {
		trust.ID = "example.com"
		trust.Keys = append(trust.Keys, akapi.Key{ID: "k1"})
		return akapi.Details{Key: key, Trust: trust}
	}
	if !proven(details(akapi.Publisher{Checked: "2026-11-22T10:00:00Z"}, "pinned")) ||
		proven(details(akapi.Publisher{Vouched: "test.example"}, "pinned")) ||
		proven(details(akapi.Publisher{Checked: "2026-11-22T10:00:00Z", KeyMissing: true}, "pinned")) ||
		proven(details(akapi.Publisher{Checked: "2026-11-22T10:00:00Z"}, "changed")) ||
		proven(details(akapi.Publisher{Checked: "2026-11-22T10:00:00Z", Keys: []akapi.Key{{ID: "k0", Revoked: "2026-11-01"}}}, "pinned")) {
		t.Error("proven: a check only for keys proven by the proof location")
	}
	if got := proofResult(details(akapi.Publisher{ProofError: "proof file missing (HTTP 404)"}, "pinned")); got != "proof file missing (HTTP 404)" {
		t.Errorf("proofResult: %q", got)
	}
	for _, each := range []struct {
		trust akapi.Publisher
		key   string
		want  string
	}{
		{akapi.Publisher{Vouched: "suite.local"}, "pinned", "proof not checked yet"},
		{akapi.Publisher{Vouched: "suite.local", ProofError: "proof file missing (HTTP 404)"}, "pinned", "proof file missing (HTTP 404)"},
		{akapi.Publisher{Checked: "2026-11-22T10:00:00Z", KeyMissing: true}, "pinned", "key not in proof"},
		{akapi.Publisher{Checked: "2026-11-22T10:00:00Z"}, "changed", "key changed, no signed rotation"},
		{akapi.Publisher{Checked: "2026-11-22T10:00:00Z", Keys: []akapi.Key{{ID: "k0", Revoked: "2026-11-01"}}}, "pinned", "key revoked"},
		{akapi.Publisher{Checked: "2026-11-22T10:00:00Z"}, "pinned", "proven"},
	} {
		if got := trustReason(details(each.trust, each.key)); got != each.want {
			t.Errorf("trustReason(%+v, %s) = %q, want %q", each.trust, each.key, got, each.want)
		}
	}
	for spdx, want := range map[[2]string]string{{"MIT", ""}: "https://spdx.org/licenses/MIT.html", {"Apache-2.0", "https://example.com/l"}: "https://example.com/l",
		{"LicenseRef-The-Free-License", ""}: "", {"MIT OR Apache-2.0", ""}: ""} {
		if got := licenceURL(spdx[0], spdx[1]); got != want {
			t.Errorf("licenceURL(%q, %q) = %q, want %q", spdx[0], spdx[1], got, want)
		}
	}
	if got := proofResult(details(akapi.Publisher{Checked: "2026-11-22T10:00:00Z"}, "pinned")); got != "read 2026-11-22" {
		t.Errorf("proofResult: %q", got)
	}
}

// TestLevelWords: the level's badge and each further place in plain words
// (spec 3.2a), as the page's.
func TestLevelWords(t *testing.T) {
	if levelName("platinum") != "Platinum" || levelName("") != "" || levelTip(1) != "Proven in 1 place" || levelTip(2) != "Proven in 2 places" {
		t.Error("the level's words")
	}
	for place, want := range map[akapi.Place]string{
		{State: "proven", Checked: "2026-11-29T10:00:00Z"}: "proven, read 2026-11-29",
		{State: "same owner", SameAs: "example.com"}:       "proven, the same owner as example.com: counted once",
		{State: "failed", Problem: "different key"}:        "does not count: different key",
		{State: "not checked"}:                             "not checked yet",
	} {
		if got := placeResult(place); got != want {
			t.Errorf("%+v: %q", place, got)
		}
	}
}

// TestSixtyColumns: at 60 columns the title line holds the installed
// toggle after Refresh, the toolbar its one line (the registries, the
// search) and the rows their two lines (the
// owner, 2026-11-23).
func TestSixtyColumns(t *testing.T) {
	fake := newFake()
	driver := uitest.NewDriver(t, uitest.Size(60, 20), uitest.WithOptions(ui.Options{Mouse: ui.MouseAll}))
	thisRef := newView(driver.App, "")
	owntheme.Apply(driver.App, "")
	driver.Start(thisRef.build())
	driver.App.Do(func() {
		thisRef.connected(fake)
		thisRef.catalogueState(akapi.CatalogueState{Revision: 1, Updates: 1})
	})
	driver.Wait(func() bool { return strings.Contains(driver.Screen(), "Zeta") })
	lines := driver.Lines()
	if !inOrder(lines[0], "Refresh", "[ ] installed", "Settings") || !inOrder(lines[1], "All registries", "Search apps") {
		t.Fatalf("the toolbar at 60 columns:\n%s", driver.Screen())
	}
	if _, command, versions, _ := rowOf(driver, "example.com/zeta"); !inOrder(command, "appk install", "1.4.0 -> ×·×·×", "Copy") || !strings.Contains(versions, "1.4.0 -> ×·×·×") {
		t.Fatalf("a row at 60 columns:\n%s", driver.Screen())
	}
}

// TestRunMenu: Run on an app with several UIs offers them in a menu,
// Window, Terminal, Browser; the letter picks one; an app with one UI
// runs it directly (spec 6.2).
func TestRunMenu(t *testing.T) {
	fake := newFake()
	fake.setRow("example.com/hello", func(row *akapi.Row) {
		row.UIs = []akapi.UI{{Kind: "gui", Command: "hello"}, {Kind: "tui", Command: "hello-tui"}, {Kind: "wui", Command: "hello-wui"}}
	})
	driver, thisRef, _ := startWith(t, fake)
	driver.Press("ctrl+f", "down", "down")
	driver.Wait(func() bool { return thisRef.selected == "example.com/hello" })
	driver.Press("ctrl+enter")
	driver.Wait(func() bool {
		screen := driver.Screen()
		return strings.Contains(screen, "Window") && strings.Contains(screen, "Terminal") && strings.Contains(screen, "Browser")
	})
	driver.Press("t")
	driver.Wait(func() bool { return fake.called("open tui hello-tui") })
	fake.setRow("example.com/hello", func(row *akapi.Row) { row.UIs = []akapi.UI{{Kind: "wui", Command: "hello-wui"}} })
	driver.App.Do(func() {
		thisRef.catalogueState(akapi.CatalogueState{Revision: 2, Updates: 1, Problems: []akapi.Problem{}})
	})
	driver.Wait(func() bool {
		for _, row := range thisRef.rows {
			if row.ID == "example.com/hello" {
				return len(row.UIs) == 1
			}
		}
		return false
	})
	driver.Press("ctrl+enter")
	driver.Wait(func() bool { return fake.called("open wui hello-wui") })
}
