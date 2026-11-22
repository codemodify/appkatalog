package main

import (
	"sync"
	"testing"
	"time"

	"github.com/codemodify/appkatalog/akapi"
	desktopweb "goframework.io/desktop-web"
)

// fakeSession records the tray and the notifications (the rest of
// desktop-web's session is not used by notices).
type fakeSession struct {
	desktopweb.EmbeddedSession
	lock    sync.Mutex
	menu    []desktopweb.TrayItem
	tip     string
	badge   int
	notices []desktopweb.Notification
}

func (thisRef *fakeSession) SetTrayMenu(items []desktopweb.TrayItem) error {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	thisRef.menu = items
	return nil
}
func (thisRef *fakeSession) SetTrayTooltip(text string) error {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	thisRef.tip = text
	return nil
}
func (thisRef *fakeSession) SetTrayBadge(count int) error {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	thisRef.badge = count
	return nil
}
func (thisRef *fakeSession) Notify(n desktopweb.Notification) error {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	thisRef.notices = append(thisRef.notices, n)
	return nil
}
func (thisRef *fakeSession) titles() []string {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	var titles []string
	for _, n := range thisRef.notices {
		titles = append(titles, n.Title)
	}
	return titles
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("not within 5 s: %s", what)
}

// The tray (spec 6.7, goframework R308): Open, Update all (N), Quit, the
// count on the icon; the notifications of what changed, not of what was.
func TestTrayAndNotifications(t *testing.T) {
	session := &fakeSession{}
	tell := &notices{}
	updated := make(chan bool, 1)
	tell.updateAll = func() { updated <- true }
	tell.catalogue(akapi.CatalogueState{Updates: 1})
	tell.jobs(akapi.JobsState{Jobs: []akapi.Job{{ID: "old", App: "example.com/x", Kind: "update", Phase: akapi.PhaseFailed}}})
	tell.start(session)
	if len(session.menu) != 4 || session.menu[1].Text != "Update all (1)" || session.menu[1].Disabled || session.badge != 1 || session.tip != "App Katalog: 1 update" {
		t.Fatalf("the tray: %+v %q %d", session.menu, session.tip, session.badge)
	}
	session.menu[1].OnClick()
	if !<-updated {
		t.Fatal("Update all")
	}
	tell.catalogue(akapi.CatalogueState{Updates: 3, Problems: []akapi.Problem{{Kind: "key-changed", Subject: "example.com", Text: "changed"}}})
	waitFor(t, "two notices", func() bool { return len(session.titles()) == 2 })
	if titles := session.titles(); titles[0] != "3 updates available" && titles[1] != "3 updates available" {
		t.Fatalf("the notices: %v", titles)
	}
	if session.badge != 3 || session.menu[1].Text != "Update all (3)" {
		t.Fatalf("the tray after: %+v %d", session.menu, session.badge)
	}
	tell.jobs(akapi.JobsState{Jobs: []akapi.Job{
		{ID: "old", App: "example.com/x", Kind: "update", Phase: akapi.PhaseFailed},
		{ID: "u", App: "example.com/x", Version: "2.0", Kind: "update", Phase: akapi.PhaseDone},
		{ID: "i", App: "example.com/y", Kind: "install", Phase: akapi.PhaseDone},
		{ID: "f", App: "example.com/z", Kind: "install", Phase: akapi.PhaseFailed, Error: "no"},
	}})
	waitFor(t, "four notices", func() bool { return len(session.titles()) == 4 })
	time.Sleep(50 * time.Millisecond)
	if len(session.titles()) != 4 {
		t.Fatalf("an install the person started, or an old job, was announced: %v", session.titles())
	}
	tell.catalogue(akapi.CatalogueState{Updates: 0})
	if session.badge != 0 || !session.menu[1].Disabled || session.menu[1].Text != "Update all" {
		t.Fatalf("no updates: %+v %d", session.menu, session.badge)
	}
}
