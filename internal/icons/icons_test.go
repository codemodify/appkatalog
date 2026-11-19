package icons

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func picture() image.Image {
	p := image.NewNRGBA(image.Rect(0, 0, 40, 20))
	for y := range 20 {
		for x := range 40 {
			p.SetNRGBA(x, y, color.NRGBA{200, 40, 40, 255})
		}
	}
	return p
}

// TestIcons renders a wide picture, writes the .ico (read back with
// goframework's decoder) and the .icns (its entries walked).
func TestIcons(t *testing.T) {
	pngs, err := Render(picture(), Sizes)
	if err != nil {
		t.Fatal(err)
	}
	for _, size := range Sizes {
		got, err := png.Decode(bytes.NewReader(pngs[size]))
		if err != nil || got.Bounds().Dx() != size || got.Bounds().Dy() != size {
			t.Fatalf("size %d: %v %v", size, err, got.Bounds())
		}
		if _, _, _, a := got.At(size/2, 0).RGBA(); a != 0 && size >= 32 {
			t.Fatalf("size %d: the wide picture is not centred (top row drawn)", size)
		}
		if r, _, _, a := got.At(size/2, size/2).RGBA(); a == 0 || r>>8 < 150 {
			t.Fatalf("size %d: the middle is not the picture", size)
		}
	}
	images, err := Images(pngs, ICOSizes)
	if err != nil || len(images) != 7 || images[0].Bounds().Dx() != 16 || images[6].Bounds().Dx() != 256 {
		t.Fatalf("Images: %d %v", len(images), err)
	}
}
