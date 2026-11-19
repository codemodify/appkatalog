// Package open starts an installed app's main command for the UIs' Open
// (spec 6.2): through its shim in ~/.appkatalog/bin, so that a folder pin
// and the active version decide as on the command line, as a detached
// process of the UI's own (system-process-all), never the daemon's child.
package open

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/codemodify/appkatalog/internal/format"
	"github.com/codemodify/appkatalog/internal/launch"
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
	if err := format.CheckCommandName(command); err != nil {
		return err
	}
	shim := filepath.Join(layout.Bin(), command)
	if runtime.GOOS == "windows" {
		shim += ".exe"
	}
	if _, err := os.Stat(shim); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%s is not installed (no %s)", command, shim)
		}
		return err
	}
	home, _ := os.UserHomeDir()
	return Start(spec.Definition{Program: shim, Dir: home, Detached: true})
}
