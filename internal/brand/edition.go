//go:build !brandtest

package brand

import (
	"embed"
	"io/fs"
)

//go:embed edition
var baked embed.FS

func init() { edition, _ = fs.Sub(baked, "edition") }
