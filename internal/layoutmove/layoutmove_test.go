package layoutmove

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/codemodify/appkatalog/internal/launch"
)

// TestLayout: an appkatalog from before 2026-11-26 (everything in
// ~/.appkatalog, a temporary HOME) moved once: the owners to shims/, the
// state and the cache to ~/.data/appkatalog, the files and their
// permissions as they were; a second start moves nothing; a place that
// exists is never overwritten.
func TestLayout(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, ".appkatalog")
	write := func(path, text string, mode os.FileMode) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), mode); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(root, "state", "installed.json"), `{"apps":{}}`, 0o600)
	write(filepath.Join(root, "state", "shims", "hello"), "example.com/hello\n", 0o644)
	write(filepath.Join(root, "state", "remote", "key.pem"), "secret", 0o600)
	write(filepath.Join(root, "cache", "downloads", "abc.tar.xz"), "archive", 0o644)
	write(filepath.Join(root, "bin", "hello"), "shim", 0o755)
	layout := launch.Layout{Root: root, Data: filepath.Join(home, ".data", "appkatalog")}

	moved, err := Layout(layout)
	if err != nil {
		t.Fatal(err)
	}
	if len(moved) != 3 {
		t.Fatalf("moved %v, want the owners, the state and the cache", moved)
	}
	for path, want := range map[string]string{
		filepath.Join(root, "shims", "hello"):                                          "example.com/hello\n",
		filepath.Join(home, ".data", "appkatalog", "state", "installed.json"):          `{"apps":{}}`,
		filepath.Join(home, ".data", "appkatalog", "state", "remote", "key.pem"):       "secret",
		filepath.Join(home, ".data", "appkatalog", "cache", "downloads", "abc.tar.xz"): "archive",
		filepath.Join(root, "bin", "hello"):                                            "shim",
	} {
		data, err := os.ReadFile(path)
		if err != nil || string(data) != want {
			t.Errorf("%s: %q %v", path, data, err)
		}
	}
	for _, gone := range []string{filepath.Join(root, "state"), filepath.Join(root, "cache")} {
		if _, err := os.Stat(gone); err == nil {
			t.Errorf("%s still there", gone)
		}
	}
	if runtime.GOOS != "windows" {
		if info, err := os.Stat(filepath.Join(home, ".data", "appkatalog", "state", "remote", "key.pem")); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("the key's permissions: %v %v", info.Mode(), err)
		}
	}
	if layout.Owner("hello") != filepath.Join(root, "shims", "hello") {
		t.Errorf("the owner's file: %s", layout.Owner("hello"))
	}

	// a second start: nothing to move
	if moved, err := Layout(layout); err != nil || len(moved) != 0 {
		t.Fatalf("again: %v %v", moved, err)
	}

	// an old state left beside a new one: the new one kept, the old one left
	write(filepath.Join(root, "state", "installed.json"), "old", 0o600)
	if moved, err := Layout(layout); err != nil || len(moved) != 0 {
		t.Fatalf("over an existing place: %v %v", moved, err)
	}
	if data, _ := os.ReadFile(filepath.Join(home, ".data", "appkatalog", "state", "installed.json")); string(data) != `{"apps":{}}` {
		t.Fatalf("overwritten: %q", data)
	}
}

// TestFolderCopy: the copy a move falls back on (another file system)
// keeps the files, the links and the permissions.
func TestFolderCopy(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links and modes")
	}
	from := filepath.Join(t.TempDir(), "from")
	os.MkdirAll(filepath.Join(from, "sub"), 0o750)
	os.WriteFile(filepath.Join(from, "sub", "file"), []byte("data"), 0o640)
	os.Symlink("sub/file", filepath.Join(from, "link"))
	to := filepath.Join(t.TempDir(), "to")
	if err := copyTree(from, to); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(filepath.Join(to, "sub", "file")); err != nil || info.Mode().Perm() != 0o640 {
		t.Fatalf("the file: %v %v", info, err)
	}
	if info, err := os.Stat(filepath.Join(to, "sub")); err != nil || info.Mode().Perm() != 0o750 {
		t.Fatalf("the folder: %v %v", info, err)
	}
	if target, err := os.Readlink(filepath.Join(to, "link")); err != nil || target != "sub/file" {
		t.Fatalf("the link: %q %v", target, err)
	}
}
