// Package open starts an installed app's main command or one of its UIs
// for the UIs' Run (spec 6.2): through its shim in ~/.appkatalog/bin, so that a folder pin
// and the active version decide as on the command line, as a detached
// process of the UI's own (system-process-all), never the daemon's child.
package open

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/codemodify/appkatalog/akapi"
	"github.com/codemodify/appkatalog/internal/format"
	"github.com/codemodify/appkatalog/internal/launch"
	"github.com/codemodify/appkatalog/internal/link"
	sysopen "goframework.io/system-open"
	all "goframework.io/system-process-all"
	spec "goframework.io/system-process-spec"
)

// Start is how a process is started; tests stand in for it.
var Start = func(definition spec.Definition) error {
	_, err := all.Start(definition)
	return err
}

// Command starts the command named command (a Row's Command) through its
// shim in layout's bin folder, detached, its output discarded, in the
// user's home folder.
func Command(layout launch.Layout, command string) error {
	shim, home, err := shimOf(layout, command)
	if err != nil {
		return err
	}
	err = Start(spec.Definition{Program: shim, Dir: home, Detached: true})
	var field *spec.FieldError
	if errors.As(err, &field) && field.Field == "Detached" {
		// a job that lets no process leave it (Windows: a scheduled task's,
		// some launchers'): the app starts inside it rather than not at all
		// (the first-time-user gate, w11, 2026-11-27)
		err = Start(spec.Definition{Program: shim, Dir: home})
	}
	return err
}

// Terminal is how a TUI is started in a terminal window (system-open's
// Terminal); tests stand in for it.
var Terminal = sysopen.Terminal

// RunWUI is how a WUI's "open" is run, waited for; tests stand in for it.
var RunWUI = func(ctx context.Context, shim, home string) ([]byte, error) {
	command := exec.CommandContext(ctx, shim, "open")
	command.Dir = home
	return command.CombinedOutput()
}

// UI starts one of an app's user interfaces (spec 6.2's Run): a GUI as
// Command does; a TUI in a terminal window, the user's own (system-open's
// Terminal: Linux and the BSDs xdg-terminal-exec, $TERMINAL and the
// desktop's, macOS Terminal or the one set, Windows Terminal else a
// console); a WUI by "<command> open" (the suite's WUIs' standard: it
// starts the WUI's server when none answers and opens its signed launch
// link in the browser), waited for at most 30 s, its words its error.
func UI(layout launch.Layout, kind, command string) error {
	switch kind {
	case "", format.UIGUI:
		return Command(layout, command)
	case format.UITUI:
		shim, home, err := shimOf(layout, command)
		if err != nil {
			return err
		}
		return Terminal(home, shim)
	case format.UIWUI:
		shim, home, err := shimOf(layout, command)
		if err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		output, err := RunWUI(ctx, shim, home)
		if err != nil {
			if words := strings.TrimSpace(string(output)); words != "" {
				return fmt.Errorf("%s open: %s", command, words)
			}
			return fmt.Errorf("%s open: %w", command, err)
		}
		return nil
	}
	return fmt.Errorf("%q is not a UI (gui, tui, wui)", kind)
}

// Installed starts kind's command (UI's kinds; "" the main command)
// through the user's shims, else the system's (an app installed for
// everyone).
func Installed(kind, command string) error {
	layout, err := launch.UserLayout()
	if err != nil {
		return err
	}
	err = UI(layout, kind, command)
	if err != nil && errors.Is(err, errNotInstalled) {
		if system := UI(link.SystemLayout(""), kind, command); system == nil || !errors.Is(system, errNotInstalled) {
			return system
		}
	}
	return err
}

// Choose is what Run starts of an installed app: the UI of kind, ""
// its first (its only one: an app with one UI runs it directly; gui,
// tui, wui), or with no UI declared its main command as a GUI would be
// (Open, before the ui roles). It returns that UI's kind and command.
func Choose(row akapi.Row, kind string) (string, string, error) {
	if row.Active == "" || row.Command == "" {
		return "", "", fmt.Errorf("%s is not installed", row.ID)
	}
	if len(row.UIs) == 0 {
		if kind != "" && kind != format.UIGUI {
			return "", "", fmt.Errorf("%s has no %s", row.ID, kind)
		}
		return format.UIGUI, row.Command, nil
	}
	for _, ui := range row.UIs {
		if kind == "" || ui.Kind == kind {
			return ui.Kind, ui.Command, nil
		}
	}
	return "", "", fmt.Errorf("%s has no %s", row.ID, kind)
}

// Word is a UI's kind in Run's menu, the same in every UI: Desktop,
// Terminal, Web (the owner's words, 2026-12-03).
func Word(kind string) string {
	switch kind {
	case format.UITUI:
		return "Terminal"
	case format.UIWUI:
		return "Web"
	}
	return "Desktop"
}

// errNotInstalled is a command without a shim.
var errNotInstalled = errors.New("not installed")

// shimOf is command's shim in layout's bin folder, and the home folder.
func shimOf(layout launch.Layout, command string) (string, string, error) {
	if err := format.CheckCommandName(command); err != nil {
		return "", "", err
	}
	shim := filepath.Join(layout.Bin(), command)
	if runtime.GOOS == "windows" {
		shim += ".exe"
	}
	if _, err := os.Stat(shim); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", "", fmt.Errorf("%s is %w (no %s)", command, errNotInstalled, shim)
		}
		return "", "", err
	}
	home, _ := os.UserHomeDir()
	return shim, home, nil
}
