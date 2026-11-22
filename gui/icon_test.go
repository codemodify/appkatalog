package main

import (
	"bytes"
	"image"
	"image/png"
	"testing"

	desktopweb "goframework.io/desktop-web"
)

// TestTrayIconSharp: the tray's icon is 32 pixels, and desktop-web takes
// it as it is (no resampling, no light tile around it: its
// NormalizeTrayIconPNG gives the same pixels back), the box's edges on
// pixel edges.
func TestTrayIconSharp(t *testing.T) {
	data, err := trayPNG()
	if err != nil {
		t.Fatal(err)
	}
	mine := decode(t, data)
	if mine.Bounds().Dx() != traySize || mine.Bounds().Dy() != traySize {
		t.Fatalf("the icon is %v, not %d pixels", mine.Bounds(), traySize)
	}
	normalized, err := desktopweb.NormalizeTrayIconPNG(data)
	if err != nil {
		t.Fatal(err)
	}
	theirs := decode(t, normalized)
	if theirs.Bounds() != mine.Bounds() {
		t.Fatalf("desktop-web made it %v", theirs.Bounds())
	}
	for y := range traySize {
		for x := range traySize {
			r1, g1, b1, a1 := mine.At(x, y).RGBA()
			r2, g2, b2, a2 := theirs.At(x, y).RGBA()
			if r1>>8 != r2>>8 || g1>>8 != g2>>8 || b1>>8 != b2>>8 || a1>>8 != a2>>8 {
				t.Fatalf("desktop-web changed the pixel at %d,%d: %v -> %v (a tile or a resample)", x, y, mine.At(x, y), theirs.At(x, y))
			}
		}
	}
	// the box's left edge and its top edge fall on pixel edges: opaque
	// on one side, clear on the other
	opaque := func(x, y int) bool { _, _, _, a := mine.At(x, y).RGBA(); return a>>8 == 255 }
	clear := func(x, y int) bool { _, _, _, a := mine.At(x, y).RGBA(); return a>>8 == 0 }
	if !opaque(1, 20) || !clear(0, 20) || !opaque(30, 20) || !clear(31, 20) || !clear(8, 7) || !opaque(8, 8) {
		t.Error("the box's edges are not on pixel edges")
	}
}

func decode(t *testing.T, data []byte) image.Image {
	t.Helper()
	picture, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return picture
}
