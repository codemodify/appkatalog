package main

import (
	"testing"

	disk "goframework.io/vfs-source-disk"
)

// TestWindowSize: about 440x640 at first, then the size kept, within
// 320x400 and 1366x768.
func TestWindowSize(t *testing.T) {
	window := &windowSetting{places: disk.Places{Config: t.TempDir()}}
	if got := window.size(); got != (windowSize{440, 640}) {
		t.Fatalf("the first size: %+v", got)
	}
	if err := window.keep(900, 600); err != nil {
		t.Fatal(err)
	}
	if got := window.size(); got != (windowSize{900, 600}) {
		t.Fatalf("the size kept: %+v", got)
	}
	window.keep(4000, 100)
	if got := window.size(); got != (windowSize{1366, 400}) {
		t.Fatalf("a size out of bounds: %+v", got)
	}
}
