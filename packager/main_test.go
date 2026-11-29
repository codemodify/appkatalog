package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func call(t *testing.T, want int, args ...string) string {
	t.Helper()
	var stdout, stderr bytes.Buffer
	if status := run(args, &stdout, &stderr); status != want {
		t.Fatalf("%s: status %d, not %d\n%s%s", strings.Join(args, " "), status, want, stdout.String(), stderr.String())
	}
	if want != 0 && stderr.Len() == 0 {
		t.Fatalf("%s: failed without a word", strings.Join(args, " "))
	}
	return stdout.String()
}

func put(t *testing.T, path string, data string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), mode); err != nil {
		t.Fatal(err)
	}
}

// newKey makes a key file and gives its public key.
func newKey(t *testing.T, path string, more ...string) (string, string) {
	t.Helper()
	out := call(t, 0, append([]string{"key", "new", "--out", path}, more...)...)
	public, rest, _ := strings.Cut(out, "\n")
	if !strings.Contains(public, ":ed25519:") {
		t.Fatalf("key new printed %q", out)
	}
	return public, rest
}

// TestLists: a list flag given several times is one flag of its values, a
// line apart; the operands are cliflags' positional arguments (R144) and
// stay where they are.
func TestLists(t *testing.T) {
	cases := []struct{ in, want []string }{
		{[]string{"registry", "add", "site", "out/1.0", "--host"}, []string{"registry", "add", "site", "out/1.0", "--host"}},
		{[]string{"build", "--version", "1.0", "--channel", "beta", "app", "--channel=stable"}, []string{"build", "--version", "1.0", "--channel=beta\nstable", "app"}},
		{[]string{"registry", "keyring", "site", "--index", "a", "--approval", "b", "--index", "c"}, []string{"registry", "keyring", "site", "--index=a\nc", "--approval=b"}},
		{[]string{"verify", "b", "--", "--key"}, []string{"verify", "b", "--", "--key"}},
		{[]string{"registry"}, []string{"registry"}},
		{[]string{"key", "new", "--out=k"}, []string{"key", "new", "--out=k"}},
	}
	for _, each := range cases {
		if got := joinLists(each.in); !slices.Equal(got, each.want) {
			t.Errorf("%q: %q", each.in, got)
		}
	}
}

func TestUsage(t *testing.T) {
	if out := call(t, 0, "--version"); !strings.HasPrefix(out, name+" ") {
		t.Fatalf("--version: %q", out)
	}
	if out := call(t, 0, "help"); !strings.Contains(out, "registry") {
		t.Fatalf("help: %q", out)
	}
	call(t, 0, "registry", "add", "help")
	call(t, 2, "registry")
	if out := call(t, 0, "registry", "add", "help"); !strings.Contains(out, "<dir> <build>") || !strings.Contains(out, "Arguments") {
		t.Fatalf("registry add help: %s", out)
	}
	if out := call(t, 0, "init", "help"); !strings.Contains(out, "[<dir>]") {
		t.Fatalf("init help: %s", out)
	}
	call(t, 2, "check", "--nonsense")
	call(t, 2, "check", "a", "b")
	call(t, 2, "build", t.TempDir())
	call(t, 2, "sign", t.TempDir())
	call(t, 2, "release", "--version", "1.0.0", "--store", "https://appkatalog.net")
	call(t, 1, "check", t.TempDir())
}

