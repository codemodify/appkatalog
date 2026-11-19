package pack

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	_ "image/jpeg" // JPEG pictures' sizes
	"image/png"
	"net/http"
	"strings"

	"github.com/codemodify/appkatalog/internal/format"
	webp "goframework.io/codecs-image-webp"
	paint2d "goframework.io/graphics-paint2d"
	svg "goframework.io/graphics-svg"
)

// IconSize is the size an SVG icon is rasterised to.
const IconSize = 256

// picture is a picture made for a release: its bytes and its file object
// without a name.
type picture struct {
	data      []byte
	extension string
	image     format.Image
}

// pictureOf reads a picture's bytes: PNG, JPEG or WebP as they are (their
// type told by their bytes, their size by their header), most bytes and
// pixels at most.
func pictureOf(field string, data []byte, most int64) (picture, error) {
	if int64(len(data)) > most {
		return picture{}, refuse(field, "%d bytes, at most %d", len(data), most)
	}
	kind := http.DetectContentType(data)
	var config image.Config
	var err error
	extension := ""
	switch kind {
	case "image/png":
		config, err = png.DecodeConfig(bytes.NewReader(data))
		extension = "png"
	case "image/jpeg":
		config, _, err = image.DecodeConfig(bytes.NewReader(data))
		extension = "jpg"
	case "image/webp":
		config, err = webp.DecodeConfig(bytes.NewReader(data))
		extension = "webp"
	default:
		return picture{}, refuse(field, "%s: a picture is PNG, JPEG or WebP (an icon may be SVG)", kind)
	}
	if err != nil {
		return picture{}, refuse(field, "%v", err)
	}
	if config.Width < 1 || config.Height < 1 || config.Width > format.MaxPixels || config.Height > format.MaxPixels {
		return picture{}, refuse(field, "%dx%d pixels, at most %dx%d", config.Width, config.Height, format.MaxPixels, format.MaxPixels)
	}
	sum := sha256.Sum256(data)
	return picture{data: data, extension: extension, image: format.Image{
		Type: kind, Size: int64(len(data)), SHA256: hex.EncodeToString(sum[:]), Width: config.Width, Height: config.Height,
	}}, nil
}

// iconOf reads the icon: an SVG rasterised to a 256x256 PNG, or a square
// PNG, JPEG or WebP of 64 to 1024 pixels and at most 1 MiB.
func iconOf(file string, data []byte) (picture, error) {
	if strings.HasSuffix(strings.ToLower(file), ".svg") || isSVG(data) {
		png, err := rasterise(data)
		if err != nil {
			return picture{}, refuse("media.icon", "%s: %v", file, err)
		}
		data = png
	}
	icon, err := pictureOf("media.icon", data, format.MaxIcon)
	if err != nil {
		return icon, err
	}
	if icon.image.Width != icon.image.Height || icon.image.Width < 64 || icon.image.Width > 1024 {
		return icon, refuse("media.icon", "%s: %dx%d, an icon is square, 64 to 1024 pixels", file, icon.image.Width, icon.image.Height)
	}
	return icon, nil
}

// isSVG tells an SVG file by its first element.
func isSVG(data []byte) bool {
	head := data[:min(len(data), 1024)]
	return bytes.Contains(head, []byte("<svg")) && !bytes.HasPrefix(head, []byte("\x89PNG"))
}

// rasterise draws an SVG into a 256x256 PNG, its proportions kept and
// centred.
func rasterise(data []byte) ([]byte, error) { return rasteriseAt(data, IconSize) }

// rasteriseAt draws an SVG drawing into a square PNG of size pixels.
func rasteriseAt(data []byte, size int) ([]byte, error) {
	drawing, err := svg.Parse(data)
	if err != nil {
		return nil, err
	}
	w, h := drawing.Size()
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("the drawing has no size")
	}
	scale := float32(size) / max(w, h)
	dw, dh := w*scale, h*scale
	canvas := paint2d.NewImage(size, size)
	drawing.Draw(paint2d.NewContext(canvas), paint2d.XYWH(0, 0, w, h), paint2d.XYWH((float32(size)-dw)/2, (float32(size)-dh)/2, dw, dh))
	canvas.Touch()
	var out bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.BestCompression}
	if err := encoder.Encode(&out, canvas); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
