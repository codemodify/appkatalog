// Package desktop makes and removes an app's desktop integration (spec
// 5.5): menu entries with icons and translations, the file types and URL
// schemes its commands open, defaults only when the user said yes,
// autostart only when the user said yes. Every entry is named
// appkatalog-<publisher>-<name>-<command> and points at the command's
// shim, so a switch of versions needs no rewrite.
//
// This is the workaround goframework's ledger row R304 names (a
// system-desktop-entries module for every OS): Linux and the BSDs here,
// with the standard library; Windows and macOS come in milestone 5.
package desktop

import (
	"strings"

	"github.com/codemodify/appkatalog/internal/format"
)

// App is what an app's desktop integration is made from.
type App struct {
	ID       string
	Title    format.Text
	Comment  format.Text
	Language string
	// Icon is a PNG the daemon encoded (never the publisher's bytes), ""
	// for none.
	Icon string
	// What the user said yes to (the first install's questions, spec
	// 6.4): Defaults makes the app the default for the file types it asks
	// to open (default "ask"), Handlers for the URL schemes it asks to
	// handle, Autostart starts it at login.
	Defaults, Handlers, Autostart bool
	Commands                      []Command
}

// Command is a command with a menu entry, file types, URL schemes or
// autostart.
type Command struct {
	Name      string
	Shim      string
	Menu      *format.Menu
	Opens     *format.Opens
	Autostart *format.Autostart
}

// Integration makes and removes desktop entries.
type Integration interface {
	// Install makes the app's entries and returns every file it made (and
	// every default it set), for Remove; on an error, what it made so far.
	Install(app App) ([]string, error)
	// Remove takes away what Install made.
	Remove(made []string)
}

// ForPlatform is the integration of goos: freedesktop's on Linux and the
// BSDs; none elsewhere yet (milestone 5).
func ForPlatform(goos string) Integration {
	switch goos {
	case "linux", "freebsd", "openbsd", "netbsd", "dragonfly":
		return &Freedesktop{}
	}
	return none{}
}

type none struct{}

func (none) Install(App) ([]string, error) { return nil, nil }
func (none) Remove([]string)               {}

// EntryID is an entry's name: appkatalog-<publisher with / and . as
// ->-<name>-<command>.
func EntryID(app, command string) string {
	return IconName(app) + "-" + command
}

// IconName is the app's icon's name: appkatalog-<publisher>-<name>.
func IconName(app string) string {
	return "appkatalog-" + strings.NewReplacer("/", "-", ".", "-").Replace(app)
}
