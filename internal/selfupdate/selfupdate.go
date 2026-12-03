// Package selfupdate is appkatalog updating itself (spec 1.1): appkatalog
// is an app in its own registry (appkatalog.net/appkatalog; a branded
// edition's self_app in its brand's registry), installed and updated by
// the daemon like any app, its programs its commands (appkatalog the
// main one, appkatalogd, appkatalog-tui, appkatalog-wui, appkatalog-gui:
// the names only appkatalog's own app may take, format.AllowOwnApp).
// Every program of the edition starts with Handoff: when the installed
// copy is newer than the program that started (the OS package's, or the
// one the daemon ran before it updated itself), the program becomes the
// newer copy's.
package selfupdate

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/codemodify/appkatalog/internal/brand"
	"github.com/codemodify/appkatalog/internal/format"
	"github.com/codemodify/appkatalog/internal/launch"
)

// ID is appkatalog's own app ID.
const ID = "appkatalog.net/appkatalog" // published by appkatalog.net (the owner, 2026-12-03; was codemodify.net/appkatalog)

// handedOff is set in the newer copy's environment to its version: it
// never hands off to that version again (a copy whose own version is not
// the folder's would loop), only to a later one.
const handedOff = "APPKATALOG_HANDED_OFF"

// App is the edition's own app ID: appkatalog's, a brand's self_app, ""
// when a branded edition names none (it does not update itself: never
// to appkatalog's own edition, which would drop the brand).
func App(brand *format.Brand) string {
	if brand == nil {
		return ID
	}
	return brand.SelfApp
}

// Newer is whether version a is newer than b: up to four numbers, n.n.n
// or the owner's dated YYYY.MM.DD and YYYY.MM.DD.N (2026-11-25), a
// missing number 0 (2026.11.25 is 2026.11.25.0), compared number by
// number (a "-suffix" is older than the same numbers without one); false
// when either is not such a version.
func Newer(a, b string) bool {
	x, okA := parse(a)
	y, okB := parse(b)
	if !okA || !okB {
		return false
	}
	for i := range x.numbers {
		if x.numbers[i] != y.numbers[i] {
			return x.numbers[i] > y.numbers[i]
		}
	}
	switch {
	case x.pre == y.pre:
		return false
	case x.pre == "":
		return true
	case y.pre == "":
		return false
	}
	return x.pre > y.pre
}

type version struct {
	numbers [4]int
	pre     string
}

func parse(text string) (version, bool) {
	var made version
	core, pre, _ := strings.Cut(strings.TrimPrefix(text, "v"), "-")
	core, _, _ = strings.Cut(core, "+")
	parts := strings.Split(core, ".")
	if len(parts) < 1 || len(parts) > len(made.numbers) {
		return made, false
	}
	for i, part := range parts {
		number, err := strconv.Atoi(part)
		if err != nil || number < 0 {
			return made, false
		}
		made.numbers[i] = number
	}
	made.pre = pre
	return made, true
}

// Installed is the installed copy's active version and its folder, ""
// when none.
func Installed(layout launch.Layout, id string) (string, string) {
	if id == "" {
		return "", ""
	}
	data, err := os.ReadFile(layout.Active(id))
	if err != nil {
		return "", ""
	}
	active := strings.TrimSpace(string(data))
	if format.CheckVersion(active) != nil {
		return "", ""
	}
	return active, layout.Version(id, active)
}

// Target is the program a running one (named program, at version) hands
// off to: the installed copy's command of that name (its commands.json,
// as the shim reads it), when the copy is newer; "" otherwise.
func Target(layout launch.Layout, id, program, running string) string {
	active, _ := Installed(layout, id)
	if active == "" || !Newer(active, running) || os.Getenv(handedOff) == active {
		return ""
	}
	target, err := layout.ResolveApp(id, program, active, "", false)
	if err != nil {
		return ""
	}
	path := target.Program
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		return ""
	}
	if self, err := os.Executable(); err == nil {
		if same, _ := filepath.EvalSymlinks(self); same != "" {
			self = same
		}
		if target, _ := filepath.EvalSymlinks(path); target == self {
			return ""
		}
	}
	return path
}

// Handoff becomes the newer installed copy of program when there is one
// (Target), with the same arguments; it returns when there is none. On
// Windows the copy runs as a child and this process ends with its code.
func Handoff(layout launch.Layout, id, program, running string) {
	target := Target(layout, id, program, running)
	if target == "" {
		return
	}
	active, _ := Installed(layout, id)
	os.Setenv(handedOff, active)
	os.Exit(become(target, append([]string{target}, os.Args[1:]...)))
}

// HandoffUser is Handoff for a user's program of this edition (the CLI,
// the TUI, the WUI, the GUI): the user's ~/.appkatalog, the edition's own
// app (App of the baked brand).
func HandoffUser(program, running string) {
	if layout, err := launch.UserLayout(); err == nil {
		Handoff(layout, App(brand.Baked()), program, running)
	}
}
