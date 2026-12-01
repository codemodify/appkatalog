package main

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/codemodify/appkatalog/internal/launch"
)

// firstStartSetup is the person's first-run setup, which the desktop UI
// does at its first start (spec 1.1a; the OS packages say so: "Each user
// runs `appkatalog setup` once (the desktop UI does it at its first
// start)"): when the person's ~/.appkatalog is not there yet, the CLI
// beside this program runs `setup` (~/.appkatalog, the shim, the user's
// service, PATH for new sessions, appk), as the install scripts run it.
// Without it a person who installs the Windows MSI and opens App Katalog
// from the Start menu never has it on Path (the live dry run's w11, a
// first-time user, 2026-12-01). A failure is said, never fatal: the
// window still opens.
func firstStartSetup() {
	layout, err := launch.UserLayout()
	if err != nil {
		return
	}
	if _, err := os.Stat(layout.Root); !errors.Is(err, fs.ErrNotExist) {
		return
	}
	cli := besideGUI("appkatalog")
	if _, err := os.Stat(cli); err != nil {
		return
	}
	command := exec.Command(cli, "setup")
	command.Stdout, command.Stderr = os.Stderr, os.Stderr
	quiet(command)
	if err := command.Run(); err != nil {
		os.Stderr.WriteString("appkatalog-gui: the first start's setup: " + err.Error() + "\n")
	}
}

// besideGUI is a program in this program's own folder.
func besideGUI(name string) string {
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	exe, err := os.Executable()
	if err != nil {
		return name
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return filepath.Join(filepath.Dir(exe), name)
}
