package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	disk "goframework.io/vfs-source-disk"
)

// startupSetting is Settings' Startup and the first start's question
// (spec 6.5, 6.7: start in the tray at login, asked first): an XDG
// autostart entry running appkatalog-gui --start-to-tray on Linux and the
// BSDs (the workaround of goframework R304, which brings the Windows Run
// key and macOS's LaunchAgent); the answer kept in gui.json beside the
// GUI's other files, so the question is asked once.
type startupSetting struct {
	places disk.Places
	// goos is the system the entry is for; "" is this one (tests set it)
	goos string
}

type startupState struct {
	On    bool `json:"on"`
	Asked bool `json:"asked"`
}

func (thisRef *startupSetting) answerFile() string {
	return filepath.Join(thisRef.places.Config, "appkatalog-gui.json")
}

func (thisRef *startupSetting) entry() (string, error) {
	goos := thisRef.goos
	if goos == "" {
		goos = runtime.GOOS
	}
	switch goos {
	case "linux", "freebsd", "openbsd", "netbsd":
	default:
		return "", errors.New("starting at login is not built for this system yet (goframework R304)")
	}
	config := os.Getenv("XDG_CONFIG_HOME")
	if !filepath.IsAbs(config) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		config = filepath.Join(home, ".config")
	}
	return filepath.Join(config, "autostart", "appkatalog-gui.desktop"), nil
}

func (thisRef *startupSetting) state() startupState {
	var state startupState
	if data, err := os.ReadFile(thisRef.answerFile()); err == nil {
		json.Unmarshal(data, &state)
	}
	if entry, err := thisRef.entry(); err == nil {
		_, err := os.Stat(entry)
		state.On = err == nil
	}
	return state
}

// change writes or removes the autostart entry and keeps the answer,
// always: where no entry can be made (Windows and macOS until goframework
// R304) a "no" is kept as any other, and a "yes" is kept as asked (not on)
// with the error, so the question is never asked again at the next start
// (it came back at each start on Windows, where the answer was dropped
// with the entry's error).
func (thisRef *startupSetting) change(on bool) error {
	entry, err := thisRef.entry()
	if err != nil {
		if on {
			return errors.Join(err, thisRef.keep(startupState{Asked: true}))
		}
		return thisRef.keep(startupState{Asked: true})
	}
	if on {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		quoted := `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "`", "\\`", "$", `\$`).Replace(exe) + `"`
		text := fmt.Sprintf("[Desktop Entry]\nType=Application\nName=App Katalog\nComment=Apps from signed registries, in the tray\nExec=%s --start-to-tray\nIcon=appkatalog\nTerminal=false\nX-GNOME-Autostart-enabled=true\n", quoted)
		if err := os.MkdirAll(filepath.Dir(entry), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(entry, []byte(text), 0o644); err != nil {
			return err
		}
	} else if err := os.Remove(entry); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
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
