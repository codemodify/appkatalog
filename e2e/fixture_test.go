package e2e

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/codemodify/appkatalog/internal/format"
	"github.com/codemodify/appkatalog/internal/pack"
	"github.com/codemodify/appkatalog/internal/registry"
	"github.com/codemodify/appkatalog/internal/sign"
	xz "goframework.io/codecs-compress-xz"
)

// world is a publisher and a company's static registry, made with the
// packager's library: the keys, the registry folder (served as file://),
// and the apps' sources.
type world struct {
	t                       testing.TB
	dir, reg, url           string
	publisher               sign.Secret
	proof                   []byte
	root, index, approval   sign.Secret
	now                     time.Time
	publisherID, registryID string
}

func newWorld(t testing.TB) *world {
	t.Helper()
	w := &world{t: t, dir: t.TempDir(), publisherID: "example.com", registryID: "test.example", now: time.Now().UTC().Truncate(time.Second)}
	w.reg = filepath.Join(w.dir, "registry")
	var err error
	if w.url, err = registry.FileURL(w.reg); err != nil {
		t.Fatal(err)
	}
	for _, key := range []*sign.Secret{&w.publisher, &w.root, &w.index, &w.approval} {
		if *key, err = sign.Generate(); err != nil {
			t.Fatal(err)
		}
	}
	if w.proof, err = pack.ProofFile(w.publisherID, format.Text{"en": "Example"}, "https://example.com", []sign.Public{w.publisher.Public()}, w.now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	must(t, pack.InitRegistry(w.reg, pack.RegistryInfo{ID: w.registryID, Name: format.Text{"en": "Test"}, URL: w.url}))
	must(t, pack.Keyring(w.reg, w.root, []sign.Public{w.index.Public()}, []sign.Public{w.approval.Public()}, w.now.Add(-time.Hour), 365*24*time.Hour))
	return w
}

func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// app describes a fixture app's release.
type app struct {
	name, version string
	seq           int64
	channels      []string // the release's channels; the app's are stable, beta
	// output is what its command prints (a shell script).
	output string
	menu   bool
}

// release builds, signs and returns out/<version> for an app.
func (thisRef *world) release(a app) string {
	t := thisRef.t
	t.Helper()
	src := filepath.Join(thisRef.dir, "src", a.name)
	if _, err := os.Stat(filepath.Join(src, pack.SourceFile)); err != nil {
		must(t, pack.Init(src, thisRef.publisherID+"/"+a.name, []string{"linux/amd64", "linux/arm64", "freebsd/amd64", "darwin/arm64"}))
		var source map[string]any
		data, _ := os.ReadFile(filepath.Join(src, pack.SourceFile))
		must(t, json.Unmarshal(data, &source))
		source["channels"] = []string{"stable", "beta"}
		source["title"] = map[string]string{"en": "App " + a.name}
		source["data"] = map[string][]string{"*": {"{home}/.config/" + a.name}}
		command := map[string]any{"name": a.name, "main": true, "path": map[string]string{"linux": "bin/" + a.name, "freebsd": "bin/" + a.name, "darwin": "bin/" + a.name}}
		if a.menu {
			command["menu"] = map[string]any{"title": map[string]string{"en": "App " + a.name, "de": "Anwendung " + a.name}, "icon": "icon", "categories": []string{"Utility"}}
			source["media"] = map[string]any{"icon": "art/icon.png"}
			must(t, os.MkdirAll(filepath.Join(src, "art"), 0o755))
			must(t, os.WriteFile(filepath.Join(src, "art", "icon.png"), iconPNG(), 0o644))
		}
		source["commands"] = []any{command}
		data, _ = json.MarshalIndent(source, "", "\t")
		must(t, os.WriteFile(filepath.Join(src, pack.SourceFile), data, 0o644))
	}
	output := a.output
	if output == "" {
		output = a.name + " " + a.version
	}
	for _, platform := range []string{"linux-amd64", "linux-arm64", "freebsd-amd64", "darwin-arm64"} {
		bin := filepath.Join(src, "dist", platform, "bin")
		must(t, os.MkdirAll(bin, 0o755))
		must(t, os.WriteFile(filepath.Join(bin, a.name), []byte("#!/bin/sh\necho \""+output+" $*\"\n"), 0o755))
	}
	channels := a.channels
	if channels == nil {
		channels = []string{"stable"}
	}
	built, err := pack.Build(context.Background(), pack.BuildOptions{Dir: src, Version: a.version, Seq: a.seq, Channels: channels, Published: thisRef.now})
	must(t, err)
	must(t, pack.Sign(built.Dir, thisRef.publisher))
	return built.Dir
}

// publish adds builds to the registry and builds its index.
func (thisRef *world) publish(outs ...string) {
	thisRef.t.Helper()
	for _, out := range outs {
		must(thisRef.t, pack.Add(thisRef.reg, out, pack.AddOptions{Proof: thisRef.proof, Host: true, Now: thisRef.now}))
	}
	thisRef.build()
}

// build signs a new index (the serial grows).
func (thisRef *world) build() {
	thisRef.t.Helper()
	must(thisRef.t, pack.BuildIndex(thisRef.reg, thisRef.index, pack.IndexOptions{Now: thisRef.now}))
}

// rootKey is the registry's root key as users give it.
func (thisRef *world) rootKey() string { return thisRef.root.Public().String() }

// publisherKey is the publisher's key as users pin it.
func (thisRef *world) publisherKey() string { return thisRef.publisher.Public().String() }

// iconPNG is a 64x64 red square.
func iconPNG() []byte {
	picture := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := range 64 {
		for x := range 64 {
			picture.SetNRGBA(x, y, color.NRGBA{R: 200, G: 40, B: 40, A: 255})
		}
	}
	var out bytes.Buffer
	png.Encode(&out, picture)
	return out.Bytes()
}

// entry is a tar entry for a crafted archive.
type entry struct {
	name, target string
	kind         byte
	body         string
	mode         int64
	size         int64 // a file's size when body is empty: zeros
}

// craftedArchive is a tar.xz with exactly the entries given (what the
// packager would refuse to make).
func craftedArchive(t testing.TB, entries []entry) []byte {
	t.Helper()
	var plain bytes.Buffer
	writer := tar.NewWriter(&plain)
	for _, each := range entries {
		header := &tar.Header{Name: each.name, Typeflag: each.kind, Mode: each.mode, Linkname: each.target, ModTime: time.Unix(1700000000, 0)}
		if header.Mode == 0 {
			header.Mode = 0o755
		}
		switch each.kind {
		case tar.TypeReg:
			header.Size = int64(len(each.body))
			if each.body == "" {
				header.Size = each.size
			}
		}
		must(t, writer.WriteHeader(header))
		if each.kind == tar.TypeReg {
			if each.body != "" {
				writer.Write([]byte(each.body))
			} else {
				writer.Write(make([]byte, each.size))
			}
		}
	}
	must(t, writer.Close())
	var compressed bytes.Buffer
	compressor, err := xz.NewWriter(&compressed)
	must(t, err)
	_, err = compressor.Write(plain.Bytes())
	must(t, err)
	must(t, compressor.Close())
	return compressed.Bytes()
}

// crafted writes a signed out/<version> by hand around an archive: the
// release record says unpacked, the archive is what it is.
func (thisRef *world) crafted(name, version string, seq int64, archive []byte, unpacked int64, command string) string {
	t := thisRef.t
	t.Helper()
	out := filepath.Join(thisRef.dir, "crafted", name, version)
	must(t, os.MkdirAll(out, 0o755))
	id := thisRef.publisherID + "/" + name
	file := fmt.Sprintf("%s-%s-linux-amd64.tar.xz", name, version)
	must(t, os.WriteFile(filepath.Join(out, file), archive, 0o644))
	sum := sha256.Sum256(archive)
	if command == "" {
		command = "bin/" + name
	}
	release := format.Release{Kind: format.KindRelease, App: id, Version: version, Seq: seq, Channels: []string{"stable"},
		Published: thisRef.now.Format(time.RFC3339),
		Platforms: map[string]format.Platform{"linux/amd64": {File: format.File{Name: file, Format: format.TarXz, Size: int64(len(archive)),
			SHA256: hex.EncodeToString(sum[:]), Unpacked: unpacked}}},
		Commands: []format.Command{{Name: name, Main: true, Path: map[string]string{"linux": command}}}}
	record := format.AppRecord{Kind: format.KindApp, ID: id, Publisher: format.Publisher{ID: thisRef.publisherID, Name: format.Text{"en": "Example"}},
		Title: format.Text{"en": name}, Summary: format.Text{"en": "A crafted app"}, Channels: []string{"stable", "beta"}}
	for _, each := range []struct {
		file, sig, purpose string
		value              any
	}{{pack.ReleaseFile, pack.ReleaseSigFile, sign.Release, release}, {pack.AppFile, pack.AppSigFile, sign.App, record}} {
		data, signature, err := sign.SignValue(thisRef.publisher, each.purpose, each.value)
		must(t, err)
		must(t, os.WriteFile(filepath.Join(out, each.file), data, 0o644))
		sig, _ := json.Marshal(signature)
		must(t, os.WriteFile(filepath.Join(out, each.sig), sig, 0o644))
	}
	return out
}
