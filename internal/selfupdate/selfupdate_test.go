package selfupdate

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/codemodify/appkatalog/internal/format"
	"github.com/codemodify/appkatalog/internal/launch"
)

func TestNewer(t *testing.T) {
	for _, each := range []struct {
		a, b string
		want bool
	}{{"1.0.1", "1.0.0", true}, {"1.0.0", "1.0.1", false}, {"1.10", "1.9.9", true}, {"1.0.0", "1.0.0", false},
		{"1.0.0", "1.0.0-rc1", true}, {"1.0.0-rc2", "1.0.0-rc1", true}, {"1.0.0-rc1", "1.0.0", false},
		{"2.0", "dev", false}, {"dev", "1.0", false}, {"v1.2.0", "1.1.9", true},
		// the owner's dated versions (2026-11-25): YYYY.MM.DD, then .N the same day
		{"2026.11.25", "2026.11.24", true}, {"2026.11.25.1", "2026.11.25", true}, {"2026.11.25", "2026.11.25.1", false},
		{"2026.11.25.2", "2026.11.25.10", false}, {"2026.12.1", "2026.11.30.9", true}, {"2026.11.25", "0.1.0", true},
		{"2026.11.25.0", "2026.11.25", false}, {"1.2.3.4.5", "1.0", false}} {
		if got := Newer(each.a, each.b); got != each.want {
			t.Errorf("Newer(%q, %q) = %v", each.a, each.b, got)
		}
	}
}

func TestApp(t *testing.T) {
	if App(nil) != ID {
		t.Fatal("appkatalog's own edition")
	}
	if App(&format.Brand{}) != "" || App(&format.Brand{SelfApp: "acme.example/apps"}) != "acme.example/apps" {
		t.Fatal("a brand's")
	}
}

func TestTarget(t *testing.T) {
	layout := launch.Layout{Root: t.TempDir()}
	if Target(layout, ID, "appkatalogd", "1.0.0") != "" {
		t.Fatal("nothing installed")
	}
	name := "appkatalogd"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(layout.Version(ID, "1.1.0"), 0o755))
	must(os.MkdirAll(layout.Meta(ID), 0o755))
	must(os.WriteFile(layout.Active(ID), []byte("1.1.0\n"), 0o644))
	must(os.WriteFile(layout.Commands(ID), []byte(`{"1.1.0": {"": "appkatalog", "appkatalogd": "`+name+`"}}`), 0o644))
	if Target(layout, ID, "appkatalogd", "1.0.0") != "" {
		t.Fatal("the copy has no such program")
	}
	program := filepath.Join(layout.Version(ID, "1.1.0"), name)
	must(os.WriteFile(program, []byte("#!/bin/sh\n"), 0o755))
	if got := Target(layout, ID, "appkatalogd", "1.0.0"); got != program {
		t.Fatalf("Target = %q", got)
	}
	for _, running := range []string{"1.1.0", "1.2.0", "dev"} {
		if Target(layout, ID, "appkatalogd", running) != "" {
			t.Fatalf("handed off from %s", running)
		}
	}
	t.Setenv(handedOff, "1.1.0")
	if Target(layout, ID, "appkatalogd", "1.0.0") != "" {
		t.Fatal("handed off to 1.1.0 twice")
	}
	t.Setenv(handedOff, "1.0.5")
	if Target(layout, ID, "appkatalogd", "1.0.0") != program {
		t.Fatal("a later copy refused")
	}
}
