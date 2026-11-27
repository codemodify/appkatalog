// Package launch is what appkatalog-shim does (spec 4.6, 5.4), shared
// with the CLI's "run": the layout of ~/.appkatalog, and how a command
// started in a folder finds the version to run: the app owning the
// command (shims/<command>), a folder pin (.appkatalog-pins, walking
// up), else the app's active version, then that version's path of the
// command (apps/<id>/.appkatalog/commands.json).
//
// Standard library only, and few packages of it: the shim must start in
// about a millisecond and stay small (spec 1). It never touches the
// network or the daemon.
package launch

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// PinFile is the folder pin file's name, the same in every edition.
const PinFile = ".appkatalog-pins"

// MaxPinFile is the most a pin file is read.
const MaxPinFile = 64 << 10

// Layout is appkatalog's places (spec 4.1; the suite's one layout, the
// owner 2026-11-26): Root keeps what must stay at a stable path, the rest
// is in the suite's data folder.
type Layout struct {
	// Root is ~/.appkatalog (or the system place): bin/ (on PATH), apps/
	// (the shims' and launches' paths), shims/ (each command's owner: the
	// shim reads it, with nothing but the standard library) and staging/
	// (beside apps/: an unpacked version is renamed into it).
	Root string
	// Data holds state/ (installed, registries, trust, pins, settings,
	// the remote's certificate, the fleet's, the brand's config): the
	// user's ~/.data/appkatalog, the system's its data folder. "" is Root
	// (appkatalog before 2026-11-26, and tests).
	Data string
	// CacheDir is the cache's folder: "" is Data's cache/ (the user's
	// ~/.data/appkatalog/cache; the system's own cache folder).
	CacheDir string
}

// UserLayout is the user's: ~/.appkatalog and ~/.data/appkatalog, the same
// on every system (vfs-source-disk's UserPlaces data folder).
func UserLayout() (Layout, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Layout{}, err
	}
	return Layout{Root: filepath.Join(home, ".appkatalog"), Data: filepath.Join(home, ".data", "appkatalog")}, nil
}

// dataRoot is Data, else Root.
func (thisRef Layout) dataRoot() string {
	if thisRef.Data != "" {
		return thisRef.Data
	}
	return thisRef.Root
}

// Bin holds the shims and appkatalog-shim itself.
func (thisRef Layout) Bin() string { return filepath.Join(thisRef.Root, "bin") }

// Apps holds the apps.
func (thisRef Layout) Apps() string { return filepath.Join(thisRef.Root, "apps") }

// App is an app's folder: apps/<publisher id>/<name>.
func (thisRef Layout) App(id string) string {
	return filepath.Join(thisRef.Apps(), filepath.FromSlash(id))
}

// Version is a version's folder.
func (thisRef Layout) Version(id, version string) string {
	return filepath.Join(thisRef.App(id), version)
}

// Meta is appkatalog's own files for an app (a version can't start with
// ".").
func (thisRef Layout) Meta(id string) string { return filepath.Join(thisRef.App(id), ".appkatalog") }

// Active is the file naming the app's active version.
func (thisRef Layout) Active(id string) string { return filepath.Join(thisRef.Meta(id), "active") }

// Commands is the file of each version's commands' paths.
func (thisRef Layout) Commands(id string) string {
	return filepath.Join(thisRef.Meta(id), "commands.json")
}

// State holds appkatalog's state files.
func (thisRef Layout) State() string { return filepath.Join(thisRef.dataRoot(), "state") }

// Shims holds each command's owner file (the shim reads it).
func (thisRef Layout) Shims() string { return filepath.Join(thisRef.Root, "shims") }

// Owner is the file naming the app that owns a command.
func (thisRef Layout) Owner(command string) string {
	return filepath.Join(thisRef.Shims(), command)
}

// Cache holds what can be fetched again.
func (thisRef Layout) Cache() string {
	if thisRef.CacheDir != "" {
		return thisRef.CacheDir
	}
	return filepath.Join(thisRef.dataRoot(), "cache")
}

// Staging holds unpacking jobs.
func (thisRef Layout) Staging() string { return filepath.Join(thisRef.Root, "staging") }

// Error is why a command can't run, with the exit code the shim ends
// with.
type Error struct {
	Code int
	Text string
}

func (thisRef *Error) Error() string { return thisRef.Text }

// Target is what a command runs.
type Target struct {
	App, Version, Program string
	// Pinned is the pin file that chose the version, "" for the active
	// one.
	Pinned string
}

// CommandName is a command's name from the program's name as started:
// its base name, ".exe" taken off.
func CommandName(arg0 string) string {
	name := filepath.Base(arg0)
	if strings.EqualFold(filepath.Ext(name), ".exe") {
		name = name[:len(name)-4]
	}
	return name
}

// Resolve finds what command runs when started in dir; pins are read
// unless pins is false (APPKATALOG_PINS=off).
func (thisRef Layout) Resolve(command, dir string, pins bool) (Target, error) {
	owner, err := readSmall(thisRef.Owner(command), 1024)
	if errors.Is(err, os.ErrNotExist) {
		// not yet moved (the daemon moves state/shims to shims at its start, 2026-11-26)
		owner, err = readSmall(filepath.Join(thisRef.Root, "state", "shims", command), 1024)
	}
	if err != nil || strings.TrimSpace(string(owner)) == "" {
		return Target{}, &Error{Code: 127, Text: command + ": not a command appkatalog installed (no " + thisRef.Owner(command) + ")"}
	}
	app := strings.TrimSpace(string(owner))
	if !safeID(app) {
		return Target{}, &Error{Code: 127, Text: command + ": " + thisRef.Owner(command) + " does not name an app"}
	}
	return thisRef.ResolveApp(app, command, "", dir, pins)
}

