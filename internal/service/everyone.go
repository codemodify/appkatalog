package service

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/codemodify/appkatalog/akapi"
)

// Apps installed for everyone (the owner, 2026-11-19): the system daemon
// keeps state/everyone.json (0644) beside its own installed.json (the
// daemon's alone): what every user's daemon shows, read-only, marked
// "system" ("Installed for everyone"); only an administrator changes them
// (appkatalog --system).

// EveryoneFile is the system daemon's list for its users.
const EveryoneFile = "everyone.json"

// everyoneState is everyone.json.
type everyoneState struct {
	Apps []EveryoneApp `json:"apps"`
}

// EveryoneApp is an app installed for everyone, as its users see it.
type EveryoneApp struct {
	ID        string          `json:"id"`
	Active    string          `json:"active"`
	Installed []string        `json:"installed"`
	Command   string          `json:"command,omitempty"`
	Menu      bool            `json:"menu,omitempty"`
	UIs       []akapi.UI      `json:"uis,omitempty"`
	App       json.RawMessage `json:"app,omitempty"`
}

// writeEveryone writes everyone.json; the system daemon's, under the lock.
func (thisRef *Service) writeEveryone() {
	if !thisRef.options.System {
		return
	}
	state := everyoneState{Apps: []EveryoneApp{}}
	ids := make([]string, 0, len(thisRef.installed.Apps))
	for id := range thisRef.installed.Apps {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		app := thisRef.installed.Apps[id]
		made := EveryoneApp{ID: id, Active: app.Active, Installed: installedVersions(app), App: app.App}
		if active, ok := app.Versions[app.Active]; ok {
			main := releaseOf(active).MainCommand()
			made.Command, made.Menu, made.UIs = main.Name, main.Menu != nil, uisOf(releaseOf(active))
		}
		state.Apps = append(state.Apps, made)
	}
	data, err := json.MarshalIndent(state, "", "\t")
	if err == nil {
		err = writeFile(filepath.Join(thisRef.layout.State(), EveryoneFile), append(data, '\n'), 0o644)
	}
	if err != nil {
		thisRef.options.Log("warning", "the list of apps installed for everyone: "+err.Error())
	}
}

// SystemApps is the reader of the machine's apps installed for everyone a
// user's daemon gets: the system daemon's everyone.json, read again when
// it changes.
func SystemApps(path string) func() map[string]EveryoneApp {
	var lock sync.Mutex
	var read time.Time
	var size int64
	kept := map[string]EveryoneApp{}
	return func() map[string]EveryoneApp {
		info, err := os.Stat(path)
		if err != nil {
			return nil
		}
		lock.Lock()
		defer lock.Unlock()
		if info.ModTime().Equal(read) && info.Size() == size {
			return kept
		}
		read, size, kept = info.ModTime(), info.Size(), map[string]EveryoneApp{}
		data, err := os.ReadFile(path)
		if err != nil {
			return kept
		}
		var state everyoneState
		if json.Unmarshal(data, &state) == nil {
			for _, app := range state.Apps {
				kept[app.ID] = app
			}
		}
		return kept
	}
}

// systemApps are the machine's apps installed for everyone, nil in the
// system daemon or without the reader; under the lock or not.
func (thisRef *Service) systemApps() map[string]EveryoneApp {
	if thisRef.options.System || thisRef.options.SystemApps == nil {
		return nil
	}
	return thisRef.options.SystemApps()
}

// forEveryoneOnly says why the person cannot change an app: installed for
// everyone and not by them; "" otherwise. Under the lock.
func (thisRef *Service) forEveryoneOnly(id string) string {
	if _, mine := thisRef.installed.Apps[id]; mine {
		return ""
	}
	if _, ok := thisRef.systemApps()[id]; ok {
		return id + " is installed for everyone: only an administrator changes it (appkatalog --system)"
	}
	return ""
}

// everyoneRow fills a row with the app installed for everyone.
func everyoneRow(row *akapi.Row, app EveryoneApp) {
	row.Installed, row.Active, row.Command, row.Menu, row.UIs = app.Installed, app.Active, app.Command, app.Menu, app.UIs
	row.Update, row.Asks, row.Needs = false, nil, nil
	row.Marks = append(row.Marks, "system")
}
