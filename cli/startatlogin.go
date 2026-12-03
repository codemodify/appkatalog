package main

import (
	"path/filepath"
	"strings"
)

// startAtLoginProgram is the program App Katalog's start at login runs (the
// GUI's Startup, its tray): an entry starting it is App Katalog's, whatever
// folder it names and whoever wrote it (an older build's own entry, without
// system-desktop-entries' marker, too; the owner, 2026-12-03).
const startAtLoginProgram = "appkatalog-gui"

// startsAppKatalog is whether a command line (an Exec line, a Run value, a
// LaunchAgent's program) starts App Katalog's GUI: its program's file name,
// quoted or not, any folder, .exe or not.
func startsAppKatalog(command string) bool {
	command = strings.TrimSpace(command)
	var program string
	if strings.HasPrefix(command, `"`) {
		if end := strings.Index(command[1:], `"`); end >= 0 {
			program = command[1 : end+1]
		}
	} else if fields := strings.Fields(command); len(fields) > 0 {
		program = fields[0]
	}
	program = strings.ReplaceAll(program, `\`, "/")
	name := strings.TrimSuffix(strings.ToLower(filepath.Base(program)), ".exe")
	return name == startAtLoginProgram
}
