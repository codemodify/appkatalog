package pack

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/codemodify/appkatalog/internal/format"
	"github.com/codemodify/appkatalog/internal/registry"
	"github.com/codemodify/appkatalog/internal/sign"
	"goframework.io/vfs"
	tar "goframework.io/vfs-source-archive-tar"
	disk "goframework.io/vfs-source-disk"
)

var (
	published = time.Date(2026, 11, 18, 10, 0, 0, 0, time.UTC)
	later     = published.Add(time.Hour)
)

const testSource = `{
	"kind": "appkatalog/source",
	"schema": 1,
	"app": "example.com/hello",
	"publisher": {"name": {"en": "Example"}, "url": "https://example.com"},
	"title": {"en": "Hello", "de": "Hallo"},
	"summary": {"en": "Says hello"},
	"description": {"en": "@docs/description.md"},
	"tags": ["greeting"],
	"license": {"spdx": "Apache-2.0"},
	"links": {"home": "https://example.com/hello"},
	"channels": ["stable", "beta"],
	"platforms": ["linux/amd64", "windows/amd64"],
	"dist": "dist/{os}-{arch}",
	"format": {"*": "tar.xz", "windows": "zip"},
	"urls": ["https://dl.example.com/{app}/{version}/{file}"],
	"notes": {"from": "CHANGELOG.md"},
	"min_os": {"linux": "5.10", "windows": "10.0.19041"},
	"commands": [
		{
			"name": "hello",
			"main": true,
			"path": {"linux": "bin/hello", "windows": "bin/hello.exe"},
			"menu": {"title": {"en": "Hello"}, "comment": {"en": "@docs/comment.txt"}, "icon": "icon", "categories": ["Utility"]}
		}
	],
	"media": {
		"icon": "art/icon.svg",
		"screenshots": [{"file": "art/shot.png", "caption": {"en": "The window"}}]
	},
	"permissions": ["network"],
	"data": {"*": ["{home}/.config/hello"]}
}
`

const testSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 32" width="64" height="32"><rect x="4" y="4" width="56" height="24" fill="#3366cc"/></svg>`

const testChangelog = "# Changes\n\n## [1.1.0] - 2026-11-20\n\n- more\n\n## [1.0.0] - 2026-11-18\n\n- the first\n\n```\n## not a heading\n```\n\n## 0.9.0\n\n- before\n"

