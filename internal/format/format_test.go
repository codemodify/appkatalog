package format

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const examples = "../../docs/registry-examples"

func read(t testing.TB, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(examples, name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestTheExamplesParse(t *testing.T) {
	_, body, err := ParseIndex(read(t, "index.json"))
	if err != nil {
		t.Fatal(err)
	}
	if body.Registry.ID != "appkatalog.net" || len(body.Apps) != 2 || body.Serial != 18342 {
		t.Fatalf("the index: %+v", body)
	}
	// the registry vouches for the publishers' keys (owner, after M1):
	// the public keys and the rotations, each key's ID the one its key gives
	if len(body.Publishers) != 2 || len(body.Publishers[0].Keys) != 2 || body.Publishers[0].Keys[0].Public == "" || len(body.Publishers[0].Rotations) != 1 {
		t.Fatalf("the index's publishers: %+v", body.Publishers)
	}
	for _, change := range []func(map[string]any){
		func(p map[string]any) { p["keys"].([]any)[0].(map[string]any)["id"] = "0123456789abcdef" },
		func(p map[string]any) { p["keys"].([]any)[0].(map[string]any)["public"] = "ed25519:AAAA" },
		func(p map[string]any) { p["keys"] = []any{} },
		func(p map[string]any) { p["keys"] = []any{"f7c94b66862ac0c9"} },
		func(p map[string]any) {
			p["rotations"].([]any)[0].(map[string]any)["signed"].(map[string]any)["publisher"] = "other.net"
		},
		func(p map[string]any) { p["checked"] = "yesterday" },
	} {
		var index map[string]any
		if err := json.Unmarshal(read(t, "index.json"), &index); err != nil {
			t.Fatal(err)
		}
		signed := index["signed"].(map[string]any)
		change(signed["publishers"].([]any)[0].(map[string]any))
		data, _ := json.Marshal(signed)
		var changed IndexBody
		err := signedMember("index.signed", data, &changed)
		if err == nil {
			err = CheckIndexBody(changed)
		}
		if !errors.Is(err, ErrInvalid) {
			t.Fatalf("a vouched publisher changed: %v", err)
		}
	}
	if _, err := ParseListing(read(t, "listing.json")); err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseManifest(read(t, "apps/codemodify.net/commander.json"), "codemodify.net/commander")
	if err != nil {
		t.Fatal(err)
	}
	if len(parsed.Releases) != 2 || parsed.Releases[1].Version != "2026.11.18" || parsed.Releases[0].MainCommand().Name != "commander" {
		t.Fatalf("the manifest: %+v", parsed.Releases)
	}
	if path := parsed.Releases[0].Commands[0].PathFor("windows", "amd64"); path != "bin/commander-gui.exe" {
		t.Fatalf("the Windows path: %q", path)
	}
	if _, err := ParseManifest(read(t, "apps/codemodify.net/commander.json"), "codemodify.net/other"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a manifest at another app's place: %v", err)
	}
	if _, err := ParseProof(read(t, "proofs/codemodify.net/.well-known/appkatalog.json"), "codemodify.net"); err != nil {
		t.Fatal(err)
	}
	proof, err := ParseProof(read(t, "proofs/github.com/acme/wellknown/appkatalog.json"), "github.com/acme")
	if err != nil || len(proof.Revoked) != 1 {
		t.Fatalf("acme's proof: %v", err)
	}
	if _, err := ParseProof(read(t, "proofs/github.com/acme/wellknown/appkatalog.json"), "github.com/other"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a proof for another publisher: %v", err)
	}
	if _, err := ParseProof(read(t, "authoring/appkatalog-app.json"), "codemodify.net"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("the authoring file taken as a proof: %v", err)
	}
}

func TestIDs(t *testing.T) {
	for id, publisher := range map[string]string{
		"codemodify.net/commander":        "codemodify.net",
		"github.com/codemodify/commander": "github.com/codemodify",
		"gitlab.com/acme/tools/grep2":     "gitlab.com/acme/tools",
		"codeberg.org/ana/notes":          "codeberg.org/ana",
	} {
		got, _, err := SplitAppID(id)
		if err != nil || got != publisher {
			t.Errorf("%s: %q, %v", id, got, err)
		}
	}
	for _, id := range []string{"commander", "github.com/commander", "example.com/a/b", "Codemodify.net/x",
		"codemodify.net/Commander", "codemodify.net/com_mander", "localhost/x", "1.2.3.4/x", "codemodify.net:80/x",
		"github.com/a/b/c", "codemodify.net/", "/x", "codemodify..net/x", "github.com/../x", "gitlab.com/a/../b/c"} {
		if err := CheckAppID(id); err == nil {
			t.Errorf("%q passed", id)
		}
	}
	if proof, _ := ProofURL("github.com/codemodify"); proof != "https://raw.githubusercontent.com/codemodify/wellknown/HEAD/appkatalog.json" {
		t.Errorf("github's proof: %s", proof)
	}
	if proof, _ := ProofURL("codemodify.net"); proof != "https://codemodify.net/.well-known/appkatalog.json" {
		t.Errorf("a domain's proof: %s", proof)
	}
}

func TestVersionsAndCommands(t *testing.T) {
	for _, good := range []string{"1.0", "2026.11.18", "v1.2.3-rc.1+build", "A1"} {
		if err := CheckVersion(good); err != nil {
			t.Errorf("%q: %v", good, err)
		}
	}
	for _, bad := range []string{"", ".1", "1.", "1..2", "../x", "a/b", "CON", "con.1", "Nul", "COM1", "lpt9.x", "a b", "-1", strings.Repeat("1", 65), "1\\2"} {
		if CheckVersion(bad) == nil {
			t.Errorf("version %q passed", bad)
		}
	}
	for _, bad := range []string{"appk", "appkatalog", "appkatalog-gui", "Cmd", "cmd.", "aux", "../x", "a/b"} {
		if CheckCommandName(bad) == nil {
			t.Errorf("command %q passed", bad)
		}
	}
}

func TestSafePaths(t *testing.T) {
	for _, good := range []string{"bin/app", "a/b.c/d", "bin/app.exe", "dir/file name.txt"} {
		if err := CheckSafePath("p", good); err != nil {
			t.Errorf("%q: %v", good, err)
		}
	}
	for _, bad := range []string{"", "/bin/app", "bin//app", "bin/", "../x", "a/../b", "./a", "a\\b", "c:x", "a/b.", "a/b ",
		"a/con", "a/\x01", "a/\x7f", strings.Repeat("a/", 65) + "a", strings.Repeat("x", 256), "\xff"} {
		if CheckSafePath("p", bad) == nil {
			t.Errorf("%q passed", bad)
		}
	}
	for _, bad := range []string{"~/.config/x", "{home}", "{home}/Documents", "{home}/documents", "{home}/.appkatalog/x", "{home}/../x", "{home}/Desktop"} {
		if CheckDataFolder("d", bad) == nil {
			t.Errorf("data folder %q passed", bad)
		}
	}
	if err := CheckDataFolder("d", "{home}/Documents/app"); err != nil {
		t.Errorf("a folder inside Documents: %v", err)
	}
}

func TestURLs(t *testing.T) {
	remote := URLContext{Base: mustURL("https://reg.example/r/")}
	local := URLContext{Base: mustURL("file:///srv/reg/")}
	for _, c := range []struct {
		raw     string
		context URLContext
		mirror  bool
		ok      bool
	}{
		{"https://dl.example/a.tar.xz", remote, false, true},
		{"http://dl.example/a.tar.xz", remote, true, false},
		{"http://dl.example/a.tar.xz", URLContext{Base: remote.Base, HTTPMirrors: true}, true, true},
		{"http://dl.example/a.tar.xz", URLContext{Base: remote.Base, HTTPMirrors: true}, false, false},
		{"files/a.tar.xz", remote, false, false},
		{"files/a.tar.xz", local, false, true},
		{"file:///srv/reg/files/a.tar.xz", local, false, true},
		{"file:///etc/passwd", local, false, false},
		{"../other/a.tar.xz", local, false, false},
		{"files/../../etc/passwd", local, false, false},
		{"/etc/passwd", local, false, false},
		{"file:///etc/passwd", remote, false, false},
		{"javascript:alert(1)", remote, false, false},
		{"data:text/html,x", remote, false, false},
		{"ftp://x/y", remote, false, false},
		{"https://user@x/y", remote, false, false},
		{"https:///y", remote, false, false},
	} {
		_, err := ResolveURL("u", c.raw, c.context, c.mirror)
		if (err == nil) != c.ok {
			t.Errorf("%q in %v (mirror %v): %v", c.raw, c.context.Base, c.mirror, err)
		}
	}
	for _, bad := range []string{"http", "https", "file", "javascript", "ms-settings", "appkatalog", "a", "A1"} {
		if CheckSchemeClaim("s", bad) == nil {
			t.Errorf("scheme %q passed", bad)
		}
	}
	if CheckSchemeClaim("s", "commander") != nil || CheckSchemeClaim("s", "mailto") != nil {
		t.Error("an allowed scheme refused")
	}
}

func mustURL(raw string) *url.URL {
	parsed, err := url.Parse(raw)
	if err != nil {
		panic(err)
	}
	return parsed
}

func TestPlain(t *testing.T) {
	for _, good := range []string{`{"a":1,"b":[true,null,"x",-9007199254740991]}`} {
		if err := CheckPlain("x", []byte(good)); err != nil {
			t.Errorf("%s: %v", good, err)
		}
	}
	for _, bad := range []string{`{"a":1.5}`, `{"a":1e3}`, `{"a":9007199254740992}`, `{"a":1,"a":2}`, "{\"a\":\"\xff\"}", `{"a":`} {
		if CheckPlain("x", []byte(bad)) == nil {
			t.Errorf("%s passed", bad)
		}
	}
}

// tampered is the example manifest with one thing changed.
func tampered(t *testing.T, from, to string) []byte {
	data := string(read(t, "apps/codemodify.net/commander.json"))
	if !strings.Contains(data, from) {
		t.Fatalf("%q is not in the example", from)
	}
	return []byte(strings.Replace(data, from, to, 1))
}

func TestManifestRules(t *testing.T) {
	for what, data := range map[string][]byte{
		"a path that climbs":     tampered(t, `"bin/commanderd"`, `"../../bin/sh"`),
		"an absolute path":       tampered(t, `"bin/commanderd"`, `"/bin/sh"`),
		"a version that climbs":  tampered(t, `"version": "2026.11.01"`, `"version": "../2026"`),
		"a command named appk":   tampered(t, `"name": "commanderd"`, `"name": "appk"`),
		"autostart not asked":    tampered(t, `"ask": true`, `"ask": false`),
		"a claimed https scheme": tampered(t, `"scheme": "commander"`, `"scheme": "https"`),
		"a silent default":       tampered(t, `"default": "ask"`, `"default": "yes"`),
		"a float":                tampered(t, `"seq": 1,`, `"seq": 1.0,`),
		"a seq going back":       tampered(t, `"seq": 2,`, `"seq": 1,`),
		"a channel not the app's": tampered(t, `"beta"
        ],
        "published"`, `"nightly"
        ],
        "published"`),
		"a data folder in Documents": tampered(t, `{home}/.config/commander`, `{home}/Documents`),
		"a url for no file": tampered(t, `"icon-256.png": [
          "https://dl.codemodify.net/commander/2026.11.01/icon-256.png"`, `"other.png": [
          "https://dl.codemodify.net/commander/2026.11.01/icon-256.png"`),
		"a bad sha256":             tampered(t, `9473e4377e132167e506ff0ef0f436e332b73098578acdc0216c05228a3a26cf`, `9473E4377e132167e506ff0ef0f436e332b73098578acdc0216c05228a3a26cf`),
		"a duplicate member":       tampered(t, `"kind": "appkatalog/release",`, `"kind": "appkatalog/release", "kind": "appkatalog/release",`),
		"a member in another case": tampered(t, `"kind": "appkatalog/manifest"`, `"Kind": "appkatalog/manifest"`),
	} {
		if _, err := ParseManifest(data, "codemodify.net/commander"); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", what, err)
		}
	}
}

func FuzzParseManifest(f *testing.F) {
	f.Add(read(f, "apps/codemodify.net/commander.json"))
	f.Fuzz(func(t *testing.T, data []byte) {
		parsed, err := ParseManifest(data, "codemodify.net/commander")
		if err != nil {
			return
		}
		for _, release := range parsed.Releases {
			if CheckVersion(release.Version) != nil {
				t.Fatalf("version %q passed", release.Version)
			}
			for _, command := range release.Commands {
				for _, path := range command.Path {
					if CheckSafePath("p", path) != nil {
						t.Fatalf("path %q passed", path)
					}
				}
			}
		}
	})
}

func FuzzParseIndex(f *testing.F) {
	f.Add(read(f, "index.json"))
	f.Fuzz(func(t *testing.T, data []byte) {
		ParseIndex(data)
	})
}

func FuzzParseProof(f *testing.F) {
	f.Add(read(f, "proofs/codemodify.net/.well-known/appkatalog.json"))
	f.Fuzz(func(t *testing.T, data []byte) {
		ParseProof(data, "codemodify.net")
	})
}

func FuzzSafePath(f *testing.F) {
	for _, seed := range []string{"bin/app", "../x", "a\\b", "con", "a/./b"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, path string) {
		if CheckSafePath("p", path) != nil {
			return
		}
		clean := filepath.ToSlash(filepath.Clean(path))
		if clean != path || strings.HasPrefix(path, "/") || strings.Contains(path, "..") && (strings.HasPrefix(path, "../") || strings.Contains(path, "/../")) {
			t.Fatalf("%q passed but cleans to %q", path, clean)
		}
	})
}

