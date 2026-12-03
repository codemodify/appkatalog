package pack

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/codemodify/appkatalog/internal/format"
)

// A fat app shipped slim (spec 2.5): CEF's files beside the program and
// its locales/ are left out, the app's own files kept, and only where the
// source requires a runtime.
func TestBuildWithoutCEF(t *testing.T) {
	dir := project(t)
	cef := filepath.Join(dir, "dist/linux-amd64/bin")
	for _, name := range []string{"libcef.so", "libchromium_webview.so", "cwv_helper", "resources.pak", "icudtl.dat", "locales/en-US.pak"} {
		write(t, filepath.Join(cef, name), []byte(strings.Repeat("c", 1000)), 0o755)
	}
	if _, err := Build(t.Context(), BuildOptions{Dir: dir, Version: "1.0.0", NoCEF: true, Published: published, Out: filepath.Join(t.TempDir(), "out")}); !errors.Is(err, ErrSource) || !strings.Contains(err.Error(), "no runtime required") {
		t.Fatalf("--no-cef without requires: %v", err)
	}
	var source map[string]any
	data, _ := os.ReadFile(filepath.Join(dir, SourceFile))
	if err := json.Unmarshal(data, &source); err != nil {
		t.Fatal(err)
	}
	source["requires"] = map[string]any{"linux/amd64": []any{map[string]any{"app": "appkatalog.net/cef", "versions": ">=156.0.28"}}}
	data, _ = json.Marshal(source)
	write(t, filepath.Join(dir, SourceFile), data, 0o644)
	slim := build(t, dir, "1.0.0", BuildOptions{NoCEF: true, Out: filepath.Join(t.TempDir(), "out")})
	fat := build(t, dir, "1.0.0", BuildOptions{Out: filepath.Join(t.TempDir(), "out")})
	if got, want := slim.Release.Platforms["linux/amd64"].File.Unpacked, int64(len("#!/bin/sh\necho hello\n")+len("hello's readme\n")); got != want {
		t.Fatalf("slim: %d bytes unpacked, want %d (the app's own files only)", got, want)
	}
	if fat.Release.Platforms["linux/amd64"].File.Unpacked <= slim.Release.Platforms["linux/amd64"].File.Unpacked {
		t.Fatal("without --no-cef CEF's files were left out too")
	}
	if got := slim.Release.RequiresFor("linux", "amd64"); len(got) != 1 || got[0].App != "appkatalog.net/cef" {
		t.Fatalf("the release requires %+v", got)
	}
}

// The CEF runtime's source folder: CEF's files and licences, the
// development files left out, a runtime release linked at
// desktop-web/cef/<API>, checked as the store will.
func TestCEFRuntimeSource(t *testing.T) {
	cef := t.TempDir()
	program, err := os.ReadFile("/usr/bin/true") // a small ELF without a RUNPATH
	if err != nil {
		t.Skip("no /usr/bin/true: an ELF to stand in for the wrapper")
	}
	for _, name := range []string{"libchromium_webview.so", "cwv_helper"} {
		write(t, filepath.Join(cef, name), program, 0o755)
	}
	write(t, filepath.Join(cef, "libcef.so"), []byte("cef"), 0o755)
	write(t, filepath.Join(cef, "locales/en-US.pak"), []byte("pak"), 0o644)
	write(t, filepath.Join(cef, "include/cef_app.h"), []byte("h"), 0o644)
	write(t, filepath.Join(cef, "README.txt"), []byte("readme"), 0o644)
	out := filepath.Join(t.TempDir(), "cef")
	options := CEFRuntimeOptions{CEF: cef, Out: out, App: "appkatalog.net/cef", API: 6, Platform: "linux/amd64", NoStrip: true}
	if err := CEFRuntime(options); !errors.Is(err, ErrSource) || !strings.Contains(err.Error(), "LICENSE.txt") {
		t.Fatalf("without CEF's licences: %v", err)
	}
	write(t, filepath.Join(cef, "LICENSE.txt"), []byte("BSD"), 0o644)
	write(t, filepath.Join(cef, "CREDITS.html"), []byte("<html>"), 0o644)
	if err := CEFRuntime(options); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"libcef.so", "libchromium_webview.so", "cwv_helper", "locales/en-US.pak", "LICENSE.txt", "CREDITS.html"} {
		if _, err := os.Stat(filepath.Join(out, "dist/linux-amd64", name)); err != nil {
			t.Errorf("%s not in the runtime", name)
		}
	}
	for _, name := range []string{"include", "README.txt"} {
		if _, err := os.Stat(filepath.Join(out, "dist/linux-amd64", name)); err == nil {
			t.Errorf("%s (development) in the runtime", name)
		}
	}
	if err := Check(out); err != nil {
		t.Fatal(err)
	}
	built := build(t, out, "156.0.28", BuildOptions{})
	if built.Release.Runtime == nil || built.Release.LinkFor("linux", "amd64") != "desktop-web/cef/6" || len(built.Release.Commands) != 0 {
		t.Fatalf("the release: runtime %+v, commands %d", built.Release.Runtime, len(built.Release.Commands))
	}
	if err := format.CheckRelease(built.Release, built.App); err != nil {
		t.Fatal(err)
	}
	if err := CEFRuntime(options); !errors.Is(err, ErrSource) {
		t.Fatalf("into a folder not empty: %v", err)
	}
}