func write(t testing.TB, path string, data []byte, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func pngOf(t testing.TB, w, h int) []byte {
	t.Helper()
	picture := image.NewNRGBA(image.Rect(0, 0, w, h))
	for x := range w {
		picture.Set(x, x%h, color.NRGBA{R: 200, A: 255})
	}
	var out bytes.Buffer
	if err := png.Encode(&out, picture); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// project makes a developer's folder: the authoring file, its texts and
// pictures, a CHANGELOG, and the two platforms' dist folders (a shell
// script and a Go-free stand-in for a Windows program).
func project(t testing.TB) string {
	t.Helper()
	dir := t.TempDir()
	write(t, filepath.Join(dir, SourceFile), []byte(testSource), 0o644)
	write(t, filepath.Join(dir, "docs/description.md"), []byte("# Hello\n\nIt says **hello**.\n"), 0o644)
	write(t, filepath.Join(dir, "docs/comment.txt"), []byte("Say hello\n"), 0o644)
	write(t, filepath.Join(dir, "art/icon.svg"), []byte(testSVG), 0o644)
	write(t, filepath.Join(dir, "art/shot.png"), pngOf(t, 320, 200), 0o644)
	write(t, filepath.Join(dir, "CHANGELOG.md"), []byte(testChangelog), 0o644)
	write(t, filepath.Join(dir, "dist/linux-amd64/bin/hello"), []byte("#!/bin/sh\necho hello\n"), 0o755)
	write(t, filepath.Join(dir, "dist/linux-amd64/share/hello/readme.txt"), []byte("hello's readme\n"), 0o644)
	write(t, filepath.Join(dir, "dist/windows-amd64/bin/hello.exe"), append([]byte("MZ"), bytes.Repeat([]byte{0x90}, 4000)...), 0o755)
	write(t, filepath.Join(dir, "dist/windows-amd64/readme.txt"), []byte("hello's readme\r\n"), 0o644)
	return dir
}

type keys struct {
	publisher, other, root, index, approval sign.Secret
}

func newKeys(t testing.TB) keys {
	t.Helper()
	var result keys
	for _, key := range []*sign.Secret{&result.publisher, &result.other, &result.root, &result.index, &result.approval} {
		secret, err := sign.Generate()
		if err != nil {
			t.Fatal(err)
		}
		*key = secret
	}
	return result
}

func build(t testing.TB, dir, version string, options BuildOptions) Built {
	t.Helper()
	options.Dir, options.Version = dir, version
	if options.Published.IsZero() {
		options.Published = published
	}
	built, err := Build(context.Background(), options)
	if err != nil {
		t.Fatal(err)
	}
	return built
}

func proofOf(t testing.TB, publisher string, public ...sign.Public) []byte {
	t.Helper()
	data, err := ProofFile(publisher, format.Text{"en": "Example"}, "https://example.com", public, published.Add(-48*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// newRegistry makes a registry folder with its keyring.
func newRegistry(t testing.TB, k keys) string {
	t.Helper()
	dir := t.TempDir()
	base, err := registry.FileURL(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := InitRegistry(dir, RegistryInfo{ID: "registry.example.com", URL: base, Home: "https://example.com"}); err != nil {
		t.Fatal(err)
	}
	if err := InitRegistry(dir, RegistryInfo{ID: "registry.example.com", URL: base}); err == nil {
		t.Fatal("a registry initialised twice")
	}
	if err := Keyring(dir, k.root, []sign.Public{k.index.Public()}, []sign.Public{k.approval.Public()}, published.Add(-24*time.Hour), 0); err != nil {
		t.Fatal(err)
	}
	return dir
}

func readIndex(t testing.TB, dir string) format.IndexBody {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, IndexFile))
	if err != nil {
		t.Fatal(err)
	}
	_, body, err := format.ParseIndex(data)
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func readListing(t testing.TB, dir string, ref format.FileRef) format.Listing {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(ref.Path)))
	if err != nil {
		t.Fatal(err)
	}
	listing, err := format.ParseListing(data)
	if err != nil {
		t.Fatal(err)
	}
	return listing
}

func TestTheExampleAuthoringFileReads(t *testing.T) {
	data, err := os.ReadFile("../../docs/registry-examples/authoring/appkatalog-app.json")
	if err != nil {
		t.Fatal(err)
	}
	source, err := ParseSource(data)
	if err != nil {
		t.Fatal(err)
	}
	if source.App != "codemodify.net/commander" || len(source.Platforms) != 6 || source.FormatFor("windows") != format.Zip || source.FormatFor("linux") != format.TarXz {
		t.Fatalf("the example: %+v", source)
	}
	if source.DistFolder("darwin/arm64") != "dist/darwin-arm64" || source.ArchiveName("1.0", "linux/amd64") != "commander-1.0-linux-amd64.tar.xz" {
		t.Fatal(source.DistFolder("darwin/arm64"), source.ArchiveName("1.0", "linux/amd64"))
	}
	// a proof file given by mistake is refused by name
	proof, err := os.ReadFile("../../docs/registry-examples/proofs/github.com/acme/appkatalog/appkatalog.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ParseSource(proof); !errors.Is(err, ErrSource) || !strings.Contains(err.Error(), "proof file") {
		t.Fatalf("a proof file read as the authoring file: %v", err)
	}
}

func TestSourceRules(t *testing.T) {
	cases := map[string]func(string) string{
		"unknown member": func(s string) string { return strings.Replace(s, `"tags"`, `"tag"`, 1) },
		"another kind":   func(s string) string { return strings.Replace(s, "appkatalog/source", "appkatalog/manifest", 1) },
		"schema":         func(s string) string { return strings.Replace(s, `"schema": 1`, `"schema": 2`, 1) },
		"app":            func(s string) string { return strings.Replace(s, "example.com/hello", "hello", 1) },
		"platform":       func(s string) string { return strings.Replace(s, `"windows/amd64"]`, `"windows/x86"]`, 1) },
		"format":         func(s string) string { return strings.Replace(s, `"windows": "zip"`, `"windows": "7z"`, 1) },
		"url":            func(s string) string { return strings.Replace(s, "https://dl.example.com", "http://dl.example.com", 1) },
		"url template":   func(s string) string { return strings.Replace(s, "{file}", "{name}", 1) },
		"permission":     func(s string) string { return strings.Replace(s, `["network"]`, `["telepathy"]`, 1) },
		"command":        func(s string) string { return strings.Replace(s, `"name": "hello"`, `"name": "appkatalog-hello"`, 1) },
		"no path": func(s string) string {
			return strings.Replace(s, `"windows": "bin/hello.exe"`, `"darwin": "bin/hello"`, 1)
		},
		"data":    func(s string) string { return strings.Replace(s, "{home}/.config/hello", "{home}/Documents", 1) },
		"channel": func(s string) string { return strings.Replace(s, `["stable", "beta"]`, `[]`, 1) },
		"min_os":  func(s string) string { return strings.Replace(s, `"5.10"`, `"five"`, 1) },
		"dist":    func(s string) string { return strings.Replace(s, "dist/{os}-{arch}", "../dist/{os}-{arch}", 1) },
		"ui":      func(s string) string { return strings.Replace(s, `"name": "hello"`, `"name": "hello", "ui": "vr"`, 1) },
		"library's manager": func(s string) string {
			return strings.Replace(s, `"permissions": ["network"]`, `"permissions": ["network"], "system_libraries": {"linux": [{"name": "x", "file": "libx.so.1", "packages": {"emerge": "x"}}]}`, 1)
		},
		"library's file": func(s string) string {
			return strings.Replace(s, `"permissions": ["network"]`, `"permissions": ["network"], "system_libraries": {"linux": [{"name": "x", "file": "lib/x.so"}]}`, 1)
		},
	}
	if _, err := ParseSource([]byte(testSource)); err != nil {
		t.Fatal(err)
	}
	// the ui roles and the system libraries read (spec 2.3, 8.1)
	good := strings.Replace(strings.Replace(testSource, `"name": "hello"`, `"name": "hello", "ui": "gui"`, 1),
		`"permissions": ["network"]`, `"permissions": ["network"], "system_libraries": {"linux": [{"name": "libmpv", "file": "libmpv.so.2", "packages": {"apt": "libmpv2"}}]}`, 1)
	if source, err := ParseSource([]byte(good)); err != nil || source.Commands[0].UI != "gui" || source.SystemLibraries["linux"][0].Packages["apt"] != "libmpv2" {
		t.Fatalf("ui and libraries: %+v %v", source, err)
	}
	for name, change := range cases {
		changed := change(testSource)
		if changed == testSource {
			t.Fatalf("%s: the case changes nothing", name)
		}
		if _, err := ParseSource([]byte(changed)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestChangelogSection(t *testing.T) {
	for version, want := range map[string]string{
		"1.1.0": "- more",
		"1.0.0": "- the first\n\n```\n## not a heading\n```",
		"0.9.0": "- before",
	} {
		got, found := ChangelogSection([]byte(testChangelog), version)
		if !found || got != want {
			t.Errorf("%s: %q %v", version, got, found)
		}
	}
	if _, found := ChangelogSection([]byte(testChangelog), "1.0"); found {
		t.Error("1.0 found in 1.0.0's heading")
	}
}

func TestInit(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "My Tool")
	if err := Init(dir, "", nil); err != nil {
		t.Fatal(err)
	}
	source, err := ReadSource(dir)
	if err != nil {
		t.Fatal(err)
	}
	if source.App != "example.com/my-tool" || len(source.Platforms) != 12 {
		t.Fatalf("%s %v", source.App, source.Platforms)
	}
	for _, platform := range source.Platforms {
		if info, err := os.Stat(filepath.Join(dir, filepath.FromSlash(source.DistFolder(platform)))); err != nil || !info.IsDir() {
			t.Fatalf("%s: %v", platform, err)
		}
	}
	if err := Init(dir, "example.com/other", nil); err == nil {
		t.Fatal("init wrote over an authoring file")
	}
	// the dist folders are empty: the command is missing
	if err := Check(dir); !errors.Is(err, ErrSource) || !strings.Contains(err.Error(), "commands[0].path") {
		t.Fatalf("check of empty dist folders: %v", err)
	}
	if err := Init(t.TempDir(), "github.com/acme/tool", []string{"linux/amd64"}); err != nil {
		t.Fatal(err)
	}
}

func TestBuildIsReproducible(t *testing.T) {
	dir := project(t)
	if err := Check(dir); err != nil {
		t.Fatal(err)
	}
	first := build(t, dir, "1.0.0", BuildOptions{Out: filepath.Join(t.TempDir(), "out")})
	second := build(t, dir, "1.0.0", BuildOptions{Out: filepath.Join(t.TempDir(), "out")})
	release := first.Release
	if release.Seq != 1 || release.Channels[0] != "stable" || !strings.HasPrefix(release.Notes["en"], "- the first\n\n```") || release.Published != "2026-11-18T10:00:00Z" {
		t.Fatalf("the release: %+v", release)
	}
	if release.Media.Icon == nil || release.Media.Icon.Name != "icon-256.png" || release.Media.Icon.Width != 256 {
		t.Fatalf("the icon: %+v", release.Media.Icon)
	}
	if shot := release.Media.Screenshots[0].File; shot.Name != "screenshot-1.0.0-1.png" || shot.Width != 320 {
		t.Fatalf("the screenshot: %+v", shot)
	}
	if first.App.Description["en"] != "# Hello\n\nIt says **hello**." || release.Commands[0].Menu.Comment["en"] != "Say hello" {
		t.Fatalf("the texts: %q %q", first.App.Description["en"], release.Commands[0].Menu.Comment["en"])
	}
	linux := release.Platforms["linux/amd64"]
	if linux.File.Name != "hello-1.0.0-linux-amd64.tar.xz" || linux.MinOS != "5.10" || linux.File.Unpacked != int64(len("#!/bin/sh\necho hello\n")+len("hello's readme\n")) {
		t.Fatalf("linux: %+v", linux)
	}
	if release.Platforms["windows/amd64"].File.Format != format.Zip {
		t.Fatalf("windows: %+v", release.Platforms["windows/amd64"])
	}
	entries, err := os.ReadDir(first.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 7 {
		t.Fatalf("out/1.0.0 holds %d files", len(entries))
	}
	for _, entry := range entries {
		a, _ := os.ReadFile(filepath.Join(first.Dir, entry.Name()))
		b, err := os.ReadFile(filepath.Join(second.Dir, entry.Name()))
		if err != nil || !bytes.Equal(a, b) {
			t.Errorf("%s differs between two builds of one tree", entry.Name())
		}
	}
	var urls map[string][]string
	data, _ := os.ReadFile(filepath.Join(first.Dir, URLsFile))
	if err := format.Decode(URLsFile, data, &urls); err != nil {
		t.Fatal(err)
	}
	if got := urls["hello-1.0.0-linux-amd64.tar.xz"]; len(got) != 1 || got[0] != "https://dl.example.com/hello/1.0.0/hello-1.0.0-linux-amd64.tar.xz" {
		t.Fatalf("urls: %v", urls)
	}
	if got := urls["icon-256.png"]; len(got) != 1 || got[0] != "https://dl.example.com/hello/1.0.0/icon-256.png" {
		t.Fatalf("the icon's urls: %v", urls)
	}
	// the archive holds the dist folder's content, modes and times fixed
	ctx := context.Background()
	out, err := disk.Open(first.Dir)
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	archive, err := tar.Open(ctx, out, linux.File.Name)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	seen := map[string]vfs.Entry{}
	for entry, err := range vfs.Walk(ctx, archive, ".") {
		if err != nil {
			t.Fatal(err)
		}
		seen[entry.Path] = entry
		if !entry.Modified.Equal(published) { // folders too (tar.Times, goframework R317)
			t.Errorf("%s: time %s", entry.Path, entry.Modified)
		}
	}
	if seen["bin/hello"].Mode.Perm() != 0o755 || seen["share/hello/readme.txt"].Mode.Perm() != 0o644 || seen["share/hello"].Kind != vfs.FolderKind {
		t.Fatalf("the archive: %+v", seen)
	}
	if owner := seen["bin/hello"].Owner; owner != "0" {
		t.Fatalf("the owner: %q", owner)
	}
}

func TestLinksArePacked(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks and hard links of a POSIX dist folder")
	}
	dir := project(t)
	linux := filepath.Join(dir, "dist/linux-amd64")
	if err := os.Symlink("hello", filepath.Join(linux, "bin/hi")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../share/hello", filepath.Join(linux, "bin/docs")); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(filepath.Join(linux, "share/hello/readme.txt"), filepath.Join(linux, "share/README")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(linux, "var/empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	built := build(t, dir, "1.0.0", BuildOptions{Platforms: []string{"linux/amd64"}})
	file := built.Release.Platforms["linux/amd64"].File
	// links and empty folders no longer make two builds differ (R317)
	time.Sleep(1100 * time.Millisecond)
	again := build(t, dir, "1.0.0", BuildOptions{Platforms: []string{"linux/amd64"}, Out: filepath.Join(t.TempDir(), "out")})
	a, _ := os.ReadFile(filepath.Join(built.Dir, file.Name))
	b, err := os.ReadFile(filepath.Join(again.Dir, file.Name))
	if err != nil || !bytes.Equal(a, b) {
		t.Fatalf("%s differs between two builds a second apart: %v", file.Name, err)
	}
	if file.Unpacked != int64(len("#!/bin/sh\necho hello\n")+2*len("hello's readme\n")) {
		t.Fatalf("unpacked %d", file.Unpacked)
	}
	ctx := context.Background()
	out, _ := disk.Open(built.Dir)
	defer out.Close()
	archive, err := tar.Open(ctx, out, file.Name)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	hi, err := archive.Stat(ctx, "bin/hi")
	if err != nil || hi.Kind != vfs.LinkKind || hi.Target != "hello" {
		t.Fatalf("bin/hi: %+v %v", hi, err)
	}
	if !hi.Modified.Equal(published) {
		t.Errorf("a symlink carries %s, not the published time (tar.Times, R317)", hi.Modified)
	}
	empty, err := archive.Stat(ctx, "var/empty")
	if err != nil || empty.Kind != vfs.FolderKind {
		t.Fatalf("var/empty: %+v %v", empty, err)
	}
	if !empty.Modified.Equal(published) {
		t.Errorf("an empty folder carries %s, not the published time (tar.Times, R317)", empty.Modified)
	}
	readme, err := archive.Stat(ctx, "share/README")
	if err != nil || readme.Kind != vfs.FileKind || readme.Size != int64(len("hello's readme\n")) {
		t.Fatalf("share/README: %+v %v", readme, err)
	}
	if data, err := vfs.ReadFile(ctx, archive, "share/README"); err != nil || string(data) != "hello's readme\n" {
		t.Fatalf("share/README reads %q %v", data, err)
	}
}

func TestDistFoldersRefused(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks of a POSIX dist folder")
	}
	for name, make := range map[string]func(linux string) error{
		"an absolute link": func(linux string) error { return os.Symlink("/etc/passwd", filepath.Join(linux, "bin/passwd")) },
		"an escaping link": func(linux string) error { return os.Symlink("../../../../etc", filepath.Join(linux, "bin/etc")) },
		"a link escaping through another": func(linux string) error {
			if err := os.Symlink(".", filepath.Join(linux, "self")); err != nil {
				return err
			}
			return os.Symlink("self/..", filepath.Join(linux, "up"))
		},
		"a missing command": func(linux string) error { return os.Remove(filepath.Join(linux, "bin/hello")) },
		"a command not executable": func(linux string) error {
			return os.Chmod(filepath.Join(linux, "bin/hello"), 0o644)
		},
	} {
		dir := project(t)
		if err := make(filepath.Join(dir, "dist/linux-amd64")); err != nil {
			t.Fatal(err)
		}
		if err := Check(dir); !errors.Is(err, ErrSource) {
			t.Errorf("%s: check: %v", name, err)
		}
		if _, err := Build(context.Background(), BuildOptions{Dir: dir, Version: "1.0.0"}); err == nil {
			t.Errorf("%s: built", name)
		}
	}
}

func TestBuildRefusals(t *testing.T) {
	dir := project(t)
	for _, version := range []string{"", "1.0.", "../1", "CON", "1..0", "-1"} {
		if _, err := Build(context.Background(), BuildOptions{Dir: dir, Version: version}); err == nil {
			t.Errorf("the version %q built", version)
		}
	}
	if _, err := Build(context.Background(), BuildOptions{Dir: dir, Version: "1.0.0", Channels: []string{"nightly"}}); err == nil {
		t.Error("a channel the app has not")
	}
	if _, err := Build(context.Background(), BuildOptions{Dir: dir, Version: "2.0.0"}); err == nil || !strings.Contains(err.Error(), "## 2.0.0") {
		t.Errorf("a version without notes: %v", err)
	}
	write(t, filepath.Join(dir, SourceFile), proofOf(t, "example.com", newKeys(t).publisher.Public()), 0o644)
	if _, err := Build(context.Background(), BuildOptions{Dir: dir, Version: "1.0.0"}); err == nil || !strings.Contains(err.Error(), "proof file") {
		t.Errorf("a proof file as the source: %v", err)
	}
}

func TestPNGIconAndSeq(t *testing.T) {
	dir := project(t)
	write(t, filepath.Join(dir, "art/icon.png"), pngOf(t, 128, 128), 0o644)
	source := strings.Replace(testSource, "art/icon.svg", "art/icon.png", 1)
	write(t, filepath.Join(dir, SourceFile), []byte(source), 0o644)
	first := build(t, dir, "1.0.0", BuildOptions{})
	if icon := first.Release.Media.Icon; icon.Name != "icon-128.png" || icon.Width != 128 {
		t.Fatalf("the icon: %+v", icon)
	}
	again := build(t, dir, "1.0.0", BuildOptions{})
	next := build(t, dir, "1.1.0", BuildOptions{Channels: []string{"beta"}})
	if first.Release.Seq != 1 || again.Release.Seq != 1 || next.Release.Seq != 2 {
		t.Fatalf("seq %d %d %d", first.Release.Seq, again.Release.Seq, next.Release.Seq)
	}
	write(t, filepath.Join(dir, "art/icon.png"), pngOf(t, 128, 64), 0o644)
	if err := Check(dir); err == nil {
		t.Error("an icon not square")
	}
}

func TestSignAndVerify(t *testing.T) {
	k := newKeys(t)
	built := build(t, project(t), "1.0.0", BuildOptions{})
	if err := Verify(built.Dir, []sign.Public{k.publisher.Public()}); err == nil {
		t.Fatal("an unsigned build verified")
	}
	if err := Sign(built.Dir, k.publisher); err != nil {
		t.Fatal(err)
	}
	if err := Verify(built.Dir, []sign.Public{k.other.Public(), k.publisher.Public()}); err != nil {
		t.Fatal(err)
	}
	if err := Verify(built.Dir, []sign.Public{k.other.Public()}); !errors.Is(err, sign.ErrSignature) {
		t.Fatalf("verified by another key: %v", err)
	}
	icon := filepath.Join(built.Dir, "icon-256.png")
	data, _ := os.ReadFile(icon)
	data[len(data)-1] ^= 1
	write(t, icon, data, 0o644)
	if err := Verify(built.Dir, []sign.Public{k.publisher.Public()}); err == nil {
		t.Fatal("a changed picture verified")
	}
}

func TestProofAndRotation(t *testing.T) {
	k := newKeys(t)
	data := proofOf(t, "github.com/acme", k.publisher.Public())
	proof, err := format.ParseProof(data, "github.com/acme")
	if err != nil || len(proof.Keys) != 1 || proof.Keys[0].ID != k.publisher.ID {
		t.Fatalf("%+v %v", proof, err)
	}
	if _, err := ProofFile("acme", nil, "", []sign.Public{k.publisher.Public()}, published); err == nil {
		t.Fatal("a proof of a bad publisher")
	}
	doc, err := Rotation("github.com/acme", k.publisher, k.other, published)
	if err != nil {
		t.Fatal(err)
	}
	body, err := format.ParseRotation(doc, "github.com/acme")
	if err != nil || body.From != k.publisher.ID || body.To != k.other.ID {
		t.Fatalf("%+v %v", body, err)
	}
	if err := sign.Verify(k.publisher.Public(), sign.Rotation, doc.Signed, doc.Signature); err != nil {
		t.Fatal(err)
	}
}

// mirror serves a folder over https on 127.0.0.1 and points the
// project's URL templates at it; publish copies a build there.
type mirror struct {
	folder string
	server *httptest.Server
}

func newMirror(t testing.TB, dir string) *mirror {
	t.Helper()
	result := &mirror{folder: t.TempDir()}
	result.server = httptest.NewTLSServer(http.FileServer(http.Dir(result.folder)))
	t.Cleanup(result.server.Close)
	data, err := os.ReadFile(filepath.Join(dir, SourceFile))
	if err != nil {
		t.Fatal(err)
	}
	changed := strings.Replace(string(data), "https://dl.example.com/{app}/{version}/{file}", result.server.URL+"/{version}/{file}", 1)
	write(t, filepath.Join(dir, SourceFile), []byte(changed), 0o644)
	return result
}

func (thisRef *mirror) publish(t testing.TB, built Built) {
	t.Helper()
	for name := range releaseFiles(built.Release) {
		data, err := os.ReadFile(filepath.Join(built.Dir, name))
		if err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(thisRef.folder, built.Release.Version, name), data, 0o644)
	}
}

// release builds and signs a version of the project.
func release(t testing.TB, dir, version string, key sign.Secret, options BuildOptions) Built {
	t.Helper()
	built := build(t, dir, version, options)
	if err := Sign(built.Dir, key); err != nil {
		t.Fatal(err)
	}
	return built
}

func TestRegistry(t *testing.T) {
	ctx := context.Background()
	k := newKeys(t)
	dir := project(t)
	served := newMirror(t, dir)
	reg := newRegistry(t, k)
	proof := proofOf(t, "example.com", k.publisher.Public())
	first := release(t, dir, "1.0.0", k.publisher, BuildOptions{Registry: reg})
	served.publish(t, first)

	if err := Add(reg, first.Dir, AddOptions{Host: true, Now: later}); err == nil || !strings.Contains(err.Error(), "--proof") {
		t.Fatalf("a new publisher without a proof: %v", err)
	}
	if err := Add(reg, first.Dir, AddOptions{Proof: proof, Host: true, Now: later}); err != nil {
		t.Fatal(err)
	}
	if err := Add(reg, first.Dir, AddOptions{Now: later}); err == nil {
		t.Fatal("a version added twice")
	}
	if err := Approve(reg, "example.com/hello", "1.0.0", k.index, later); err == nil {
		t.Fatal("approved by an index key")
	}
	if err := Approve(reg, "example.com/hello", "1.0.0", k.approval, later); err != nil {
		t.Fatal(err)
	}
	if err := BuildIndex(reg, k.approval, IndexOptions{Now: later}); err == nil {
		t.Fatal("an index signed by an approval key")
	}
	if err := BuildIndex(reg, k.index, IndexOptions{Now: later}); err != nil {
		t.Fatal(err)
	}
	check := CheckOptions{Root: k.root.Public(), Files: true, Now: later.Add(time.Minute), Client: served.server.Client()}
	if err := CheckRegistry(ctx, reg, check); err != nil {
		t.Fatal(err)
	}
	// without the proof file, the keys the index vouches for check it
	check.Proofs = map[string][]byte{}
	if err := CheckRegistry(ctx, reg, check); err != nil {
		t.Fatalf("checked with the vouched keys: %v", err)
	}
	check.Proofs = nil
	body := readIndex(t, reg)
	if body.Serial != 1 || body.Expiry != "168h" || len(body.Apps) != 1 || body.Apps[0].Latest["stable"].Version != "1.0.0" || len(body.Publishers) != 1 {
		t.Fatalf("the index: %+v", body)
	}
	if keys := body.Publishers[0].Keys; len(keys) != 1 || keys[0].ID != k.publisher.ID || keys[0].Public != sign.FormatPublic(k.publisher.Public().Key) {
		t.Fatalf("the index vouches for %+v", keys)
	}
	listing := readListing(t, reg, body.Listing)
	app := listing.Apps[0]
	if !app.Approved["stable"] || app.Icon == nil || app.Sizes["stable"]["linux/amd64"] != first.Release.Platforms["linux/amd64"].File.Size || app.IconURLs[0] != "files/example.com/hello/1.0.0/icon-256.png" {
		t.Fatalf("the listing: %+v", app)
	}

	// a second version, on beta, its seq from the registry
	second := release(t, dir, "1.1.0", k.publisher, BuildOptions{Registry: reg, Channels: []string{"beta"}})
	served.publish(t, second)
	if second.Release.Seq != 2 {
		t.Fatalf("seq %d", second.Release.Seq)
	}
	if _, err := Build(ctx, BuildOptions{Dir: dir, Version: "1.0.0", Registry: reg}); err == nil {
		t.Fatal("a version the registry has, built again for it")
	}
	if err := Add(reg, second.Dir, AddOptions{Now: later}); err != nil {
		t.Fatal(err)
	}
	if err := Yank(reg, "example.com/hello", "1.0.0", format.Text{"en": "Broken"}, later); err != nil {
		t.Fatal(err)
	}
	if err := Yank(reg, "example.com/hello", "3.0.0", format.Text{"en": "Broken"}, later); err == nil {
		t.Fatal("a version not there yanked")
	}
	if err := BuildIndex(reg, k.index, IndexOptions{Now: later.Add(time.Minute)}); err != nil {
		t.Fatal(err)
	}
	body = readIndex(t, reg)
	if body.Serial != 2 || len(body.Yanked) != 1 || body.Apps[0].Latest["beta"].Version != "1.1.0" {
		t.Fatalf("the index: %+v", body)
	}
	if _, ok := body.Apps[0].Latest["stable"]; ok {
		t.Fatalf("a yanked version is latest: %+v", body.Apps[0].Latest)
	}
	if err := CheckRegistry(ctx, reg, check); err != nil {
		t.Fatal(err)
	}
	// a seq not growing
	old := release(t, dir, "0.9.0", k.publisher, BuildOptions{Seq: 2, Out: filepath.Join(t.TempDir(), "out")})
	if err := Add(reg, old.Dir, AddOptions{Now: later}); err == nil || !strings.Contains(err.Error(), "not higher") {
		t.Fatalf("a seq not growing: %v", err)
	}
	// revocations reach the index
	if err := RevokeVersion(reg, "example.com/hello", "1.1.0", format.Text{"en": "Dangerous"}, later); err != nil {
		t.Fatal(err)
	}
	if err := RevokeKey(reg, "example.com", k.other.ID, published, format.Text{"en": "Stolen"}); err != nil {
		t.Fatal(err)
	}
	if err := BuildIndex(reg, k.index, IndexOptions{Now: later.Add(2 * time.Minute)}); err != nil {
		t.Fatal(err)
	}
	body = readIndex(t, reg)
	if len(body.Revoked.Versions) != 1 || len(body.Revoked.Keys) != 1 || len(body.Apps[0].Latest) != 0 {
		t.Fatalf("the index: %+v", body)
	}
	// the hash-named files of the indexes of the last expiry period are kept
	if err := BuildIndex(reg, k.index, IndexOptions{Now: later.Add(200 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	listings, _ := filepath.Glob(filepath.Join(reg, "listing.*.json"))
	if len(listings) != 1 {
		t.Fatalf("listings kept past the expiry period: %v", listings)
	}
}

func TestAddRefusals(t *testing.T) {
	k := newKeys(t)
	dir := project(t)
	signedByOther := release(t, dir, "1.0.0", k.other, BuildOptions{})
	cases := map[string]struct {
		proof   []byte
		prepare func(reg string)
		want    string
	}{
		"another key": {proof: proofOf(t, "example.com", k.publisher.Public()), want: "not in"},
		"a retired key": {proof: func() []byte {
			var proof format.Proof
			if err := format.Decode("proof", proofOf(t, "example.com", k.publisher.Public(), k.other.Public()), &proof); err != nil {
				t.Fatal(err)
			}
			proof.Keys[1].Retired = "2026-11-17T00:00:00Z"
			data, _ := format.Encode(proof)
			return data
		}(), want: "retired"},
		"a key the publisher revoked": {proof: func() []byte {
			var proof format.Proof
			if err := format.Decode("proof", proofOf(t, "example.com", k.other.Public()), &proof); err != nil {
				t.Fatal(err)
			}
			proof.Revoked = []format.RevokedOwn{{ID: k.other.ID, CompromisedSince: "2026-11-01T00:00:00Z"}}
			data, _ := format.Encode(proof)
			return data
		}(), want: "revoked by its publisher"},
		"a key the registry revoked": {proof: proofOf(t, "example.com", k.other.Public()), prepare: func(reg string) {
			if err := RevokeKey(reg, "example.com", k.other.ID, published, format.Text{"en": "Stolen"}); err != nil {
				t.Fatal(err)
			}
		}, want: "revoked in this registry"},
		"a proof of another publisher": {proof: proofOf(t, "example.org", k.other.Public()), want: "proof.publisher"},
	}
	for name, each := range cases {
		reg := newRegistry(t, k)
		if each.prepare != nil {
			each.prepare(reg)
		}
		if err := Add(reg, signedByOther.Dir, AddOptions{Proof: each.proof, Now: later}); err == nil || !strings.Contains(err.Error(), each.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// a tampered archive
	good := release(t, dir, "1.0.0", k.publisher, BuildOptions{Out: filepath.Join(t.TempDir(), "out")})
	archive := filepath.Join(good.Dir, good.Release.Platforms["windows/amd64"].File.Name)
	data, _ := os.ReadFile(archive)
	data[len(data)/2] ^= 0xff
	write(t, archive, data, 0o644)
	reg := newRegistry(t, k)
	if err := Add(reg, good.Dir, AddOptions{Proof: proofOf(t, "example.com", k.publisher.Public()), Now: later}); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("a tampered archive: %v", err)
	}
}

func TestCheckRegistryRefusals(t *testing.T) {
	ctx := context.Background()
	k := newKeys(t)
	dir := project(t)
	served := newMirror(t, dir)
	reg := newRegistry(t, k)
	built := release(t, dir, "1.0.0", k.publisher, BuildOptions{})
	served.publish(t, built)
	if err := Add(reg, built.Dir, AddOptions{Proof: proofOf(t, "example.com", k.publisher.Public()), Host: true, Now: later}); err != nil {
		t.Fatal(err)
	}
	if err := BuildIndex(reg, k.index, IndexOptions{Now: later, Expiry: 24 * time.Hour}); err != nil {
		t.Fatal(err)
	}
	check := CheckOptions{Root: k.root.Public(), Files: true, Now: later.Add(time.Minute), Client: served.server.Client()}
	if err := CheckRegistry(ctx, reg, check); err != nil {
		t.Fatal(err)
	}
	if err := CheckRegistry(ctx, reg, CheckOptions{Root: k.other.Public(), Now: check.Now}); !errors.Is(err, registry.ErrTrust) {
		t.Errorf("a wrong root: %v", err)
	}
	if err := CheckRegistry(ctx, reg, CheckOptions{Root: k.root.Public(), Now: later.Add(25 * time.Hour)}); !errors.Is(err, registry.ErrExpired) {
		t.Errorf("an expired index: %v", err)
	}
	if err := CheckRegistry(ctx, reg, CheckOptions{Root: k.root.Public(), Now: check.Now, Proofs: map[string][]byte{"example.com": proofOf(t, "example.com", k.other.Public())}}); !errors.Is(err, ErrCheck) {
		t.Errorf("signatures by a key not in the proof: %v", err)
	}
	// a tampered archive, found with Files
	archive := filepath.Join(reg, "files/example.com/hello/1.0.0", built.Release.Platforms["linux/amd64"].File.Name)
	data, _ := os.ReadFile(archive)
	keep := bytes.Clone(data)
	data[len(data)/2] ^= 0xff
	write(t, archive, data, 0o644)
	if err := CheckRegistry(ctx, reg, CheckOptions{Root: k.root.Public(), Now: check.Now}); err != nil {
		t.Errorf("without Files, the archives are not read: %v", err)
	}
	if err := CheckRegistry(ctx, reg, check); !errors.Is(err, ErrCheck) || !strings.Contains(err.Error(), "linux-amd64") {
		t.Errorf("a tampered archive: %v", err)
	}
	write(t, archive, keep, 0o644)
	mirrored := filepath.Join(served.folder, "1.0.0", "icon-256.png")
	write(t, mirrored, []byte("not the icon"), 0o644)
	if err := CheckRegistry(ctx, reg, check); !errors.Is(err, ErrCheck) || !strings.Contains(err.Error(), "icon-256.png at https://127.0.0.1") {
		t.Errorf("a wrong file on the mirror: %v", err)
	}
	served.publish(t, built)
	// a tampered manifest
	body := readIndex(t, reg)
	manifest := filepath.Join(reg, filepath.FromSlash(body.Apps[0].Manifest.Path))
	data, _ = os.ReadFile(manifest)
	write(t, manifest, bytes.Replace(data, []byte(`"Says hello"`), []byte(`"Says hi!!"`), 1), 0o644)
	if err := CheckRegistry(ctx, reg, check); !errors.Is(err, ErrCheck) || !strings.Contains(err.Error(), registry.ErrHash.Error()) {
		t.Errorf("a tampered manifest: %v", err)
	}
}

func FuzzParseSource(f *testing.F) {
	f.Add([]byte(testSource))
	if data, err := os.ReadFile("../../docs/registry-examples/authoring/appkatalog-app.json"); err == nil {
		f.Add(data)
	}
	f.Add([]byte(`{"kind":"appkatalog/source","schema":1}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		source, err := ParseSource(data)
		if err != nil {
			return
		}
		// what is accepted names its platforms' folders and archives safely
		for _, platform := range source.Platforms {
			if format.CheckSafePath("dist", source.DistFolder(platform)) != nil {
				t.Fatalf("an unsafe dist folder accepted: %q", source.DistFolder(platform))
			}
			if format.CheckFileName("archive", source.ArchiveName("1.0.0", platform)) != nil {
				t.Fatalf("an unsafe archive name: %q", source.ArchiveName("1.0.0", platform))
			}
		}
	})
}

func FuzzChangelogSection(f *testing.F) {
	f.Add([]byte(testChangelog), "1.0.0")
	f.Add([]byte("## 1\n## 1\n```\n## 2\n"), "2")
	f.Fuzz(func(t *testing.T, data []byte, version string) {
		section, found := ChangelogSection(data, version)
		if !found && section != "" {
			t.Fatal("a section without its heading")
		}
		if len(section) > len(data) {
			t.Fatal("a section longer than the file")
		}
	})
}