func FuzzResolveURL(f *testing.F) {
	for _, seed := range []string{"files/a", "../a", "file:///srv/reg/x", "https://x/y", "%2e%2e/x"} {
		f.Add(seed)
	}
	base := URLContext{Base: mustURL("file:///srv/reg/")}
	f.Fuzz(func(t *testing.T, raw string) {
		resolved, err := ResolveURL("u", raw, base, false)
		if err != nil || resolved.Scheme != "file" {
			return
		}
		if !strings.HasPrefix(filepath.Clean(resolved.Path)+"/", "/srv/reg/") {
			t.Fatalf("%q resolved outside the registry: %s", raw, resolved)
		}
	})
}

func BenchmarkParseManifest(b *testing.B) {
	data := read(b, "apps/codemodify.net/commander.json")
	for b.Loop() {
		if _, err := ParseManifest(data, "codemodify.net/commander"); err != nil {
			b.Fatal(err)
		}
	}
}

// TestMutations parses thousands of mutated copies of the examples (Go's
// fuzzer runs these parsers at a few inputs a second with the examples as
// seeds, so a deterministic pass covers them on every test run): none may
// panic, hang or pass a rule.
func TestMutations(t *testing.T) {
	random := rand.New(rand.NewSource(1))
	for _, example := range []string{"apps/codemodify.net/commander.json", "index.json", "listing.json", "proofs/codemodify.net/.well-known/appkatalog.json"} {
		seed := read(t, example)
		for range 3000 {
			data := append([]byte(nil), seed...)
			for range 1 + random.Intn(6) {
				switch at := random.Intn(len(data)); random.Intn(3) {
				case 0:
					data[at] = byte(random.Intn(256))
				case 1:
					data = append(data[:at], data[min(at+1+random.Intn(16), len(data)):]...)
				default:
					data = append(data[:at], append([]byte(`"..\u0000/"9007199254740993,1.5e9`[random.Intn(20):]), data[at:]...)...)
				}
				if len(data) == 0 {
					data = []byte("{}")
				}
			}
			start := time.Now()
			if parsed, err := ParseManifest(data, "codemodify.net/commander"); err == nil {
				for _, release := range parsed.Releases {
					if CheckVersion(release.Version) != nil {
						t.Fatalf("version %q passed", release.Version)
					}
				}
			}
			ParseIndex(data)
			ParseListing(data)
			ParseProof(data, "codemodify.net")
			if took := time.Since(start); took > time.Second {
				t.Fatalf("%v for %q", took, data)
			}
		}
	}
}

