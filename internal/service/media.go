package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/codemodify/appkatalog/internal/format"
	"github.com/codemodify/appkatalog/internal/registry"
	webp "goframework.io/codecs-image-webp"
	httpclient "goframework.io/networking-http-client"
)

// mediaFile is a re-encoded picture in the cache, by its source's SHA-256.
func (thisRef *Service) mediaFile(sum string) string {
	return filepath.Join(thisRef.layout.Cache(), "media", sum+".png")
}

// fetchIcon fetches the release's icon from its URLs, checks its size and
// SHA-256 against the signed release, decodes it with Go's decoders
// within its limits and keeps a PNG the daemon encoded itself (spec 2.3:
// no web engine or desktop ever parses publisher bytes). It returns the
// icon's SHA-256 ("" without one, or when it fails: an install never
// fails for its icon).
func (thisRef *Service) fetchIcon(ctx context.Context, choice chosen) string {
	icon := choice.release.Media.Icon
	if icon == nil {
		return ""
	}
	if _, err := os.Stat(thisRef.mediaFile(icon.SHA256)); err == nil {
		return icon.SHA256
	}
	var problems []string
	for i, raw := range choice.version.URLs[icon.Name] {
		location, err := format.ResolveURL("url", raw, choice.base, i > 0)
		if err != nil {
			problems = append(problems, err.Error())
			continue
		}
		data, err := thisRef.readPicture(ctx, location, icon.Size)
		if err == nil {
			err = thisRef.keepPicture(data, *icon)
		}
		if err == nil {
			return icon.SHA256
		}
		problems = append(problems, location.Redacted()+": "+err.Error())
	}
	thisRef.options.Log("warning", fmt.Sprintf("%s %s: no icon: %v", choice.release.App, choice.release.Version, problems))
	return ""
}

// readPicture reads a picture's bytes from a file:// or an http(s) URL,
// its signed size at most.
func (thisRef *Service) readPicture(ctx context.Context, location *url.URL, size int64) ([]byte, error) {
	if location.Scheme == "file" {
		return readLimited(registry.LocalPath(location), size)
	}
	fetchCtx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	data, _, err := httpclient.Get(fetchCtx, thisRef.options.HTTP, location.String(), size)
	return data, err
}

// keepPicture checks a picture against its file object, decodes it and
// writes it again as PNG into the cache.
func (thisRef *Service) keepPicture(data []byte, file format.Image) error {
	sum := sha256.Sum256(data)
	if int64(len(data)) != file.Size || hex.EncodeToString(sum[:]) != file.SHA256 {
		return fmt.Errorf("not the picture the publisher signed (its SHA-256 or size differ)")
	}
	picture, err := decodePicture(data, file.Type)
	if err != nil {
		return err
	}
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, picture); err != nil {
		return err
	}
	return writeFile(thisRef.mediaFile(file.SHA256), encoded.Bytes(), 0o644)
}

// decodePicture decodes a PNG, JPEG or WebP within 4096x4096 pixels.
func decodePicture(data []byte, kind string) (image.Image, error) {
	var config image.Config
	var err error
	switch kind {
	case "image/png":
		config, err = png.DecodeConfig(bytes.NewReader(data))
	case "image/jpeg":
		config, err = jpeg.DecodeConfig(bytes.NewReader(data))
	case "image/webp":
		config, err = webp.DecodeConfig(bytes.NewReader(data))
	default:
		return nil, fmt.Errorf("the type %q", kind)
	}
	if err != nil {
		return nil, err
	}
	if config.Width < 1 || config.Height < 1 || config.Width > format.MaxPixels || config.Height > format.MaxPixels {
		return nil, fmt.Errorf("%dx%d pixels, at most %dx%d", config.Width, config.Height, format.MaxPixels, format.MaxPixels)
	}
	switch kind {
	case "image/png":
		return png.Decode(bytes.NewReader(data))
	case "image/jpeg":
		return jpeg.Decode(bytes.NewReader(data))
	}
	return webp.Decode(bytes.NewReader(data), webp.MaxPixels(format.MaxPixels*format.MaxPixels))
}

func readLimited(path string, size int64) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.Size() != size {
		return nil, fmt.Errorf("%d bytes, not %d", info.Size(), size)
	}
	return os.ReadFile(path)
}
