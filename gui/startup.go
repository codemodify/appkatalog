package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	entries "goframework.io/system-desktop-entries"
	disk "goframework.io/vfs-source-disk"
)

// startupSetting is Settings' Startup and the first start's question
// (spec 6.5, 6.7: start in the tray at login, asked first): appkatalog-gui
// --start-to-tray started at login by goframework's system-desktop-entries
// (R304: an autostart entry on Linux and the BSDs, the Run key's value on
// Windows, a LaunchAgent on macOS); the answer kept in gui.json beside the
// GUI's other files, so the question is asked once.
type startupSetting struct {
	places disk.Places
	// desktop is whose start at login; the zero value is this user's
	// (tests give a home of their own)
	desktop entries.Desktop
}

type startupState struct {
	On    bool `json:"on"`
	Asked bool `json:"asked"`
}

// startupID names the start at login (autostart/appkatalog-gui.desktop,
// the Run value, the LaunchAgent's label): not the menu entry's name, which
// is the package's.
const startupID = "appkatalog-gui"

func (thisRef *startupSetting) answerFile() string {
	return filepath.Join(thisRef.places.Config, "appkatalog-gui.json")
}

// legacy is the autostart entry the GUI wrote itself before R304 (Linux and
// the BSDs, without system-desktop-entries' marker, so not its), taken
// away when the setting changes; "" where there was none.
func (thisRef *startupSetting) legacy() string {
	config := os.Getenv("XDG_CONFIG_HOME")
	if home := thisRef.desktop.Home; home != "" || !filepath.IsAbs(config) {
		if home == "" {
			home, _ = os.UserHomeDir()
		}
		config = filepath.Join(home, ".config")
	}
	path := filepath.Join(config, "autostart", startupID+".desktop")
	data, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(data), "X-Goframework-Desktop-Entry") || !strings.Contains(string(data), "--start-to-tray") {
		return ""
	}
	return path
}

func (thisRef *startupSetting) state() startupState {
	var state startupState
	if data, err := os.ReadFile(thisRef.answerFile()); err == nil {
		json.Unmarshal(data, &state)
	}
	on, err := thisRef.desktop.AutostartEnabled(startupID)
	state.On = err == nil && on || thisRef.legacy() != ""
	return state
}

// change turns the start at login on or off and keeps the answer, always:
// a "yes" whose start at login could not be made is kept as asked (not
// on) with the error, so the question is never asked again at the next
// start.
func (thisRef *startupSetting) change(on bool) error {
	if path := thisRef.legacy(); path != "" {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	var err error
	if on {
		var exe string
		if exe, err = os.Executable(); err == nil {
			err = thisRef.desktop.EnableAutostart(entries.Entry{
				ID: startupID, Title: entries.Text{"": "App Katalog"}, Comment: entries.Text{"": "Apps from signed registries, in the tray"},
				Exec: exe, Autostart: &entries.Autostart{Args: []string{"--start-to-tray"}},
			})
		}
	} else {
		err = thisRef.desktop.DisableAutostart(startupID)
	}
	if err != nil {
		return errors.Join(err, thisRef.keep(startupState{Asked: true}))
	}
	return thisRef.keep(startupState{On: on, Asked: true})
}

// keep writes the answer to gui.json.
func (thisRef *startupSetting) keep(state startupState) error {
	data, _ := json.Marshal(state)
	if err := os.MkdirAll(thisRef.places.Config, 0o700); err != nil {
		return err
	}
	return os.WriteFile(thisRef.answerFile(), data, 0o600)
}