// A brand's config verifies only with its brand key, and its policy's
// words are checked.
func TestBrandConfig(t *testing.T) {
	data := read(t, "brand/brand.json")
	var brand Brand
	if err := json.Unmarshal(data, &brand); err != nil {
		t.Fatal(err)
	}
	if err := CheckBrand(brand); err != nil {
		t.Fatal(err)
	}
	body, err := ParseBrandConfig(*brand.Config, brand)
	if err != nil || body.Brand != brand.ID || body.Policy.Vouched != "off" || !body.Registries[0].Locked {
		t.Fatalf("the example's config: %+v %v", body, err)
	}
	other := brand
	other.BrandKey.ID = "0123456789abcdef"
	if _, err := ParseBrandConfig(*brand.Config, other); err == nil {
		t.Fatal("a config verified with another key")
	}
	if megabytes, err := MegaBytes("16GiB"); err != nil || megabytes != 17180 {
		t.Fatalf("16GiB: %d %v", megabytes, err)
	}
}

// TestOwnAppCommands: appk and appkatalog* only for appkatalog's own app
// (and an edition's self_app once allowed), never appkatalog-shim.
func TestOwnAppCommands(t *testing.T) {
	if checkAppCommand("example.com/tool", "appkatalog") == nil || checkAppCommand("evil.example/appkatalog", "appk") == nil {
		t.Fatal("another app took appkatalog's names")
	}
	for _, name := range []string{"appkatalog", "appkatalogd", "appkatalog-gui", "appk"} {
		if err := checkAppCommand("appkatalog.net/appkatalog", name); err != nil {
			t.Fatalf("appkatalog's own %s: %v", name, err)
		}
	}
	if checkAppCommand("appkatalog.net/appkatalog", "appkatalog-shim") == nil || checkAppCommand("appkatalog.net/appkatalog", "Appkatalog") == nil {
		t.Fatal("the shim's name, or a bad name")
	}
	if checkAppCommand("acme.example/apps", "appkatalogd") == nil {
		t.Fatal("a brand's self_app before AllowOwnApp")
	}
	AllowOwnApp("acme.example/apps")
	if checkAppCommand("acme.example/apps", "appkatalogd") != nil {
		t.Fatal("a brand's self_app after AllowOwnApp")
	}
}

