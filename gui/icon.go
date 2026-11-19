package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"

	"github.com/codemodify/appkatalog/internal/brand"
	"github.com/codemodify/appkatalog/internal/icons"
)

// trayIcon writes a branded edition's logo, or appkatalog's mark (a blue box with a white down arrow)
// as a 64-pixel PNG into folder and returns its path: the tray's and the
// window's icon.
func trayIcon(folder string) (string, error) {
	if logo := brand.Logo(); logo != nil { // a branded edition's logo
		if picture, err := png.Decode(bytes.NewReader(logo)); err == nil {
			if pngs, err := icons.Render(picture, []int{64}); err == nil {
				return writeIcon(folder, pngs[64])
			}
		}
	}
	const size = 64
	picture := image.NewNRGBA(image.Rect(0, 0, size, size))
	blue, dark, white := color.NRGBA{47, 111, 208, 255}, color.NRGBA{31, 79, 154, 255}, color.NRGBA{255, 255, 255, 255}
	for y := 18; y < 60; y++ {
		for x := 6; x < 58; x++ {
			if (x < 12 || x > 51) && (y < 24 || y > 53) { // rounded corners, roughly
				continue
			}
			picture.SetNRGBA(x, y, blue)
		}
	}
	for x := 6; x < 58; x++ {
		picture.SetNRGBA(x, 26, dark)
		picture.SetNRGBA(x, 27, dark)
	}
	for y := 4; y < 38; y++ { // the arrow's stem
		for x := 29; x < 35; x++ {
			picture.SetNRGBA(x, y, white)
		}
	}
	for i := 0; i < 12; i++ { // its head
		for x := 32 - 12 + i; x < 32+12-i; x++ {
			picture.SetNRGBA(x, 28+i, white)
		}
	}
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, picture); err != nil {
		return "", err
	}
	return writeIcon(folder, encoded.Bytes())
}

func writeIcon(folder string, data []byte) (string, error) {
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(folder, "appkatalog-gui.png")
	return path, os.WriteFile(path, data, 0o600)
}
