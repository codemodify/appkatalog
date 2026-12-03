//go:build darwin

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
)

// programArguments is a LaunchAgent's first program argument (or Program).
var programArguments = regexp.MustCompile(`(?s)<key>(?:ProgramArguments</key>\s*<array>\s*|Program</key>\s*)<string>([^<]*)</string>`)

// removeStartAtLogin removes every LaunchAgent of this user that starts App
// Katalog's GUI (~/Library/LaunchAgents), whatever its label and whatever
// folder it names, after taking it out of launchd; the files removed.
func removeStartAtLogin(home string) []string {
	files, _ := filepath.Glob(filepath.Join(home, "Library", "LaunchAgents", "*.plist"))
	var removed []string
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		found := programArguments.FindSubmatch(data)
		if found == nil || !startsAppKatalog(`"`+string(found[1])+`"`) {
			continue
		}
		exec.Command("launchctl", "bootout", fmt.Sprintf("gui/%d", os.Getuid()), file).Run() // not loaded: nothing to do
		if os.Remove(file) == nil {
			removed = append(removed, file)
		}
	}
	return removed
}

// forgetStartAtLogin: nothing generated from the entries here.
func forgetStartAtLogin() {}