// TestFleetWindow: the update window (UTC unless local_time; across
// midnight), the wait until it opens; the groups' registries.
func TestFleetWindow(t *testing.T) {
	at := func(clock string) time.Time {
		parsed, _ := time.Parse("2006-01-02 15:04", "2026-11-19 "+clock)
		return parsed
	}
	rules := FleetRules{Updates: &FleetUpdates{Mode: "auto", Window: "02:00-05:00"}}
	for clock, want := range map[string]time.Duration{"02:00": 0, "04:59": 0, "05:00": 21 * time.Hour, "01:30": 30 * time.Minute, "23:00": 3 * time.Hour} {
		if got := rules.UpdateWait(at(clock)); got != want {
			t.Errorf("02:00-05:00 at %s: %v, want %v", clock, got, want)
		}
	}
	night := FleetRules{Updates: &FleetUpdates{Mode: "auto", Window: "22:00-02:00"}}
	for clock, want := range map[string]time.Duration{"23:00": 0, "01:00": 0, "02:00": 20 * time.Hour, "21:00": time.Hour} {
		if got := night.UpdateWait(at(clock)); got != want {
			t.Errorf("22:00-02:00 at %s: %v, want %v", clock, got, want)
		}
	}
	if (FleetRules{}).UpdateWait(at("12:00")) != 0 {
		t.Error("no window waited")
	}
	for _, bad := range []string{"2-5", "02:00", "02:00-02:00", "25:00-03:00"} {
		if _, _, err := parseWindow(bad); err == nil {
			t.Errorf("window %q accepted", bad)
		}
	}
	if !(FleetRules{}).RegistryAllowed("any.example") || (FleetRules{Registries: []string{"a.example"}}).RegistryAllowed("b.example") {
		t.Error("RegistryAllowed")
	}
}

