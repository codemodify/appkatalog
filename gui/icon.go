package main

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"

	"github.com/codemodify/appkatalog/internal/brand"
	"github.com/codemodify/appkatalog/internal/icons"
	"github.com/codemodify/appkatalog/internal/trayicon"
)

// traySize is the one size desktop-web keeps a tray icon at: it decodes
// the file it is given and resamples it to 32 pixels (internal/icon's
// iconSize), and the tray (StatusNotifierItem's IconPixmap, Windows'
// notification area) gets that one raster. An icon drawn at exactly 32
// is taken as it is, with no resampling of desktop-web's.
const traySize = 32

// trayIcon writes the tray's and the window's icon, a branded edition's
// logo or appkatalog's mark, as a 32-pixel PNG into folder and returns
// its path.
func trayIcon(folder string) (string, error) {
	data, err := trayPNG()
	if err != nil {
		return "", err
	}
	return writeIcon(folder, data)
}

// trayPNG is the tray's icon at traySize: a branded edition's logo
// resampled once, here, else appkatalog's mark at the size nearest it,
// drawn from its vectors at build time (internal/trayicon). desktop-web
// keeps one tray raster at traySize and the tray's platform scales it to
// the size it shows at the monitor's DPI (R394's several sizes are not
// in this release), so traySize is the size asked for.
func trayPNG() ([]byte, error) {
	if logo := brand.Logo(); logo != nil { // a branded edition's logo
		if picture, err := png.Decode(bytes.NewReader(logo)); err == nil {
			if pngs, err := icons.Render(picture, []int{traySize}); err == nil {
				return pngs[traySize], nil
			}
		}
	}
	data, _ := trayicon.PNG(traySize)
	return data, nil
}

func writeIcon(folder string, data []byte) (string, error) {
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(folder, "appkatalog-gui.png")
	return path, os.WriteFile(path, data, 0o600)
}
