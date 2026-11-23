package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"

	disk "goframework.io/vfs-source-disk"
)

// The main window's size (the owner, 2026-11-23): narrow, Toolbox-like at
// first (about 440x640, portrait), then the size the person resized it to,
// kept in appkatalog-gui-window.json beside the GUI's other files and
// never larger than 1366x768. desktop-web neither tells nor keeps a
// window's size, so the page reports its own (the bound windowSize call,
// the page's inner size: the window is frameless, its title bar the
// page's) and the next start opens at it.
const (
	defaultWidth, defaultHeight = 440, 640
	minWidth, minHeight         = 320, 400
	maxWidth, maxHeight         = 1366, 768
)

type windowSize struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

type windowSetting struct {
	places disk.Places
	lock   sync.Mutex
}

func (thisRef *windowSetting) file() string {
	return filepath.Join(thisRef.places.Config, "appkatalog-gui-window.json")
}

// size is the size to open at: the one kept, within bounds, else the
// default.
func (thisRef *windowSetting) size() windowSize {
	size := windowSize{defaultWidth, defaultHeight}
	if data, err := os.ReadFile(thisRef.file()); err == nil {
		var kept windowSize
		if json.Unmarshal(data, &kept) == nil && kept.Width > 0 && kept.Height > 0 {
			size = kept
		}
	}
	return clampSize(size)
}

// keep keeps a size the page reports (the person resized the window).
func (thisRef *windowSetting) keep(width, height int) error {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	data, err := json.Marshal(clampSize(windowSize{width, height}))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(thisRef.places.Config, 0o700); err != nil {
		return err
	}
	return os.WriteFile(thisRef.file(), data, 0o600)
}

func clampSize(size windowSize) windowSize {
	return windowSize{min(max(size.Width, minWidth), maxWidth), min(max(size.Height, minHeight), maxHeight)}
}