// TestUIsAndLibraries: the commands' ui roles and the system libraries
// (spec 2.3, the owner 2026-11-26) read, and their rules hold.
func TestUIsAndLibraries(t *testing.T) {
	both := func(pairs ...string) []byte {
		data := string(read(t, "apps/codemodify.net/commander.json"))
		for i := 0; i < len(pairs); i += 2 {
			if !strings.Contains(data, pairs[i]) {
				t.Fatalf("%q is not in the example", pairs[i])
			}
			data = strings.Replace(data, pairs[i], pairs[i+1], 1)
		}
		return []byte(data)
	}
	libraries := `"system_libraries": {"linux": [{"name": "libmpv", "file": "libmpv.so.2", "packages": {"apt": "libmpv2", "pacman": "mpv"}}], "windows/amd64": [{"name": "libmpv", "file": "libmpv-2.dll", "packages": {"winget": "mpv.net"}, "folders": ["%LOCALAPPDATA%\\Programs\\mpv.net", "%ProgramFiles(x86)%\\mpv.net", "C:\\Tools\\mpv", "\\\\server\\share"]}]}, "permissions": [`
	good := both(`"main": true,`, `"main": true, "ui": "gui",`, `"name": "commander-tui",`, `"name": "commander-tui", "ui": "tui",`, `"permissions": [`, libraries)
	parsed, err := ParseManifest(good, "codemodify.net/commander")
	if err != nil {
		t.Fatal(err)
	}
	release := parsed.Releases[0]
	var uis []string
	for _, command := range release.Commands {
		if command.UI != "" {
			uis = append(uis, command.Name+"="+command.UI)
		}
	}
	if strings.Join(uis, " ") != "commander=gui commander-tui=tui" {
		t.Fatalf("uis %v", uis)
	}
	if got := release.LibrariesFor("linux", "arm64"); len(got) != 1 || got[0].Packages["apt"] != "libmpv2" {
		t.Fatalf("linux: %v", got)
	}
	if got := release.LibrariesFor("windows", "amd64"); len(got) != 1 || got[0].File != "libmpv-2.dll" || len(got[0].Folders) != 4 || got[0].Folders[0] != `%LOCALAPPDATA%\Programs\mpv.net` {
		t.Fatalf("windows/amd64: %v", got)
	}
	if got := release.LibrariesFor("darwin", "arm64"); got != nil {
		t.Fatalf("darwin: %v", got)
	}
	for what, data := range map[string][]byte{
		"a ui not known":          both(`"main": true,`, `"main": true, "ui": "web",`),
		"two GUIs":                both(`"main": true,`, `"main": true, "ui": "gui",`, `"name": "commander-tui",`, `"name": "commander-tui", "ui": "gui",`),
		"a manager not known":     both(`"permissions": [`, `"system_libraries": {"linux": [{"name": "x", "file": "libx.so.1", "packages": {"emerge": "x"}}]}, "permissions": [`),
		"a library file climbing": both(`"permissions": [`, `"system_libraries": {"linux": [{"name": "x", "file": "../libx.so.1"}]}, "permissions": [`),
		"a library without name":  both(`"permissions": [`, `"system_libraries": {"linux": [{"name": "", "file": "libx.so.1"}]}, "permissions": [`),
		"a package with a space":  both(`"permissions": [`, `"system_libraries": {"linux": [{"name": "x", "file": "libx.so.1", "packages": {"apt": "x; rm"}}]}, "permissions": [`),
		"an OS not known":         both(`"permissions": [`, `"system_libraries": {"beos": [{"name": "x", "file": "libx.so.1"}]}, "permissions": [`),
		"an empty list":           both(`"permissions": [`, `"system_libraries": {"linux": []}, "permissions": [`),
		"a relative folder":       both(`"permissions": [`, `"system_libraries": {"linux": [{"name": "x", "file": "libx.so.1", "folders": ["lib"]}]}, "permissions": [`),
		"the current folder":      both(`"permissions": [`, `"system_libraries": {"linux": [{"name": "x", "file": "libx.so.1", "folders": ["."]}]}, "permissions": [`),
		"a folder climbing":       both(`"permissions": [`, `"system_libraries": {"linux": [{"name": "x", "file": "libx.so.1", "folders": ["$HOME/../x"]}]}, "permissions": [`),
		"a folder with a ;":       both(`"permissions": [`, `"system_libraries": {"linux": [{"name": "x", "file": "libx.so.1", "folders": ["/x;rm"]}]}, "permissions": [`),
		"nine folders":            both(`"permissions": [`, `"system_libraries": {"linux": [{"name": "x", "file": "libx.so.1", "folders": ["/1", "/2", "/3", "/4", "/5", "/6", "/7", "/8", "/9"]}]}, "permissions": [`),
	} {
		if _, err := ParseManifest(data, "codemodify.net/commander"); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", what, err)
		}
	}
}

