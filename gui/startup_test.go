package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	entries "goframework.io/system-desktop-entries"
	disk "goframework.io/vfs-source-disk"
)

// TestStartupAnswerKept: the first start's question answered, then a
// restart (a new setting over the same folders): asked, not again, and the
// start at login (system-desktop-entries, here this system's: an autostart
// entry on Linux) follows the answer; one that cannot be made keeps the
// answer all the same, a "yes" with its error.
func TestStartupAnswerKept(t *testing.T) {
	for _, on := range []bool{false, true} {
		home := t.TempDir()
		places := disk.Places{Config: filepath.Join(home, "appkatalog")}
		desktop := entries.Desktop{Home: home, NoRefresh: true}
		first := &startupSetting{places: places, desktop: desktop}
		if first.state().Asked {
			t.Fatal("asked before the question")
		}
		if err := first.change(on); err != nil {
			t.Fatalf("%v: %v", on, err)
		}
		again := &startupSetting{places: places, desktop: desktop} // the next start
		state := again.state()
		if !state.Asked || state.On != on {
			t.Fatalf("%v: the answer at the next start: %+v", on, state)
		}
		if on {
			if err := again.change(false); err != nil {
				t.Fatal(err)
			}
			if state := again.state(); state.On || !state.Asked {
				t.Fatalf("turned off: %+v", state)
			}
		}
	}

	// A start at login that cannot be made (its folder is a file).
	home := t.TempDir()
	os.MkdirAll(filepath.Join(home, ".config"), 0o755)
	os.WriteFile(filepath.Join(home, ".config", "autostart"), nil, 0o644)
	places := disk.Places{Config: filepath.Join(home, "appkatalog")}
	failing := &startupSetting{places: places, desktop: entries.Desktop{Home: home, NoRefresh: true}}
	if err := failing.change(true); err == nil {
		t.Fatal("no error where the start at login cannot be made")
	}
	if state := failing.state(); !state.Asked || state.On {
		t.Fatalf("the failed yes kept as %+v, want asked and off", state)
	}
}

// The autostart entry the GUI wrote itself before R304 reads as on, and
// goes when the setting changes, system-desktop-entries' in its place.
func TestStartupLegacyEntryReplaced(t *testing.T) {
	home := t.TempDir()
	legacy := filepath.Join(home, ".config", "autostart", "appkatalog-gui.desktop")
	os.MkdirAll(filepath.Dir(legacy), 0o755)
	os.WriteFile(legacy, []byte("[Desktop Entry]\nType=Application\nName=App Katalog\nExec=\"/usr/bin/appkatalog-gui\" --start-to-tray\n"), 0o644)
	setting := &startupSetting{places: disk.Places{Config: filepath.Join(home, "appkatalog")}, desktop: entries.Desktop{Home: home, NoRefresh: true}}
	if !setting.state().On {
		t.Fatal("the earlier entry not read as on")
	}
	if err := setting.change(true); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(legacy)
	if err != nil || !strings.Contains(string(data), "X-Goframework-Desktop-Entry=true") || !strings.Contains(string(data), "--start-to-tray") {
		t.Fatalf("after the change: %q %v", data, err)
	}
	if err := setting.change(false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(legacy); err == nil || setting.state().On {
		t.Fatal("still on after turned off")
	}
}
