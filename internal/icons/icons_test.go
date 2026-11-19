package icons

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"testing"

	ico "goframework.io/codecs-image-ico"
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
	data, err := ICO(pngs)
	if err != nil {
		t.Fatal(err)
	}
	all, err := ico.DecodeAll(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("the .ico: %v", err)
	}
	if len(all.Entries) != 7 {
		t.Fatalf("the .ico has %d entries, not 7 (16 to 256)", len(all.Entries))
	}
	if _, err := ico.Decode(bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
	icns, err := ICNS(pngs)
	if err != nil {
		t.Fatal(err)
	}
	if string(icns[:4]) != "icns" || int(binary.BigEndian.Uint32(icns[4:8])) != len(icns) {
		t.Fatalf("the .icns header")
	}
	kinds := 0
	for at := 8; at < len(icns); {
		length := int(binary.BigEndian.Uint32(icns[at+4 : at+8]))
		if _, err := png.Decode(bytes.NewReader(icns[at+8 : at+length])); err != nil {
			t.Fatalf("the .icns entry %s: %v", icns[at:at+4], err)
		}
		at += length
		kinds++
	}
	if kinds != len(icnsTypes) {
		t.Fatalf("%d .icns entries, not %d", kinds, len(icnsTypes))
	}
}