// TestProofRegistries: a proof file names only its own domain's
// registries (spec 2.4), each with a root key.
func TestProofRegistries(t *testing.T) {
	base := `{"kind":"appkatalog/publisher","schema":1,"publisher":"example.com","keys":[],"rotations":[],"revoked":[],"registries":[%s]}`
	root := "f875f772645903f7:ed25519:Lzg_yLrsAh3cX9XHnVP0YaSN6PMdhRAqgDUTw8xzfuU"
	for _, each := range []struct {
		entry string
		ok    bool
	}{
		{`{"id":"example.com","url":"https://example.com/apps/","root":"` + root + `"}`, true},
		{`{"id":"apps.example.com","url":"https://cdn.example.net/","root":"` + root + `"}`, true},
		{`{"id":"example.net","url":"https://example.net/","root":"` + root + `"}`, false},
		{`{"id":"example.com","url":"https://example.com/","root":"nope"}`, false},
	} {
		_, err := ParseProof([]byte(fmt.Sprintf(base, each.entry)), "example.com")
		if (err == nil) != each.ok {
			t.Errorf("%s: %v", each.entry, err)
		}
	}
}

func TestProofAlso(t *testing.T) {
	base := `{"kind":"appkatalog/publisher","schema":1,"publisher":"example.com","keys":[],"rotations":[],"revoked":[],"also":[%s]}`
	for _, each := range []struct {
		also string
		ok   bool
	}{
		{`"example.org","github.com/ana","codeberg.org/ana","gitlab.com/acme/tools","docs.example.com"`, true},
		{``, true},
		{`"example.com"`, false},               // the publisher itself
		{`"example.org","example.org"`, false}, // twice
		{`"github.com"`, false},                // a forge, no account
		{`"github.com/a/b"`, true},             // the account a's repository b (its wellknown/appkatalog.json, 2026-12-03)
		{`"github.com/a/b/c"`, false},          // no deeper
		{`"https://example.org/"`, false},      // a URL, not a place
		{`"Example.org"`, false},               // not lowercase
		{`"example.org/x"`, false},             // a path on a domain
		{`"1.2.3.4"`, false},                   // an address
		{`"x"`, false},                         // one label
	} {
		_, err := ParseProof([]byte(fmt.Sprintf(base, each.also)), "example.com")
		if (err == nil) != each.ok {
			t.Errorf("%s: %v", each.also, err)
		}
	}
	var many []string
	for i := range MaxAlso + 1 {
		many = append(many, fmt.Sprintf(`"p%d.example.org"`, i))
	}
	if _, err := ParseProof([]byte(fmt.Sprintf(base, strings.Join(many, ","))), "example.com"); err == nil {
		t.Error("17 places passed")
	}
	for place, location := range map[string]string{
		"example.org":           "https://example.org/.well-known/appkatalog.json",
		"github.com/ana":        "https://raw.githubusercontent.com/ana/wellknown/HEAD/appkatalog.json",
		"gitlab.com/acme/tools": "https://gitlab.com/acme/tools/wellknown/-/raw/HEAD/appkatalog.json",
		"codeberg.org/ana":      "https://codeberg.org/ana/wellknown/raw/branch/HEAD/appkatalog.json",
		// a repository of an account (the owner, 2026-12-03): its wellknown/appkatalog.json
		"github.com/codemodify/appkatalog": "https://raw.githubusercontent.com/codemodify/appkatalog/HEAD/wellknown/appkatalog.json",
		"codeberg.org/ana/tool":            "https://codeberg.org/ana/tool/raw/branch/HEAD/wellknown/appkatalog.json",
	} {
		if got, err := ProofURL(place); err != nil || got != location {
			t.Errorf("%s: %s, %v", place, got, err)
		}
	}
	// the repository form in a proof file; never a publisher ID; a bad name refused
	if _, err := ParseProof([]byte(fmt.Sprintf(base, `"github.com/codemodify/appkatalog","github.com/codemodify"`)), "example.com"); err != nil {
		t.Errorf("a repository and its account as places: %v", err)
	}
	for _, bad := range []string{`"github.com/ana/tool/more"`, `"github.com/ana/.."`, `"github.com/ana/to..ol"`} {
		if _, err := ParseProof([]byte(fmt.Sprintf(base, bad)), "example.com"); err == nil {
			t.Errorf("%s passed", bad)
		}
	}
	if CheckPublisherID("github.com/ana/tool") == nil {
		t.Error("a repository taken as a publisher ID")
	}
}

