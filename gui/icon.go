package main

import (
	"bytes"
	"fmt"
	"image/png"
	"os"
	"path/filepath"

	"github.com/codemodify/appkatalog/internal/brand"
	"github.com/codemodify/appkatalog/internal/icons"
	paint2d "goframework.io/graphics-paint2d"
	svg "goframework.io/graphics-svg"
)

// traySize is the one size desktop-web keeps a tray icon at: it decodes
// the file it is given and resamples it to 32 pixels (internal/icon's
// iconSize), and the tray (StatusNotifierItem's IconPixmap, Windows'
// notification area) gets that one raster. An icon drawn at exactly 32
// is taken as it is, with no resampling of desktop-web's.
const traySize = 32

// trayMark is appkatalog's mark (pagesrv.Favicon: a blue box with a
// white down arrow) drawn again on a 32-pixel grid for the tray: every
// edge on a pixel's edge, so it stays sharp at 32 and as little blurred
// as a tray's own scaling allows. It covers more than 60% of the square
// and is mostly mid-tone, so desktop-web does not put it on a light
// square of its own and shrink it (compositeForTray: an icon under 60%
// visible was drawn at 24 pixels inside a grey 32-pixel tile, which the
// tray then scaled again: the blur the owner saw, 2026-11-22).
const trayMark = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32">` +
	`<rect x="1" y="8" width="30" height="23" rx="4" fill="#2f6fd0"/>` +
	`<rect x="1" y="12" width="30" height="2" fill="#1f4f9a"/>` +
	`<rect x="14" y="1" width="4" height="15" fill="#ffffff"/>` +
	`<path d="M8 13h16l-8 8z" fill="#ffffff"/>` +
	`</svg>`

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
// resampled once, here, else trayMark drawn from its vectors.
func trayPNG() ([]byte, error) {
	if logo := brand.Logo(); logo != nil { // a branded edition's logo
		if picture, err := png.Decode(bytes.NewReader(logo)); err == nil {
			if pngs, err := icons.Render(picture, []int{traySize}); err == nil {
				return pngs[traySize], nil
			}
		}
	}
	return drawSVG(trayMark, traySize)
}

// drawSVG draws an SVG drawing into a size-pixel square PNG.
func drawSVG(drawing string, size int) ([]byte, error) {
	parsed, err := svg.Parse([]byte(drawing))
	if err != nil {
		return nil, err
	}
	w, h := parsed.Size()
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("the drawing has no size")
	}
	canvas := paint2d.NewImage(size, size)
	parsed.Draw(paint2d.NewContext(canvas), paint2d.XYWH(0, 0, w, h), paint2d.XYWH(0, 0, float32(size), float32(size)))
	canvas.Touch()
	var out bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&out, canvas); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func writeIcon(folder string, data []byte) (string, error) {
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(folder, "appkatalog-gui.png")
	return path, os.WriteFile(path, data, 0o600)
}