// ResolveApp finds what app's command runs: version when given, else the
// folder pin (unless pins is false), else the active version.
func (thisRef Layout) ResolveApp(app, command, version, dir string, pins bool) (Target, error) {
	target := Target{App: app, Version: version}
	if target.Version == "" && pins && dir != "" {
		if pinned, file, err := FindPin(dir, app); err != nil {
			return Target{}, &Error{Code: 127, Text: command + ": " + err.Error()}
		} else if pinned != "" {
			target.Version, target.Pinned = pinned, file
		}
	}
	if target.Version == "" {
		active, err := readSmall(thisRef.Active(app), 256)
		if err != nil {
			return Target{}, &Error{Code: 127, Text: command + ": " + app + " has no active version (" + err.Error() + ")"}
		}
		target.Version = strings.TrimSpace(string(active))
	}
	if !safeElement(target.Version) {
		return Target{}, &Error{Code: 127, Text: command + ": " + strings.TrimSpace(target.Version) + " is not a version"}
	}
	commands, err := ReadCommands(thisRef.Commands(app))
	if err != nil {
		return Target{}, &Error{Code: 127, Text: command + ": " + err.Error()}
	}
	paths, installed := commands[target.Version]
	if !installed {
		text := command + ": version " + target.Version + " of " + app + " is not installed."
		if target.Pinned != "" {
			text = command + ": version " + target.Version + " is pinned in " + target.Pinned + " but not installed."
		}
		return Target{}, &Error{Code: 127, Text: text + " Install it: appkatalog install " + app + "@" + target.Version}
	}
	if command == "" {
		command = paths[""] // the main command, when asked for the app
	}
	relative, ok := paths[command]
	if !ok || relative == "" || !safeRelative(relative) {
		return Target{}, &Error{Code: 127, Text: command + ": version " + target.Version + " of " + app + " has no such command"}
	}
	target.Program = filepath.Join(thisRef.Version(app, target.Version), filepath.FromSlash(relative))
	return target, nil
}

// ReadCommands reads commands.json: {"<version>": {"<command>": "<path>"}},
// the main command's name under "".
func ReadCommands(path string) (map[string]map[string]string, error) {
	data, err := readSmall(path, 4<<20)
	if err != nil {
		return nil, err
	}
	commands, err := parseCommands(data)
	if err != nil {
		return nil, errors.New(path + " does not read: " + err.Error())
	}
	return commands, nil
}

// FindPin walks up from dir to the root (at most 64 levels) and returns
// the version the first pin file naming app pins, and that file.
func FindPin(dir, app string) (version, file string, err error) {
	dir = filepath.Clean(dir)
	for level := 0; level < 64; level++ {
		file = filepath.Join(dir, PinFile)
		// a file that does not read (another user's, too large) is no pin
		if data, err := readSmall(file, MaxPinFile); err == nil {
			for _, pin := range ParsePins(data) {
				if pin.App == app {
					return pin.Version, file, nil
				}
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return "", "", nil
}

// Pin is a line of a pin file.
type Pin struct {
	App, Version string
	// Line is its line's number, from 1.
	Line int
}

// ParsePins reads a pin file: one "<app> <version>" a line, spaces or
// tabs between, "#" starts a comment; lines that are neither are skipped.
func ParsePins(data []byte) []Pin {
	var pins []Pin
	for number, line := range strings.Split(string(data), "\n") {
		if cut := strings.IndexByte(line, '#'); cut >= 0 {
			line = line[:cut]
		}
		fields := strings.Fields(line)
		if len(fields) != 2 || !safeID(fields[0]) || !safeElement(fields[1]) {
			continue
		}
		pins = append(pins, Pin{App: fields[0], Version: fields[1], Line: number + 1})
	}
	return pins
}

var errLarge = errors.New("too large")

func readSmall(path string, most int64) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data := make([]byte, most+1)
	n := 0
	for n < len(data) {
		count, err := file.Read(data[n:])
		n += count
		if err != nil {
			break
		}
	}
	if int64(n) > most {
		return nil, errLarge
	}
	return data[:n], nil
}

// safeID is a coarse check of an app ID read from a file: lowercase
// letters, digits, ".", "-", "/"; no ".." or empty element. The daemon
// wrote it after the full rules; this keeps a hand-edited file from
// leading anywhere.
func safeID(id string) bool {
	if id == "" || len(id) > 512 || strings.Contains(id, "..") || strings.HasPrefix(id, "/") || strings.HasSuffix(id, "/") || strings.Contains(id, "//") {
		return false
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '.' || r == '-' || r == '_' || r == '/') {
			return false
		}
	}
	return strings.Contains(id, "/")
}

// safeElement is a version: one folder name, no separator, not "." or
// "..", not starting with ".".
func safeElement(name string) bool {
	return name != "" && len(name) <= 64 && !strings.ContainsAny(name, `/\:`) && !strings.HasPrefix(name, ".")
}

// safeRelative is a command's path: relative, no ".." element.
func safeRelative(path string) bool {
	if path == "" || strings.HasPrefix(path, "/") || strings.ContainsAny(path, `\:`) {
		return false
	}
	for _, element := range strings.Split(path, "/") {
		if element == "" || element == "." || element == ".." {
			return false
		}
	}
	return true
}