func TestController(t *testing.T) {
	for place, controller := range map[string]string{
		"example.com":           "example.com",
		"docs.example.com":      "example.com",
		"a.b.example.com":       "example.com",
		"github.com/ana":        "github.com/ana",
		"gitlab.com/acme/tools": "gitlab.com/acme",
		"gitlab.com/acme":       "gitlab.com/acme",
		"ana.github.io":         "github.com/ana",
		"www.ana.github.io":     "github.com/ana",
		"acme.gitlab.io":        "gitlab.com/acme",
		"ana.codeberg.page":     "codeberg.org/ana",
		"codeberg.org/ana":      "codeberg.org/ana",
		"example.co.uk":         "co.uk", // counts too few, never too many
		// a repository counts as its account: codemodify.net's github.com/codemodify and
		// appkatalog.net's github.com/codemodify/appkatalog are one controller
		"github.com/codemodify/appkatalog": "github.com/codemodify",
		"codeberg.org/ana/tool":            "codeberg.org/ana",
	} {
		if got := Controller(place); got != controller {
			t.Errorf("%s: %s, not %s", place, got, controller)
		}
	}
	for count, level := range map[int]string{0: "", 1: LevelGreen, 2: LevelGold, 3: LevelPlatinum, 7: LevelPlatinum} {
		if got := Level(count); got != level {
			t.Errorf("%d: %q", count, got)
		}
	}
}

