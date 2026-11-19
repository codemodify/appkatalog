//go:build brandtest

package brand

// The VM gate's branded edition (e2e/smoke/vm_brand.py): ACME Test Apps,
// baked from e2e/smoke/brand (its keys are test keys, nothing else's).
// Only the gate builds with this tag.

import (
	"embed"
	"io/fs"
)

//go:embed testedition
var baked embed.FS

func init() { edition, _ = fs.Sub(baked, "testedition") }
