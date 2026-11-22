package main

import (
	"fmt"
	"sync"

	"github.com/codemodify/appkatalog/akapi"
	desktopweb "goframework.io/desktop-web"
)

// notices turns the daemon's states into the tray (spec 6.7: Open,
// Update all (N), Quit; the count drawn on the icon, goframework R308) and
// desktop notifications:
// updates available (when their number grows), an update installed, a
// job failed, a publisher's key changed, a version marked dangerous. Each
// opens the window, at the app where there is one (the page's
// "appkatalog.open" event).
type notices struct {
	mutex    sync.Mutex
	session  desktopweb.EmbeddedSession
	updates  int
	ended    map[string]bool
	problems map[string]bool
	primed   bool // the first states are what was, not news
	// updateAll asks the daemon to update every app (the tray's Update
	// all).
	updateAll func()
}

func (thisRef *notices) start(session desktopweb.EmbeddedSession) {
	thisRef.mutex.Lock()
	defer thisRef.mutex.Unlock()
	thisRef.session = session
	thisRef.tray()
}

// tray sets the tray's menu, tooltip and badge for the updates waiting;
// under the lock.
func (thisRef *notices) tray() {
	session := thisRef.session
	if session == nil {
		return
	}
	count := thisRef.updates
	updateAll := "Update all"
	tip := "App Katalog"
	if count > 0 {
		updateAll = fmt.Sprintf("Update all (%d)", count)
		tip = fmt.Sprintf("App Katalog: %d update", count)
		if count > 1 {
			tip += "s"
		}
	}
	session.SetTrayMenu([]desktopweb.TrayItem{
		{Text: "Open", OnClick: func() { session.Dispatch(func() { session.Window().Show() }) }},
		{Text: updateAll, Disabled: count == 0, OnClick: func() {
			if thisRef.updateAll != nil {
				thisRef.updateAll()
			}
		}},
		{Separator: true},
		{Text: "Quit", OnClick: session.Terminate},
	})
	session.SetTrayTooltip(tip)
	session.SetTrayBadge(count)
}

func (thisRef *notices) notify(id, title, body, app string) {
	session := thisRef.session
	if session == nil {
		return
	}
	go session.Notify(desktopweb.Notification{ID: id, Title: title, Body: body, OnClick: func() {
		session.Dispatch(func() {
			session.Window().Show()
			if app != "" {
				session.Emit("appkatalog.open", app)
			}
		})
	}})
}

func (thisRef *notices) catalogue(state akapi.CatalogueState) {
	thisRef.mutex.Lock()
	defer thisRef.mutex.Unlock()
	if thisRef.problems == nil {
		thisRef.problems = map[string]bool{}
	}
	if state.Updates > thisRef.updates && thisRef.primed {
		text := "1 update available"
		if state.Updates > 1 {
			text = fmt.Sprintf("%d updates available", state.Updates)
		}
		thisRef.notify("updates", text, "Open appkatalog to update.", "")
	}
	changed := thisRef.updates != state.Updates || !thisRef.primed
	thisRef.updates = state.Updates
	if changed {
		thisRef.tray()
	}
	for _, problem := range state.Problems {
		key := problem.Kind + " " + problem.Subject
		if thisRef.problems[key] || problem.Kind == "registry" {
			continue
		}
		thisRef.problems[key] = true
		title := map[string]string{"key-changed": "A publisher's key changed", "revoked": "A version you have was marked dangerous"}[problem.Kind]
		app := ""
		if problem.Kind == "revoked" {
			app = problem.Subject
		}
		thisRef.notify(key, title, problem.Text, app)
	}
	thisRef.primed = true
}

func (thisRef *notices) jobs(state akapi.JobsState) {
	thisRef.mutex.Lock()
	defer thisRef.mutex.Unlock()
	if thisRef.ended == nil {
		thisRef.ended = map[string]bool{}
	}
	first := len(thisRef.ended) == 0 && !thisRef.primed
	for _, job := range state.Jobs {
		if !job.Over() || thisRef.ended[job.ID] {
			continue
		}
		thisRef.ended[job.ID] = true
		if first || job.Nothing {
			continue
		}
		switch {
		case job.Phase == akapi.PhaseFailed:
			what := map[string]string{"install": "Install", "update": "Update", "remove": "Removal"}[job.Kind]
			thisRef.notify("job "+job.ID, fmt.Sprintf("%s of %s failed", what, job.App), job.Error, job.App)
		case job.Phase == akapi.PhaseDone && job.Kind == "update":
			thisRef.notify("job "+job.ID, fmt.Sprintf("%s %s installed", job.App, job.Version), "", job.App)
		}
	}
}
