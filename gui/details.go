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
// 720x640, over the main window. One at a time: asked again while one is
// open, it is shown and its app replaced.
//
// Not yet (desktop-web has no option for it; asked of the framework): the
// window modal to the main one (owner, the main window disabled), placed
// over it, and its size remembered and bounded. Until then the main window
// stays usable and the window opens where the desktop puts new windows.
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
	address := Origin + "/?details=" + url.QueryEscape(id)
	name := "App Katalog"
	if title != "" {
		name = title + ", App Katalog"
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
	if err := made.Bind("open", func(ctx context.Context, id string) error { return openApp(ctx, thisRef.katalog, id) }); err != nil {
		made.Close()
		return err
	}
	if err := made.Bind("closeDetails", func() { made.Close() }); err != nil {
		made.Close()
		return err
	}
	thisRef.open = made
	made.Show()
	return nil
}
