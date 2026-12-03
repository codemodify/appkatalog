//go:build !windows && !darwin

package main

import (
	"os"
	"path/filepath"
	"strings"
)

// removeStartAtLogin removes every freedesktop autostart entry that starts
// App Katalog's GUI (~/.config/autostart, $XDG_CONFIG_HOME's), whatever it
// is named and whatever folder its Exec names; the files removed.
func removeStartAtLogin(home string) []string {
	config := os.Getenv("XDG_CONFIG_HOME")
	if !filepath.IsAbs(config) {
		config = filepath.Join(home, ".config")
	}
	folders := []string{filepath.Join(config, "autostart")}
	if other := filepath.Join(home, ".config", "autostart"); other != folders[0] {
		folders = append(folders, other)
	}
	var removed []string
	for _, folder := range folders {
		files, _ := filepath.Glob(filepath.Join(folder, "*.desktop"))
		for _, file := range files {
			data, err := os.ReadFile(file)
			if err != nil {
				continue
			}
			for _, line := range strings.Split(string(data), "\n") {
				if exec, ok := strings.CutPrefix(strings.TrimSpace(line), "Exec="); ok && startsAppKatalog(exec) {
					if os.Remove(file) == nil {
						removed = append(removed, file)
					}
					break
				}
			}
		}
	}
	return removed
}
