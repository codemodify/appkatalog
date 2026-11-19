// Package brand is the edition's brand (spec 8.5): a branded edition's
// build-time file, baked into every program through edition/brand.json
// (and its logo, edition/logo.png), which appkatalog-packager brand build
// writes into a copy of the source before it builds. appkatalog's own
// edition bakes "{}": no brand.
package brand

import (
	"embed"
	"encoding/json"

	"github.com/codemodify/appkatalog/internal/format"
)

//go:embed edition
var edition embed.FS

// Baked is the edition's brand, nil for appkatalog's own (or a brand file
// that does not check, which a branded build never bakes).
func Baked() *format.Brand {
	data, err := edition.ReadFile("edition/brand.json")
	if err != nil {
		return nil
	}
	var made format.Brand
	if json.Unmarshal(data, &made) != nil || made.Kind == "" || format.CheckBrand(made) != nil {
		return nil
	}
	return &made
}

// Logo is the edition's logo as PNG, nil for none.
func Logo() []byte {
	data, err := edition.ReadFile("edition/logo.png")
	if err != nil {
		return nil
	}
	return data
}
