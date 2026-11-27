package main

import (
	"context"
	"io"
	"net/url"
	"sync"

	"github.com/codemodify/appkatalog/akapi"
	desktopweb "goframework.io/desktop-web"
)

// detailsWindow is an app's details as a window of its own (the owner,
// 2026-11-23): the page at /?details=<id> showing only the details, about
// 720x640 at first, then the size the person gave it (kept as "details",
// held to 480x400..1366x768), in the main window's middle, modal to it
// (desktop-web R400: owned by it, the main window disabled while it is
// open), frameless with the page's own title bar as the main window
// (R401). One at a time.
type detailsWindow struct {
	session desktopweb.EmbeddedSession
	dial    func(ctx context.Context) (io.ReadWriteCloser, error)
	katalog func() akapi.Katalog

	lock sync.Mutex
	open desktopweb.Window
}

// show opens the details of id (title its window's), or shows the one open
// with id's details.
func (thisRef *detailsWindow) show(id, title string) error {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	// &frameless=1: the page draws the window's title bar (web/src/titlebar.ts)
	address := Origin + "/?details=" + url.QueryEscape(id) + "&frameless=1"
	// the page's title ("App Katalog - <app> - <publisher>", words.ts
	// detailsTitle), which the page sets again once drawn
	name := "App Katalog"
	if title != "" {
		name = title
	}
	if thisRef.open != nil {
		thisRef.open.SetTitle(name)
		thisRef.open.Navigate(address)
		thisRef.open.Show()
		return nil
	}
	var made desktopweb.Window
	made, err := thisRef.session.NewWindow(desktopweb.WindowOptions{
		Title: name, Width: 720, Height: 640, URL: address, Hidden: true,
		Owner: thisRef.session.Window(), Modal: true, CenterOnOwner: true, RememberAs: "details",
		MinWidth: 480, MinHeight: 400, MaxWidth: 1366, MaxHeight: 768,
		// as the main window: frameless, its title bar the page's (R401)
		Border: desktopweb.BorderFrameless, PageTitleBar: true,
		OnClosed: func() {
			thisRef.lock.Lock()
			if thisRef.open == made {
				thisRef.open = nil
			}
			thisRef.lock.Unlock()
		},
	})
	if err != nil {
		return err
	}
	// the page reaches the daemon and opens apps as the main window's does;
	// closeDetails closes it (Escape, its close)
	if err := made.Relay("daemon", thisRef.dial); err != nil {
		made.Close()
		return err
	}
	if err := made.Bind("open", func(ctx context.Context, id, kind string) error { return openApp(ctx, thisRef.katalog, id, kind) }); err != nil {
		made.Close()
		return err
	}
	// closing forgets the window at once: the next show makes a new one
	// rather than showing one that is going (OnClosed comes later)
	if err := made.Bind("closeDetails", func() {
		thisRef.lock.Lock()
		if thisRef.open == made {
			thisRef.open = nil
		}
		thisRef.lock.Unlock()
		made.Close()
	}); err != nil {
		made.Close()
		return err
	}
	thisRef.open = made
	made.Show()
	return nil
}
