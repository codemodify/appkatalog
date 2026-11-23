package e2e

// appkatalog-tui driven as a person drives it (the smoke's host part for
// the terminal UI): the built program in a pseudo-terminal (goframework's
// terminal-pty), what it draws read by a terminal in memory
// (terminal/terminaltest), keys and clicks written back as a terminal
// that speaks the kitty keyboard protocol sends them; a real appkatalogd
// in a temp home, the fixture registry on disk (file://), nothing on the
// network. The screens go into $SMOKE_OUT as terminal pictures (HTML) and
// text. The pseudo-terminal helper is the suite's (office-calculator's
// e2e), here under names of its own (goframework R236 asks apptest for
// it).

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	pty "goframework.io/terminal-pty"
	"goframework.io/terminal/terminaltest"
)

// tuiProgram builds appkatalog-tui beside the other programs, once.
var (
	tuiOnce sync.Once
	tuiErr  error
)

func tuiProgram(t testing.TB) string {
	t.Helper()
	bins := programs(t)
	path := filepath.Join(bins, "appkatalog-tui")
	tuiOnce.Do(func() {
		command := exec.Command("go", "build", "-o", path, "./tui")
		command.Dir = ".."
		if output, err := command.CombinedOutput(); err != nil {
			tuiErr = fmt.Errorf("go build ./tui: %v\n%s", err, output)
		}
	})
	if tuiErr != nil {
		t.Fatal(tuiErr)
	}
	return path
}

// tuiScreen is a terminal UI in a pseudo-terminal.
type tuiScreen struct {
	name     string
	terminal *pty.PTY
	screen   *terminaltest.Terminal
	ended    chan struct{}
	lock     sync.Mutex
	written  strings.Builder // everything the program wrote, for words shown only a moment
}

const tuiColumns, tuiRows = 110, 50

// startTUI runs program in a terminal of tuiColumns by tuiRows, with env,
// and stops it at the test's end.
func startTUI(t testing.TB, name, program string, env []string, args ...string) *tuiScreen {
	t.Helper()
	command := exec.Command(program, args...)
	command.Env = append(env, "TERM=xterm-256color", "COLORTERM=truecolor")
	terminal, err := pty.Start(command, pty.Size{Columns: tuiColumns, Rows: tuiRows})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	made := &tuiScreen{name: name, terminal: terminal, screen: terminaltest.New(tuiColumns, tuiRows), ended: make(chan struct{})}
	made.screen.RawOutput(true) // the program is in raw mode: it writes CR LF itself
	go made.read()
	t.Cleanup(made.stop)
	return made
}

func (thisRef *tuiScreen) read() {
	defer close(thisRef.ended)
	buffer := make([]byte, 64<<10)
	for {
		read, err := thisRef.terminal.Read(buffer)
		if read > 0 {
			thisRef.lock.Lock()
			thisRef.screen.Write(buffer[:read])
			thisRef.written.Write(buffer[:read])
			answers := thisRef.screen.Answers()
			thisRef.lock.Unlock()
			if answers != "" {
				thisRef.terminal.Write([]byte(answers)) // what a terminal answers: the cursor's place, the colours, the protocols
			}
		}
		if err != nil {
			return
		}
	}
}

func (thisRef *tuiScreen) stop() {
	select {
	case <-thisRef.ended:
	default:
		thisRef.terminal.Kill()
	}
	thisRef.terminal.Close()
	select {
	case <-thisRef.ended:
	case <-time.After(5 * time.Second):
	}
}

// lines are the screen's rows.
func (thisRef *tuiScreen) lines() []string {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	return thisRef.screen.Screen()
}

// text is the screen, a line a row.
func (thisRef *tuiScreen) text() string { return strings.Join(thisRef.lines(), "\n") }

// cell is the screen's cell at column, row.
func (thisRef *tuiScreen) cell(column, row int) terminaltest.Cell {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	return thisRef.screen.Cell(column, row)
}

// output is everything the program wrote so far.
func (thisRef *tuiScreen) output() string {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	return thisRef.written.String()
}

// The keys as a terminal speaking the kitty keyboard protocol sends them.
const (
	tuiEnter     = "\r"
	tuiEscape    = "\x1b[27u"
	tuiCtrlEnter = "\x1b[13;5u"
	tuiCtrlComma = "\x1b[44;5u"
	tuiCtrlF     = "\x1b[102;5u"
	tuiF5        = "\x1b[15~"
	tuiRight     = "\x1b[C"
	tuiAltX      = "\x1bx"
)

