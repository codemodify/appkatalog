// Package icons writes a picture as the icon files the systems want:
// PNGs at the freedesktop sizes, a Windows .ico and a macOS .icns, every
// entry a PNG (Windows Vista on, macOS 10.7 on read them).
//
// goframework R331: codecs-image-ico decodes only and there is no .icns
// codec; this is the smallest writer that serves appkatalog's branded
// editions until the framework's land (then it goes).
package icons

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/png"
	"sort"

	paint2d "goframework.io/graphics-paint2d"
)

// Sizes are the square sizes Render makes: every size the .ico, the
// .icns and the freedesktop icon theme take.
var Sizes = []int{16, 24, 32, 48, 64, 128, 256, 512, 1024}

// Freedesktop are the sizes of the hicolor theme's PNGs.
var Freedesktop = []int{16, 24, 32, 48, 64, 128, 256, 512}

// Render draws a picture into square PNGs at each size, centred, its
// aspect kept.
func Render(picture image.Image, sizes []int) (map[int][]byte, error) {
	bounds := picture.Bounds()
	if bounds.Dx() <= 0 || bounds.Dy() <= 0 {
		return nil, errors.New("the picture is empty")
	}
	source := paint2d.NewImageFromNRGBA(picture)
	result := map[int][]byte{}
	for _, size := range sizes {
		scale := float32(size) / float32(max(bounds.Dx(), bounds.Dy()))
		w, h := float32(bounds.Dx())*scale, float32(bounds.Dy())*scale
		canvas := paint2d.NewImage(size, size)
		paint2d.NewContext(canvas).DrawImageRect(source, paint2d.XYWH(0, 0, float32(bounds.Dx()), float32(bounds.Dy())),
			paint2d.XYWH((float32(size)-w)/2, (float32(size)-h)/2, w, h))
		canvas.Touch()
		var out bytes.Buffer
		if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&out, canvas); err != nil {
			return nil, err
		}
		result[size] = out.Bytes()
	}
	return result, nil
}

// ICO is a Windows icon of the PNGs given by size (16 to 256).
func ICO(pngs map[int][]byte) ([]byte, error) {
	var sizes []int
	for size := range pngs {
		if size >= 16 && size <= 256 {
			sizes = append(sizes, size)
		}
	}
	if len(sizes) == 0 {
		return nil, errors.New("no size from 16 to 256")
	}
	sort.Ints(sizes)
	var out bytes.Buffer
	binary.Write(&out, binary.LittleEndian, [3]uint16{0, 1, uint16(len(sizes))})
	offset := 6 + 16*len(sizes)
	for _, size := range sizes {
		side := byte(size) // 256 is written as 0
		entry := struct {
			W, H, Colours, Reserved byte
			Planes, Bits            uint16
			Bytes, Offset           uint32
		}{side, side, 0, 0, 1, 32, uint32(len(pngs[size])), uint32(offset)}
		binary.Write(&out, binary.LittleEndian, entry)
		offset += len(pngs[size])
	}
	for _, size := range sizes {
		out.Write(pngs[size])
	}
	return out.Bytes(), nil
}

// icnsTypes are the .icns PNG entries by pixel size (the @2x ones share a
// size with the next 1x one).
var icnsTypes = []struct {
	kind string
	size int
}{{"icp4", 16}, {"ic11", 32}, {"icp5", 32}, {"ic12", 64}, {"ic07", 128}, {"ic13", 256}, {"ic08", 256}, {"ic14", 512}, {"ic09", 512}, {"ic10", 1024}}

// ICNS is a macOS icon of the PNGs given by size.
func ICNS(pngs map[int][]byte) ([]byte, error) {
	var body bytes.Buffer
	for _, each := range icnsTypes {
		data, ok := pngs[each.size]
		if !ok {
			continue
		}
		body.WriteString(each.kind)
		binary.Write(&body, binary.BigEndian, uint32(8+len(data)))
		body.Write(data)
	}
	if body.Len() == 0 {
		return nil, fmt.Errorf("none of the .icns sizes")
	}
	var out bytes.Buffer
	out.WriteString("icns")
	binary.Write(&out, binary.BigEndian, uint32(8+body.Len()))
	out.Write(body.Bytes())
	return out.Bytes(), nil
}
