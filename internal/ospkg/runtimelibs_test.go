package ospkg

import (
	"path/filepath"
	"testing"
)

// The C library and the compiler's runtime are never a runtime's need.
func TestRuntimeLibrariesLeaveTheBaseOut(t *testing.T) {
	folder := t.TempDir()
	write(t, filepath.Join(folder, "lib", "libthing.so"), fixture(t), 0o755) // needs libc.so.6 only
	libraries, err := RuntimeLibraries(folder)
	if err != nil {
		t.Fatal(err)
	}
	if len(libraries) != 0 {
		t.Fatalf("libraries %+v, want none (libc is every system's)", libraries)
	}
}
