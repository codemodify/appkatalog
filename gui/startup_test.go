package main

import (
	"os"
	"path/filepath"
	"testing"

	disk "goframework.io/vfs-source-disk"
)

// TestStartupAnswerKept: the first start's question answered, then a
// restart (a new setting over the same folders): asked, not again; on
// Linux the entry follows the answer; where no entry can be made
// (Windows) the answer is kept all the same, a "yes" with its error.
func TestStartupAnswerKept(t *testing.T) {
	config := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(config, "xdg"))
	for _, goos := range []string{"linux", "windows"} {
		for _, on := range []bool{false, true} {
			places := disk.Places{Config: filepath.Join(config, goos)}
			first := &startupSetting{places: places, goos: goos}
			if first.state().Asked {
				t.Fatalf("%s: asked before the question", goos)
			}
			err := first.change(on)
			if goos == "linux" && err != nil || goos == "windows" && on && err == nil {
				t.Fatalf("%s, %v: %v", goos, on, err)
			}
			again := &startupSetting{places: places, goos: goos} // the next start
			state := again.state()
			if !state.Asked {
				t.Fatalf("%s, %v: the answer was not kept: the question would come back", goos, on)
			}
			if goos == "linux" && state.On != on {
				t.Fatalf("linux, %v: on %v", on, state.On)
			}
			os.RemoveAll(places.Config)
		}
	}
}
