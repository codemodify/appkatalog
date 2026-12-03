package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestStartsAppKatalog(t *testing.T) {
	for command, want := range map[string]bool{
		"/home/a/.appkatalog/bin/appkatalog-gui --start-to-tray":                  true,
		"/opt/old/appkatalog-gui":                                                 true,
		`"C:\Users\A B\AppData\Local\Programs\App Katalog\appkatalog-gui.exe" -x`: true,
		"appkatalog-gui":                    true,
		"/usr/bin/appkatalog --start":       false,
		"/usr/bin/other-gui appkatalog-gui": false,
		"":                                  false,
	} {
		if got := startsAppKatalog(command); got != want {
			t.Errorf("startsAppKatalog(%q) = %v, want %v", command, got, want)
		}
	}
}

// TestRemoveStartAtLogin: every autostart entry starting App Katalog's GUI
// goes, an older build's without the framework's marker too; another
// program's stays.
func TestRemoveStartAtLogin(t *testing.T) {
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		t.Skip("freedesktop's autostart")
	}
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", "")
	folder := filepath.Join(home, ".config", "autostart")
	os.MkdirAll(folder, 0o755)
	write := func(name, exec string) string {
		path := filepath.Join(folder, name)
		os.WriteFile(path, []byte("[Desktop Entry]\nType=Application\nName=x\nExec="+exec+"\n"), 0o644)
		return path
	}
	old := write("appkatalog-gui.desktop", "/old/build/appkatalog-gui")
	renamed := write("App Katalog.desktop", "/home/x/.appkatalog/bin/appkatalog-gui --start-to-tray")
	other := write("other.desktop", "/usr/bin/other")
	if removed := removeStartAtLogin(home); len(removed) != 2 {
		t.Fatalf("removed %v, want the two of App Katalog", removed)
	}
	for _, path := range []string{old, renamed} {
		if _, err := os.Stat(path); err == nil {
			t.Errorf("%s stayed", path)
		}
	}
	if _, err := os.Stat(other); err != nil {
		t.Errorf("another program's entry went: %v", err)
	}
}
