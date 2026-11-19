package service

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/codemodify/appkatalog/internal/desktop"
	"github.com/codemodify/appkatalog/internal/format"
)

// commandsOf are the commands of every installed version of app:
// {version: {command: path, "": main command's name}}.
func (thisRef *Service) commandsOf(app *installedApp) map[string]map[string]string {
	all := map[string]map[string]string{}
	for version, installed := range app.Versions {
		release := releaseOf(installed)
		paths := map[string]string{}
		for _, command := range release.Commands {
			paths[command.Name] = command.PathFor(thisRef.options.GOOS, thisRef.options.GOARCH)
			if command.Main {
				paths[""] = command.Name
			}
		}
		all[version] = paths
	}
	return all
}

// owner is the app owning a command's name, "" for none.
func (thisRef *Service) owner(command string) string {
	data, err := os.ReadFile(thisRef.layout.Owner(command))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

// shimFile is a command's shim in bin.
func (thisRef *Service) shimFile(command string) string {
	return filepath.Join(thisRef.layout.Bin(), command+exeSuffix(thisRef.options.GOOS))
}

// linkCommands writes the app's commands.json and makes a shim for each
// command of its versions that has none (spec 5.4): a hard link to
// appkatalog-shim, a copy where links fail. A name another app owns is
// refused, naming both, unless take; a file in bin appkatalog did not make
// is never written over. It returns the shims it made (for an undo);
// under the lock.
func (thisRef *Service) linkCommands(app *installedApp, take bool) ([]string, error) {
	commands := thisRef.commandsOf(app)
	names := map[string]bool{}
	for _, paths := range commands {
		for name := range paths {
			if name != "" {
				names[name] = true
			}
		}
	}
	sorted := make([]string, 0, len(names))
	for name := range names {
		sorted = append(sorted, name)
	}
	sort.Strings(sorted)
	for _, name := range sorted {
		if owner := thisRef.owner(name); owner != "" && owner != app.ID && !take {
			return nil, refused("the command %s belongs to %s; installing %s would take it (appkatalog install %s --take-commands lets it)", name, owner, app.ID, app.ID)
		}
		if thisRef.owner(name) == "" {
			if _, err := os.Lstat(thisRef.shimFile(name)); err == nil {
				return nil, refused("%s is in %s and appkatalog did not make it: it is never written over", filepath.Base(thisRef.shimFile(name)), thisRef.layout.Bin())
			}
		}
	}
	if _, err := os.Stat(thisRef.shimProgram()); err != nil {
		if err := thisRef.ensureShim(); err != nil {
			return nil, err
		}
	}
	data, err := json.MarshalIndent(commands, "", "\t")
	if err != nil {
		return nil, err
	}
	if err := writeFile(thisRef.layout.Commands(app.ID), append(data, '\n'), 0o644); err != nil {
		return nil, err
	}
	var made []string
	for _, name := range sorted {
		owner := thisRef.owner(name)
		if owner == app.ID {
			if _, err := os.Lstat(thisRef.shimFile(name)); err == nil {
				continue
			}
		}
		if owner != "" && owner != app.ID {
			// taken from another app: that app loses the shim
			thisRef.options.Log("info", fmt.Sprintf("%s takes the command %s from %s", app.ID, name, owner))
		}
		if err := thisRef.makeShim(name); err != nil {
			return made, err
		}
		if err := writeFile(thisRef.layout.Owner(name), []byte(app.ID+"\n"), 0o644); err != nil {
			os.Remove(thisRef.shimFile(name))
			return made, err
		}
		made = append(made, name)
	}
	return made, nil
}

// makeShim links bin/<name> to appkatalog-shim (a copy where links fail).
func (thisRef *Service) makeShim(name string) error {
	target := thisRef.shimFile(name)
	temporary := target + ".new"
	os.Remove(temporary)
	if err := os.Link(thisRef.shimProgram(), temporary); err != nil {
		data, readErr := os.ReadFile(thisRef.shimProgram())
		if readErr != nil {
			return readErr
		}
		if err := os.WriteFile(temporary, data, 0o755); err != nil {
			return err
		}
	}
	return os.Rename(temporary, target)
}

// unlinkCommands removes shims (and their owner files).
func (thisRef *Service) unlinkCommands(names []string) {
	for _, name := range names {
		os.Remove(thisRef.shimFile(name))
		os.Remove(thisRef.layout.Owner(name))
	}
}

// pruneCommands removes the shims of the app's commands no installed
// version has any more, and rewrites commands.json; under the lock.
func (thisRef *Service) pruneCommands(app *installedApp) error {
	commands := thisRef.commandsOf(app)
	keep := map[string]bool{}
	for _, paths := range commands {
		for name := range paths {
			keep[name] = true
		}
	}
	entries, _ := os.ReadDir(filepath.Join(thisRef.layout.State(), "shims"))
	for _, entry := range entries {
		if !keep[entry.Name()] && thisRef.owner(entry.Name()) == app.ID {
			thisRef.unlinkCommands([]string{entry.Name()})
		}
	}
	if len(app.Versions) == 0 {
		return nil
	}
	data, err := json.MarshalIndent(commands, "", "\t")
	if err != nil {
		return err
	}
	return writeFile(thisRef.layout.Commands(app.ID), append(data, '\n'), 0o644)
}

// desktopFor makes the active version's desktop entries in place of the
// ones made before (spec 5.5: they point at the shim, so a switch only
// changes titles and icons); a failure is logged, never the install's;
// under the lock. It gives what the person is to be told.
func (thisRef *Service) desktopFor(app *installedApp) []string {
	if thisRef.options.Desktop == nil {
		return nil
	}
	thisRef.options.Desktop.Remove(app.Desktop)
	app.Desktop = nil
	version, ok := app.Versions[app.Active]
	if !ok {
		return nil
	}
	release := releaseOf(version)
	var record format.AppRecord
	format.Decode("app", app.App, &record)
	entry := desktop.App{ID: app.ID, Title: record.Title, Comment: record.Summary, Language: thisRef.settings.Language,
		Group: thisRef.editionName(), Defaults: app.Defaults, Handlers: app.Handlers, Autostart: app.Autostart}
	if version.Icon != "" {
		entry.Icon = thisRef.mediaFile(version.Icon)
	}
	for _, command := range release.Commands {
		if command.Menu == nil && command.Opens == nil && (command.Autostart == nil || !app.Autostart) {
			continue
		}
		entry.Commands = append(entry.Commands, desktop.Command{Name: command.Name, Shim: thisRef.shimFile(command.Name),
			Menu: command.Menu, Opens: command.Opens, Autostart: command.Autostart})
	}
	if len(entry.Commands) == 0 {
		return nil
	}
	made, notes, err := thisRef.options.Desktop.Install(entry)
	app.Desktop = made
	if err != nil {
		thisRef.options.Log("warning", fmt.Sprintf("%s: desktop entries: %v", app.ID, err))
		notes = append(notes, fmt.Sprintf("Its menu entries were not all made: %v", err))
	}
	return notes
}

// editionName is the Start menu's and Applications' folder: the brand's
// name, or appkatalog.
func (thisRef *Service) editionName() string {
	if brand := thisRef.options.Brand; brand != nil {
		if name := brand.Name.In(thisRef.settings.Language); name != "" {
			return name
		}
	}
	return "appkatalog"
}
