package service

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/codemodify/appkatalog/internal/launch"
)

// The junction a runtime's link falls back to: the folder read through
// it, App Katalog's by its target, replaced and removed without touching
// the target.
func TestJunction(t *testing.T) {
	root := t.TempDir()
	layout := launch.Layout{Root: filepath.Join(root, ".appkatalog")}
	one, two := layout.Version("example.com/cef", "1.0"), layout.Version("example.com/cef", "2.0")
	for _, folder := range []string{one, two} {
		if err := os.MkdirAll(folder, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(folder, "runtime.txt"), []byte(filepath.Base(folder)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	service := &Service{layout: layout, options: Options{LibraryPlace: filepath.Join(root, "lib")}}
	link := filepath.Join(root, "lib", "desktop-web", "cef", "6")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := junction(one, link); err != nil {
		t.Fatal(err)
	}
	read := func() string {
		data, err := os.ReadFile(filepath.Join(link, "runtime.txt"))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	if read() != "1.0" {
		t.Fatal("not read through the junction")
	}
	if !service.ours(link) {
		t.Fatal("the junction into the apps folder is not App Katalog's")
	}
	fresh := link + ".new"
	if err := junction(two, fresh); err != nil {
		t.Fatal(err)
	}
	if err := replaceLink(fresh, link); err != nil {
		t.Fatal(err)
	}
	if read() != "2.0" {
		t.Fatal("the junction was not replaced")
	}
	service.removeLink(link)
	if _, err := os.Lstat(link); err == nil {
		t.Fatal("the junction stayed")
	}
	if _, err := os.Stat(filepath.Join(two, "runtime.txt")); err != nil {
		t.Fatal("removing the junction touched its target")
	}
	if _, err := os.Lstat(filepath.Join(root, "lib", "desktop-web")); err == nil {
		t.Fatal("the folders made for the link stayed")
	}
}
