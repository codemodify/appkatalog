// Package trayicon is appkatalog's tray mark as PNGs drawn once, at build
// time (go generate: gen draws render.Mark with graphics-svg), and
// embedded, so the GUI carries a few kilobytes of pictures instead of an
// SVG renderer (about 1.2 MB, the owner's decision, 2026-11-28).
package trayicon

//go:generate go run ./gen png

import (
	"embed"
	"fmt"
)

// Sizes are the sizes the mark is kept at: the tray sizes of the
// desktops at their usual scales (16 to 64 pixels), ascending.
var Sizes = []int{16, 20, 22, 24, 32, 40, 48, 64}

//go:embed png/*.png
var files embed.FS

// Name is the file name of the mark at size pixels.
func Name(size int) string { return fmt.Sprintf("tray-%d.png", size) }

// Nearest is the kept size nearest to size: the smallest one at least as
// large, else the largest (a picture scaled down blurs less than one
// scaled up).
func Nearest(size int) int {
	for _, kept := range Sizes {
		if kept >= size {
			return kept
		}
	}
	return Sizes[len(Sizes)-1]
}

// PNG is the mark at the kept size nearest to size (Nearest), and that
// size.
func PNG(size int) ([]byte, int) {
	kept := Nearest(size)
	data, err := files.ReadFile("png/" + Name(kept))
	if err != nil {
		panic("trayicon: " + err.Error()) // embedded: go generate was not run
	}
	return data, kept
}
