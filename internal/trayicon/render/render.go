// Package render draws appkatalog's tray mark from its vectors
// (graphics-svg). Only the generator (trayicon/gen, run by go generate)
// and the tests import it: the programs embed the PNGs it wrote, so
// graphics-svg is never linked into them.
package render

import (
	"bytes"
	"fmt"
	"image/png"

	paint2d "goframework.io/graphics-paint2d"
	svg "goframework.io/graphics-svg"
)

// Mark is appkatalog's mark (pagesrv.Favicon: a blue box with a white
// down arrow) drawn again on a 32-pixel grid for the tray: every edge on
// a pixel's edge, so it stays sharp at 32 and as little blurred as a
// tray's own scaling allows. It covers more than 60% of the square and is
// mostly mid-tone, so desktop-web does not put it on a light square of
// its own and shrink it (compositeForTray: an icon under 60% visible was
// drawn at 24 pixels inside a grey 32-pixel tile, which the tray then
// scaled again: the blur the owner saw, 2026-11-22).
const Mark = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32">` +
	`<rect x="1" y="8" width="30" height="23" rx="4" fill="#2f6fd0"/>` +
	`<rect x="1" y="12" width="30" height="2" fill="#1f4f9a"/>` +
	`<rect x="14" y="1" width="4" height="15" fill="#ffffff"/>` +
	`<path d="M8 13h16l-8 8z" fill="#ffffff"/>` +
	`</svg>`

// PNG draws Mark into a size-pixel square PNG.
func PNG(size int) ([]byte, error) { return Draw(Mark, size) }

// Draw draws an SVG drawing into a size-pixel square PNG.
func Draw(drawing string, size int) ([]byte, error) {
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
