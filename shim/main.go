// Command appkatalog-shim runs an app's command (spec 4.6, 5.4). It is
// copied or hard-linked into ~/.appkatalog/bin under each command's name;
// started as `commander`, it reads its own name, finds the app owning
// that command (shims/commander), the version to run (the first
// .appkatalog-pins naming the app, walking up from the working folder,
// unless APPKATALOG_PINS=off; else the app's active version), that
// version's path of the command (apps/<id>/.appkatalog/commands.json),
// and runs it with the same arguments, environment and working folder:
// on POSIX by exec (the shim becomes the app); on Windows as a child in
// the same console, in a job object so it ends with the shim, Ctrl+C left
// to it, its exit code returned.
//
// A version not installed fails with exit code 127 and the install
// command; the shim never touches the network or the daemon, and nothing
// is ever downloaded by itself. Standard library only (no goframework
// module): it must start in about a millisecond.
package main

import (
	"os"
	"path/filepath"

	"github.com/codemodify/appkatalog/internal/launch"
)

func main() {
	command := launch.CommandName(os.Args[0])
	layout, err := layoutOf()
	if err != nil {
		fail(127, command+": "+err.Error())
	}
	if command == "appkatalog-shim" {
		fail(2, "appkatalog-shim runs an app's command: it is linked into "+layout.Bin()+" under the command's name")
	}
	dir, err := os.Getwd()
	if err != nil {
		dir = ""
	}
	target, err := layout.Resolve(command, dir, os.Getenv("APPKATALOG_PINS") != "off")
	if err != nil {
		if problem, ok := err.(*launch.Error); ok {
			fail(problem.Code, problem.Text)
		}
		fail(127, err.Error())
	}
	os.Exit(run(target.Program, os.Args))
}

// layoutOf is the layout of the folder the shim runs from, when it is a
// layout's bin (a system-wide install, or a test's), else the user's.
func layoutOf() (launch.Layout, error) {
	if exe, err := os.Executable(); err == nil {
		bin := filepath.Dir(exe)
		root := filepath.Dir(bin)
		if filepath.Base(bin) == "bin" {
			// its owners' folder: shims/ (since 2026-11-26), state/shims/ before (read too)
			if info, err := os.Stat(filepath.Join(root, "shims")); err == nil && info.IsDir() {
				return launch.Layout{Root: root}, nil
			}
			if info, err := os.Stat(filepath.Join(root, "state", "shims")); err == nil && info.IsDir() {
				return launch.Layout{Root: root}, nil
			}
		}
	}
	return launch.UserLayout()
}

func fail(code int, text string) {
	os.Stderr.WriteString(text + "\n")
	os.Exit(code)
}
