package trayicon_test

import (
	"bytes"
	"image"
	"image/png"
	"testing"

	"github.com/codemodify/appkatalog/internal/trayicon"
	"github.com/codemodify/appkatalog/internal/trayicon/render"
)

// TestEmbeddedMatchesTheVectors: every embedded PNG is the mark drawn
// from its SVG at that size, pixel for pixel (go generate was run after
// the last change to render.Mark or to the renderer).
func TestEmbeddedMatchesTheVectors(t *testing.T) {
	for _, size := range trayicon.Sizes {
		embedded, kept := trayicon.PNG(size)
		if kept != size {
			t.Fatalf("%d px: got the %d px file", size, kept)
		}
		drawn, err := render.PNG(size)
		if err != nil {
			t.Fatal(err)
		}
		a, b := decode(t, embedded), decode(t, drawn)
		if a.Bounds() != image.Rect(0, 0, size, size) || b.Bounds() != a.Bounds() {
			t.Fatalf("%d px: embedded %v, drawn %v", size, a.Bounds(), b.Bounds())
		}
		for y := range size {
			for x := range size {
				r1, g1, b1, a1 := a.At(x, y).RGBA()
				r2, g2, b2, a2 := b.At(x, y).RGBA()
				if r1 != r2 || g1 != g2 || b1 != b2 || a1 != a2 {
					t.Fatalf("%d px: the pixel at %d,%d is %v embedded, %v drawn: run go generate in internal/trayicon",
						size, x, y, a.At(x, y), b.At(x, y))
				}
			}
		}
	}
}

func TestNearest(t *testing.T) {
	for asked, want := range map[int]int{1: 16, 16: 16, 17: 20, 21: 22, 22: 22, 23: 24, 28: 32, 32: 32, 33: 40, 44: 48, 64: 64, 96: 64} {
		if got := trayicon.Nearest(asked); got != want {
			t.Errorf("Nearest(%d) = %d, want %d", asked, got, want)
		}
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