// send writes what a key or keys send.
func (thisRef *tuiScreen) send(t testing.TB, what string) {
	t.Helper()
	if _, err := thisRef.terminal.Write([]byte(what)); err != nil {
		t.Fatalf("%s: typing: %v", thisRef.name, err)
	}
	time.Sleep(60 * time.Millisecond)
}

// waitFor waits until the screen holds every one of want.
func (thisRef *tuiScreen) waitFor(t testing.TB, step string, want ...string) {
	t.Helper()
	thisRef.waitUntil(t, step, func(screen string) bool {
		for _, each := range want {
			if !strings.Contains(screen, each) {
				return false
			}
		}
		return true
	})
}

// waitUntil waits until holds says yes of the screen, or fails the test
// after 20 seconds with the screen as it is.
func (thisRef *tuiScreen) waitUntil(t testing.TB, step string, holds func(screen string) bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		screen := thisRef.text()
		if holds(screen) {
			return
		}
		select {
		case <-thisRef.ended:
			thisRef.save("failed-" + step)
			t.Fatalf("%s: %s: the program ended; the screen:\n%s", thisRef.name, step, screen)
		default:
		}
		if time.Now().After(deadline) {
			thisRef.save("failed-" + step)
			t.Fatalf("%s: %s: not within 20 s; the screen:\n%s", thisRef.name, step, screen)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

// where finds text on the screen: its first cell's column and row.
func (thisRef *tuiScreen) where(text string) (column, row int, found bool) {
	for y, line := range thisRef.lines() {
		if at := strings.Index(line, text); at >= 0 {
			return len([]rune(line[:at])), y, true
		}
	}
	return 0, 0, false
}

// click clicks the middle of text where the screen shows it (SGR mouse).
func (thisRef *tuiScreen) click(t testing.TB, text string) {
	t.Helper()
	column, row, found := thisRef.where(text)
	if !found {
		t.Fatalf("%s: no %q on the screen:\n%s", thisRef.name, text, thisRef.text())
	}
	x, y := column+len([]rune(text))/2+1, row+1
	thisRef.send(t, fmt.Sprintf("\x1b[<0;%d;%dM", x, y))
	thisRef.send(t, fmt.Sprintf("\x1b[<0;%d;%dm", x, y))
}

// save writes the screen as a terminal picture (HTML) and as text into
// SMOKE_OUT, when it is set (goframework's tools/pretry.py sets it).
func (thisRef *tuiScreen) save(step string) {
	folder := os.Getenv("SMOKE_OUT")
	if folder == "" {
		return
	}
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return
	}
	thisRef.lock.Lock()
	html := thisRef.screen.HTML()
	thisRef.lock.Unlock()
	base := filepath.Join(folder, thisRef.name+"-"+step)
	os.WriteFile(base+".html", []byte(html), 0o644)
	os.WriteFile(base+".txt", []byte(thisRef.text()+"\n"), 0o644)
}

// quit ends the program with keys, and fails when it does not end.
func (thisRef *tuiScreen) quit(t testing.TB, keys string) {
	t.Helper()
	thisRef.send(t, keys)
	select {
	case <-thisRef.ended:
	case <-time.After(10 * time.Second):
		t.Fatalf("%s: did not end after %q; the screen:\n%s", thisRef.name, keys, thisRef.text())
	}
	if code, err := thisRef.terminal.Wait(); err != nil && !errors.Is(err, io.EOF) || code != 0 {
		t.Errorf("%s: ended with %d (%v)", thisRef.name, code, err)
	}
}

// waitForShim waits until the app's shim prints want: the active version.
func (thisRef *tuiScreen) waitForShim(t testing.TB, u *user, want string) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		output, _ := u.run("", "hello")
		if strings.TrimSpace(output) == want {
			return
		}
		if time.Now().After(deadline) {
			thisRef.save("failed-shim")
			t.Fatalf("the shim runs %q, not %q; the screen:\n%s", strings.TrimSpace(output), want, thisRef.text())
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// TestTUI: the terminal UI against a real daemon: the list, an install
// with live progress, an update shown red with the word Update and done
// with Ctrl+Enter, the details (Overview with the screenshots, Versions
// by Right), an older version made active and the shim running it,
// Settings showing the registry, Alt+X quitting.
func TestTUI(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the terminal UI's smoke runs on POSIX hosts")
	}
	u := newUser(t)
	w := newWorld(t)
	w.publish(w.release(app{name: "hello", version: "1.0", seq: 1, menu: true, shots: true}))
	u.start()
	id := "example.com/hello"
	u.ok(0, "", "appkatalog", "registry", "add", w.url, "--key", w.rootKey())
	tui := startTUI(t, "tui", tuiProgram(t), u.env())

	// the list: the app not installed, Install with its size
	tui.waitFor(t, "list", "App Katalog", "Refresh", "Settings", "Installed only (0)", "App hello", id, "$ appk install "+id, "Copy", "1.0 -> ×·×·×", "Install ", "Apps ", "Clear cache")
	if strings.Contains(tui.text(), "Update all") {
		t.Fatalf("Update all with no update waiting:\n%s", tui.text())
	}
	tui.save("list")

	// install with Ctrl+Enter: the phases in words in the row, then the
	// version pair and Open
	tui.send(t, tuiCtrlEnter)
	tui.waitFor(t, "installed", "1.0 -> 1.0", "Open")
	if phases := regexp.MustCompile(`Waiting|Resolving|Downloading|Checking|Unpacking|Linking`).FindAllString(tui.output(), -1); len(phases) == 0 {
		t.Errorf("no phase was shown while it installed")
	} else {
		t.Logf("phases shown: %v", phases)
	}
	tui.save("installed")
	if output := u.ok(0, "", "hello"); strings.TrimSpace(output) != "hello 1.0" {
		t.Fatalf("the shim runs %q", output)
	}

	// an update: F5 reads the registry again; the installed version red,
	// with Update, and Update all (1) in the title bar
	w.now = w.now.Add(time.Minute)
	w.publish(w.release(app{name: "hello", version: "2.0", seq: 2, menu: true, shots: true}))
	tui.send(t, tuiF5)
	tui.waitFor(t, "update waits", "2.0 -> 1.0", "Update", "Update all (1)", "Installed only (1)")
	column, row, _ := tui.where("2.0 -> 1.0")
	if installed, latest := tui.cell(column+7, row), tui.cell(column, row); installed.Style.Foreground == latest.Style.Foreground {
		t.Errorf("the installed version is not in its own colour (red): %+v", installed.Style)
	}
	tui.save("update")
	tui.send(t, tuiCtrlEnter)
	tui.waitFor(t, "updated", "2.0 -> 2.0", "Open")
	tui.waitUntil(t, "Update all gone", func(screen string) bool { return !strings.Contains(screen, "Update all") })
	if output := u.ok(0, "", "hello"); strings.TrimSpace(output) != "hello 2.0" {
		t.Fatalf("after the update the shim runs %q", output)
	}

	// the details: Overview with the screenshots, Versions with Right
	tui.send(t, tuiEnter)
	tui.waitFor(t, "details", "Overview", "Versions", "Screen 1", "Screen 2", "("+id+")", "Publisher", "Proof", "Key", "Asks for: network")
	tui.save("details-overview")
	tui.send(t, tuiRight)
	tui.waitFor(t, "versions", "Channel", "Tell me", "2.0 (latest) (active)", "1.0 (installed)", "released: ", "Make active")
	tui.save("details-versions")

	// Make active 1.0 by keys, as the VM's smoke does: from the tab strip,
	// Tab past the channel, the source, the policy and Show all channels
	// and 2.0's Remove to 1.0's Make active; the shim runs 1.0, updates
	// held at it
	tui.send(t, strings.Repeat("\t", 6))
	tui.send(t, tuiEnter)
	tui.waitForShim(t, u, "hello 1.0")
	tui.waitFor(t, "1.0 active", "1.0 (active)", "Hold at 1.0")
	tui.save("made-active")
	tui.send(t, tuiEscape)
	tui.waitUntil(t, "details closed", func(screen string) bool { return !strings.Contains(screen, "Overview") })

	// and 2.0 again: Enter, Right, five Tabs to 2.0's Make active
	tui.send(t, tuiEnter)
	tui.waitFor(t, "details again", "Overview", "Versions")
	tui.send(t, tuiRight)
	tui.waitFor(t, "versions again", "Make active")
	tui.send(t, strings.Repeat("\t", 5))
	tui.send(t, tuiEnter)
	tui.waitForShim(t, u, "hello 2.0")
	tui.send(t, tuiEscape)
	tui.waitUntil(t, "details closed again", func(screen string) bool { return !strings.Contains(screen, "Overview") })

	// Settings: the registry with its status
	tui.send(t, tuiCtrlComma)
	tui.waitFor(t, "settings", "Language", "Light", "Dark", "Registries", "Test", w.url, "refreshed", "Add registry")
	tui.save("settings")
	tui.send(t, tuiEscape)
	tui.waitUntil(t, "settings closed", func(screen string) bool { return !strings.Contains(screen, "Add registry") })

	// Alt+X quits; the daemon goes on
	tui.quit(t, tuiAltX)
	if list := u.ok(0, "", "appkatalog", "list"); !strings.Contains(list, id) {
		t.Fatalf("the daemon after the TUI quit:\n%s", list)
	}
}
