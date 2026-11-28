// Command gen writes appkatalog's tray mark (render.Mark) as PNG files at
// the sizes trayicon keeps into the folder it is given (go generate in
// internal/trayicon runs it with png). It does not import trayicon, whose
// embed needs the files first: sizes is trayicon.Sizes again, and
// trayicon's test fails when the two part. A tool, never released
// (tools/footprint-apps.json's dev list).
package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/codemodify/appkatalog/internal/trayicon/render"
)

// sizes are trayicon.Sizes.
var sizes = []int{16, 20, 22, 24, 32, 40, 48, 64}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: gen <folder>")
		os.Exit(2)
	}
	if err := write(os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, "gen:", err)
		os.Exit(1)
	}
}

func write(folder string) error {
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return err
	}
	for _, size := range sizes {
		data, err := render.PNG(size)
		if err != nil {
			return fmt.Errorf("%d px: %w", size, err)
		}
		if err := os.WriteFile(filepath.Join(folder, fmt.Sprintf("tray-%d.png", size)), data, 0o644); err != nil {
			return err
		}
	}
	return nil
}
