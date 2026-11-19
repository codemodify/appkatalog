// Package desktop makes and removes an app's desktop integration (spec
// 5.5) through goframework's system-desktop-entries (R304): one entry per
// command with a menu entry, file types, URL schemes or an autostart,
// named appkatalog-<publisher>-<name>-<command> and pointing at the
// command's shim (a switch of versions needs no rewrite); defaults only
// for what the user said yes to, autostart only when the user said yes.
package desktop

import (
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"

	"github.com/codemodify/appkatalog/internal/format"
	entries "goframework.io/system-desktop-entries"
)

// App is what an app's desktop integration is made from.
type App struct {
	ID       string
	Title    format.Text
	Comment  format.Text
	Language string
	// Group is the Start menu's and Applications' folder (Windows,
	// macOS): the edition's name.
	Group string
	// Icon is a PNG file the daemon encoded (never the publisher's
	// bytes), "" for none.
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
	// Install makes the app's entries and returns their IDs, for Remove
	// (on an error, the ones made so far), and what the person is to be
	// told (a default this system leaves to them).
	Install(app App) (ids, notes []string, err error)
	// Remove takes the entries away.
	Remove(ids []string)
}

// Entries is the integration through system-desktop-entries.
type Entries struct {
	Desktop entries.Desktop
}

// ForScope is the integration of the user's desktop, or every user's.
func ForScope(system bool) Integration {
	if system {
		return &Entries{Desktop: entries.Desktop{Scope: entries.System}}
	}
	return &Entries{}
}

// EntryID is an entry's ID: appkatalog-<publisher with / and . as
// ->-<name>-<command>.
func EntryID(app, command string) string {
	return IconName(app) + "-" + command
}

// IconName is the app's icon's name: appkatalog-<publisher>-<name>.
func IconName(app string) string {
	return "appkatalog-" + strings.NewReplacer("/", "-", ".", "-").Replace(app)
}

// text is a format.Text as entries take it: every language, and the
// person's under "".
func text(value format.Text, language string) entries.Text {
	if len(value) == 0 {
		return nil
	}
	made := entries.Text{"": value.In(language)}
	for tag, each := range value {
		made[tag] = each
	}
	return made
}

// Install makes the app's entries.
func (thisRef *Entries) Install(app App) ([]string, []string, error) {
	var ids, notes []string
	picture := readIcon(app.Icon)
	for _, command := range app.Commands {
		entry := entries.Entry{ID: EntryID(app.ID, command.Name), Title: text(app.Title, app.Language), Comment: text(app.Comment, app.Language),
			Exec: command.Shim, Icon: picture, Group: app.Group, Hidden: command.Menu == nil}
		if command.Menu != nil {
			entry.Title = text(command.Menu.Title, app.Language)
			if len(command.Menu.Comment) > 0 {
				entry.Comment = text(command.Menu.Comment, app.Language)
			}
			entry.Categories, entry.Terminal = command.Menu.Categories, command.Menu.Terminal
		}
		var defaults []string
		if command.Opens != nil {
			for _, kind := range command.Opens.FileTypes {
				entry.FileTypes = append(entry.FileTypes, entries.FileType{MIME: kind.MIME, Extensions: kind.Extensions, Description: text(kind.Description, app.Language)})
				if app.Defaults && kind.Default == "ask" {
					defaults = append(defaults, kind.MIME)
				}
			}
			for _, scheme := range command.Opens.URLSchemes {
				entry.Schemes = append(entry.Schemes, scheme.Scheme)
				if app.Handlers && scheme.Default == "ask" {
					defaults = append(defaults, "x-scheme-handler/"+scheme.Scheme)
				}
			}
		}
		if app.Autostart && command.Autostart != nil {
			entry.Autostart = &entries.Autostart{Args: command.Autostart.Args}
		}
		if entry.Hidden && len(entry.FileTypes) == 0 && len(entry.Schemes) == 0 && entry.Autostart == nil {
			continue
		}
		if len(entry.Title) == 0 {
			entry.Title = entries.Text{"": command.Name}
		}
		if err := thisRef.Desktop.Install(entry); err != nil {
			return ids, notes, fmt.Errorf("%s: %w", entry.ID, err)
		}
		ids = append(ids, entry.ID)
		// all at once (on Linux and the BSDs a call replaces the entry's
		// defaults in mimeapps.list; on Windows and macOS it adds to them);
		// where the system refuses, one at a time to find what it takes
		// (Windows: URL schemes, not file types), then those at once
		var left []string
		if len(defaults) > 0 {
			err := thisRef.Desktop.SetDefault(entry.ID, defaults...)
			if errors.Is(err, entries.ErrNotSupported) {
				var taken []string
				for _, kind := range defaults {
					if thisRef.Desktop.SetDefault(entry.ID, kind) == nil {
						taken = append(taken, kind)
					} else {
						left = append(left, kind)
					}
				}
				err = nil
				if len(taken) > 1 {
					err = thisRef.Desktop.SetDefault(entry.ID, taken...)
				}
			}
			if err != nil {
				return ids, notes, fmt.Errorf("%s's defaults: %w", entry.ID, err)
			}
		}
		if len(left) > 0 {
			notes = append(notes, fmt.Sprintf("This system lets only you choose default apps: make %s the default for %s in its settings", entry.Title[""], strings.Join(left, ", ")))
		}
	}
	return ids, notes, nil
}

// Remove takes the entries away. A list from an earlier appkatalog (the
// paths of the files it made itself, and its mimeapps.list lines) has its
// files removed, the entries named by them taken out of every list.
func (thisRef *Entries) Remove(ids []string) {
	for _, id := range ids {
		if !strings.ContainsAny(id, "/\\\x00") {
			thisRef.Desktop.Remove(id)
			continue
		}
		if strings.HasPrefix(id, "mimeapps.list:") || !strings.HasPrefix(filepath.Base(id), "appkatalog-") {
			continue
		}
		if name, ok := strings.CutSuffix(filepath.Base(id), ".desktop"); ok {
			thisRef.Desktop.Remove(name)
		}
		os.Remove(id)
	}
}

// readIcon is the daemon's PNG of the icon, nil for none.
func readIcon(path string) image.Image {
	if path == "" {
		return nil
	}
	file, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer file.Close()
	picture, err := png.Decode(file)
	if err != nil {
		return nil
	}
	return picture
}

// ForHome is the user's integration in another home, the system's tools
// not run (tests, a home being set up).
func ForHome(home string) Integration {
	return &Entries{Desktop: entries.Desktop{Home: home, NoRefresh: true}}
}

// ForSystemRoot is every user's integration written under root, the
// system's tools not run (tests, an image being built).
func ForSystemRoot(root string) Integration {
	return &Entries{Desktop: entries.Desktop{Scope: entries.System, Root: root, NoRefresh: true}}
}
