package open

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/codemodify/appkatalog/akapi"
	"github.com/codemodify/appkatalog/internal/launch"
	spec "goframework.io/system-process-spec"
)

// TestChoose: Run's choice (spec 6.2): the UI asked for, else the first
// (an app with one UI runs it directly), else the main command as a GUI.
func TestChoose(t *testing.T) {
	uis := []akapi.UI{{Kind: "gui", Command: "x"}, {Kind: "tui", Command: "x-tui"}, {Kind: "wui", Command: "x-wui"}}
	installed := akapi.Row{ID: "example.com/x", Active: "1.0", Command: "x", UIs: uis}
	for _, each := range []struct {
		row                   akapi.Row
		kind, wantKind, wantC string
		fails                 bool
	}{
		{row: installed, kind: "tui", wantKind: "tui", wantC: "x-tui"},
		{row: installed, kind: "", wantKind: "gui", wantC: "x"},
		{row: akapi.Row{ID: "example.com/x", Active: "1.0", Command: "xd", UIs: uis[2:]}, wantKind: "wui", wantC: "x-wui"},
		{row: akapi.Row{ID: "example.com/x", Active: "1.0", Command: "x"}, wantKind: "gui", wantC: "x"},
		{row: akapi.Row{ID: "example.com/x", Active: "1.0", Command: "x"}, kind: "tui", fails: true},
		{row: akapi.Row{ID: "example.com/x", Active: "1.0", Command: "x", UIs: uis[:1]}, kind: "wui", fails: true},
		{row: akapi.Row{ID: "example.com/x", UIs: uis}, fails: true}, // not installed
	} {
		kind, command, err := Choose(each.row, each.kind)
		if each.fails != (err != nil) || !each.fails && (kind != each.wantKind || command != each.wantC) {
			t.Errorf("%+v %q: %q %q %v", each.row.UIs, each.kind, kind, command, err)
		}
	}
	if Word("gui") != "Window" || Word("tui") != "Terminal" || Word("wui") != "Browser" {
		t.Fatal("the words")
	}
}

// TestUI: a GUI started detached, a TUI in a terminal, a WUI by
// "<command> open", its words its error.
func TestUI(t *testing.T) {
	layout := launch.Layout{Root: t.TempDir()}
	suffix := ""
	if runtime.GOOS == "windows" {
		suffix = ".exe"
	}
	os.MkdirAll(layout.Bin(), 0o755)
	for _, name := range []string{"x", "x-tui", "x-wui"} {
		os.WriteFile(filepath.Join(layout.Bin(), name+suffix), nil, 0o755)
	}
	var started, terminal, wui string
	Start = func(definition spec.Definition) error { started = definition.Program; return nil }
	Terminal = func(folder string, argv ...string) error { terminal = strings.Join(argv, " "); return nil }
	RunWUI = func(_ context.Context, shim, _ string) ([]byte, error) { wui = shim; return nil, nil }
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(UI(layout, "gui", "x"))
	must(UI(layout, "tui", "x-tui"))
	must(UI(layout, "wui", "x-wui"))
	if filepath.Base(started) != "x"+suffix || filepath.Base(terminal) != "x-tui"+suffix || filepath.Base(wui) != "x-wui"+suffix {
		t.Fatalf("started %q, terminal %q, wui %q", started, terminal, wui)
	}
	RunWUI = func(context.Context, string, string) ([]byte, error) {
		return []byte("nothing answers at 127.0.0.1:1\n"), os.ErrDeadlineExceeded
	}
	if err := UI(layout, "wui", "x-wui"); err == nil || !strings.Contains(err.Error(), "nothing answers") {
		t.Fatalf("a WUI that fails: %v", err)
	}
	if err := UI(layout, "tui", "y"); err == nil || !strings.Contains(err.Error(), "not installed") {
		t.Fatalf("no shim: %v", err)
	}
	if err := UI(layout, "vr", "x"); err == nil {
		t.Fatal("a kind not known")
	}
}

// TestCommandInAJob: where the system refuses a detached start (Windows: a
// job that lets no process leave it), the app is started attached rather
// than not at all.
func TestCommandInAJob(t *testing.T) {
	layout := launch.Layout{Root: t.TempDir()}
	suffix := ""
	if runtime.GOOS == "windows" {
		suffix = ".exe"
	}
	os.MkdirAll(layout.Bin(), 0o755)
	os.WriteFile(filepath.Join(layout.Bin(), "x"+suffix), nil, 0o755)
	var asked []bool
	Start = func(definition spec.Definition) error {
		asked = append(asked, definition.Detached)
		if definition.Detached {
			return spec.Unsupported("Detached", "windows", "cannot detach: this program runs in a job that does not let processes leave it")
		}
		return nil
	}
	if err := Command(layout, "x"); err != nil {
		t.Fatal(err)
	}
	if len(asked) != 2 || !asked[0] || asked[1] {
		t.Fatalf("starts asked (detached?): %v, want [true false]", asked)
	}
}
