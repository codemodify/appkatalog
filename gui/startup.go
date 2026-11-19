package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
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
}

type startupState struct {
	On    bool `json:"on"`
	Asked bool `json:"asked"`
}

func (thisRef *startupSetting) answerFile() string {
	return filepath.Join(thisRef.places.Config, "appkatalog-gui.json")
}

func (thisRef *startupSetting) entry() (string, error) {
	switch runtime.GOOS {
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

func (thisRef *startupSetting) get(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(thisRef.state())
}

func (thisRef *startupSetting) set(w http.ResponseWriter, r *http.Request) {
	var asked startupState
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&asked); err != nil {
		http.Error(w, "{on}", http.StatusBadRequest)
		return
	}
	err := thisRef.change(asked.On)
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	json.NewEncoder(w).Encode(thisRef.state())
}

// change writes or removes the autostart entry and keeps the answer.
func (thisRef *startupSetting) change(on bool) error {
	entry, err := thisRef.entry()
	if err != nil {
		return err
	}
	if on {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		quoted := `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "`", "\\`", "$", `\$`).Replace(exe) + `"`
		text := fmt.Sprintf("[Desktop Entry]\nType=Application\nName=appkatalog\nComment=Apps from signed registries, in the tray\nExec=%s --start-to-tray\nIcon=appkatalog\nTerminal=false\nX-GNOME-Autostart-enabled=true\n", quoted)
		if err := os.MkdirAll(filepath.Dir(entry), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(entry, []byte(text), 0o644); err != nil {
			return err
		}
	} else if err := os.Remove(entry); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	data, _ := json.Marshal(startupState{On: on, Asked: true})
	if err := os.MkdirAll(thisRef.places.Config, 0o700); err != nil {
		return err
	}
	return os.WriteFile(thisRef.answerFile(), data, 0o600)
}