func TestCheckPlace(t *testing.T) {
	key := `{"id":"f875f772645903f7","public":"ed25519:Lzg_yLrsAh3cX9XHnVP0YaSN6PMdhRAqgDUTw8xzfuU"}`
	other := `{"id":"1eadc5140447a19f","public":"ed25519:f2ccV_xf2wfM7xO6wEWF4XF2oPbU1h8kW3ayLZentj8"}`
	proof := func(publisher string, keys ...string) []byte {
		return []byte(fmt.Sprintf(`{"kind":"appkatalog/publisher","schema":1,"publisher":%q,"keys":[%s],"rotations":[],"revoked":[]}`, publisher, strings.Join(keys, ",")))
	}
	main, err := ParseProof(proof("example.com", key), "example.com")
	if err != nil {
		t.Fatal(err)
	}
	if err := CheckPlace(proof("example.com", key), main); err != nil {
		t.Errorf("the same file: %v", err)
	}
	if err := CheckPlace(proof("example.com", other, key), main); err != nil {
		t.Errorf("a key more: %v", err)
	}
	if err := CheckPlace(proof("example.com", other), main); !errors.Is(err, ErrPlaceKey) {
		t.Errorf("another key: %v", err)
	}
	if err := CheckPlace(proof("example.com"), main); !errors.Is(err, ErrPlaceKey) {
		t.Errorf("no key: %v", err)
	}
	if err := CheckPlace(proof("example.org", key), main); !errors.Is(err, ErrPlacePublisher) {
		t.Errorf("another publisher: %v", err)
	}
	if err := CheckPlace([]byte("<html>"), main); err == nil || errors.Is(err, ErrPlaceKey) {
		t.Errorf("not a proof file: %v", err)
	}
	// a retired key of the publisher's own need not be there
	retired := `{"id":"1eadc5140447a19f","public":"ed25519:f2ccV_xf2wfM7xO6wEWF4XF2oPbU1h8kW3ayLZentj8","retired":"2026-11-10T00:00:00Z"}`
	main, _ = ParseProof(proof("example.com", key, retired), "example.com")
	if err := CheckPlace(proof("example.com", key), main); err != nil {
		t.Errorf("a retired key missing: %v", err)
	}
}
