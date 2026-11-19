// Package icons draws a picture into the square PNGs an edition's icon
// files are made of (the freedesktop sizes, and what codecs-image-ico and
// codecs-image-icns encode).
package icons

import (
	"bytes"
	"errors"
	"image"
	"image/png"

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

// The sizes of the .ico and the .icns entries (codecs-image-ico's and
// codecs-image-icns's Encode).
var (
	ICOSizes  = []int{16, 24, 32, 48, 64, 128, 256}
	ICNSSizes = []int{16, 32, 64, 128, 256, 512, 1024}
)

// Images are Render's PNGs at sizes read back, as the encoders take them.
func Images(pngs map[int][]byte, sizes []int) ([]image.Image, error) {
	images := make([]image.Image, 0, len(sizes))
	for _, size := range sizes {
		data, ok := pngs[size]
		if !ok {
			continue
		}
		picture, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		images = append(images, picture)
	}
	return images, nil
}