func TestTheWholeFlow(t *testing.T) {
	work := t.TempDir()
	app := filepath.Join(work, "hello")
	call(t, 0, "init", app, "--app", "example.com/hello", "--platforms", "linux/amd64", "--platforms", "windows/amd64")
	call(t, 1, "check", app) // the dist folders are empty
	put(t, filepath.Join(app, "dist/linux-amd64/bin/hello"), "#!/bin/sh\necho hello\n", 0o755)
	put(t, filepath.Join(app, "dist/windows-amd64/bin/hello.exe"), "MZ stand-in", 0o755)
	call(t, 0, "check", app)

	publisher, proof := newKey(t, filepath.Join(work, "publisher.key"), "--publisher", "example.com", "--name", "Example")
	at := strings.Index(proof, "\n{") // after the comment lines
	proof = proof[at+1:]
	if at < 0 || !strings.Contains(proof, `"appkatalog/publisher"`) {
		t.Fatalf("the proof: %q", proof)
	}
	put(t, filepath.Join(work, "appkatalog.json"), proof, 0o644)
	other, _ := newKey(t, filepath.Join(work, "other.key"))
	root, _ := newKey(t, filepath.Join(work, "root.key"))
	index, _ := newKey(t, filepath.Join(work, "index.key"))
	approval, _ := newKey(t, filepath.Join(work, "approval.key"))

	call(t, 0, "build", app, "--version", "1.0.0")
	built := filepath.Join(app, "out/1.0.0")
	call(t, 2, "verify", built)
	call(t, 1, "verify", built, "--key", publisher) // not signed yet
	call(t, 0, "sign", built, "--key", filepath.Join(work, "publisher.key"))
	call(t, 0, "verify", built, "--key", publisher)
	call(t, 0, "verify", built, "--proof", filepath.Join(work, "appkatalog.json"))
	call(t, 1, "verify", built, "--key", other)

	site := filepath.Join(work, "site")
	call(t, 2, "registry", "init", site, "--url", site) // without the ID
	call(t, 0, "registry", "init", site, "registry.example.com", "--url", site)
	call(t, 0, "registry", "keyring", site, "--root", filepath.Join(work, "root.key"), "--index", index, "--approval", approval)
	call(t, 1, "registry", "add", site, built, "--host") // a new publisher without its proof
	call(t, 0, "registry", "add", site, built, "--proof", filepath.Join(work, "appkatalog.json"), "--host")
	call(t, 1, "registry", "approve", site, "example.com/hello@1.0.0", "--key", filepath.Join(work, "index.key"))
	call(t, 0, "registry", "approve", site, "example.com/hello@1.0.0", "--key", filepath.Join(work, "approval.key"))
	data, err := os.ReadFile(filepath.Join(work, "index.key"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("AK_TEST_INDEX_KEY", string(data))
	call(t, 0, "registry", "build", site, "--index-key-env", "AK_TEST_INDEX_KEY")
	call(t, 0, "registry", "check", site, "--root", root, "--files")
	call(t, 1, "registry", "check", site, "--root", other)

	// the next version in one step, into the self-hosted registry
	call(t, 0, "release", app, "--version", "1.1.0", "--key", filepath.Join(work, "publisher.key"), "--to", site, "--index-key", filepath.Join(work, "index.key"))
	call(t, 0, "registry", "check", site, "--root", root, "--files", "--proof", filepath.Join(work, "appkatalog.json"))
	// remove (the owner, 2026-11-23): 1.1.0 is the only release left in
	// stable once 1.0.0 goes, so it refuses without --force
	call(t, 1, "registry", "remove", site, "example.com/hello@9.9.9")
	call(t, 0, "registry", "remove", site, "example.com/hello@1.0.0")
	if _, err := os.Stat(filepath.Join(site, "files", "example.com", "hello", "1.0.0")); !os.IsNotExist(err) {
		t.Fatalf("1.0.0's hosted files left: %v", err)
	}
	call(t, 1, "registry", "remove", site, "example.com/hello@1.1.0")
	call(t, 0, "registry", "build", site, "--index-key", filepath.Join(work, "index.key"))
	call(t, 0, "registry", "check", site, "--root", root, "--files", "--proof", filepath.Join(work, "appkatalog.json"))
	call(t, 1, "registry", "yank", site, "example.com/hello@1.0.0", "--reason", "Broken") // gone, not yanked
	call(t, 0, "registry", "yank", site, "example.com/hello@1.1.0", "--reason", "Broken")
	call(t, 0, "registry", "revoke-key", site, "example.com", "5be1c0de44a1f2e9", "--since", "2026-10-30T00:00:00Z", "--reason", "Stolen")
	call(t, 0, "registry", "build", site, "--index-key", filepath.Join(work, "index.key"))
	call(t, 0, "registry", "check", site, "--root", root)

	call(t, 0, "key", "rotate", "--old", filepath.Join(work, "publisher.key"), "--new", filepath.Join(work, "other.key"), "--publisher", "example.com")
	if runtime.GOOS != "windows" {
		if err := os.Chmod(filepath.Join(work, "other.key"), 0o644); err != nil {
			t.Fatal(err)
		}
		call(t, 1, "sign", built, "--key", filepath.Join(work, "other.key")) // a key file others may read
	}
}

// TestProofPlaces: key new --also lists further places in the proof file
// and says where each is published; key proof adds and drops places in
// place; a place that is not a domain or a forge account, or is the
// publisher itself, is refused (spec 3.2a).
func TestProofPlaces(t *testing.T) {
	work := t.TempDir()
	_, out := newKey(t, filepath.Join(work, "p.key"), "--publisher", "example.com", "--also", "github.com/example", "--also", "docs.example.com")
	for _, want := range []string{
		"https://example.com/.well-known/appkatalog.json  (example.com: the proof location)",
		"https://raw.githubusercontent.com/example/wellknown/HEAD/appkatalog.json  (github.com/example: a further place, the file appkatalog.json in its repository example/wellknown, default branch)",
		"https://docs.example.com/.well-known/appkatalog.json  (docs.example.com: a further place)",
		`"also": [`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("key new: no %q in\n%s", want, out)
		}
	}
	proof := filepath.Join(work, "appkatalog.json")
	put(t, proof, out[strings.Index(out, "\n{")+1:], 0o644)
	out = call(t, 0, "key", "proof", proof, "--also", "codeberg.org/example", "--also", "gitlab.com/acme/tools", "--drop", "docs.example.com")
	if !strings.Contains(out, "https://gitlab.com/acme/tools/wellknown/-/raw/HEAD/appkatalog.json") || strings.Contains(out, "docs.example.com") {
		t.Errorf("key proof: %s", out)
	}
	data, _ := os.ReadFile(proof)
	if !strings.Contains(string(data), "\"github.com/example\",\n\t\t\"codeberg.org/example\",\n\t\t\"gitlab.com/acme/tools\"") {
		t.Errorf("the places in order: %s", data)
	}
	call(t, 1, "key", "proof", proof, "--also", "example.com")
	call(t, 1, "key", "proof", proof, "--also", "https://example.org/")
	call(t, 1, "key", "proof", proof, "--drop", "example.org")
	call(t, 2, "key", "new", "--also", "example.org")
	if after, _ := os.ReadFile(proof); !bytes.Equal(after, data) {
		t.Error("a refused change was written")
	}
	call(t, 0, "key", "proof", proof, "--drop", "github.com/example", "--drop", "codeberg.org/example", "--drop", "gitlab.com/acme/tools")
	if data, _ := os.ReadFile(proof); strings.Contains(string(data), "also") {
		t.Errorf("no places left, the member stays: %s", data)
	}
}
