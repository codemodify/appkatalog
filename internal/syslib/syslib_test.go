package syslib

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/codemodify/appkatalog/internal/format"
)

var mpv = format.Library{Name: "libmpv", File: "libmpv.so.2", Packages: map[string]string{"apt": "libmpv2", "pacman": "mpv", "dnf": "mpv-libs", "pkg": "mpv"}}

// TestLibraryFolders: a library's own folders, their variables filled in;
// one with a variable unset, or relative once filled in, left out; the
// library found there.
func TestLibraryFolders(t *testing.T) {
	env := map[string]string{"LOCALAPPDATA": `C:\Users\u\AppData\Local`, "ProgramFiles": `C:\Program Files`, "EMPTYISH": "", "REL": `relative`, "HOME": "/home/u"}
	getenv := func(name string) string { return env[name] }
	windows := System{GOOS: "windows", Getenv: getenv}
	library := format.Library{File: "libmpv-2.dll", Folders: []string{`%LOCALAPPDATA%\Programs\mpv.net`, `%ProgramFiles%\mpv.net`, `%UNSET%\mpv.net`, `%REL%\mpv.net`, `%EMPTYISH%\x`, `%LOCALAPPDATA%\Programs\mpv.net`}}
	if got := windows.LibraryFolders(library); !slices.Equal(got, []string{`C:\Users\u\AppData\Local\Programs\mpv.net`, `C:\Program Files\mpv.net`}) {
		t.Fatalf("windows: %q", got)
	}
	unix := System{GOOS: "linux", Getenv: getenv}
	if got := unix.LibraryFolders(format.Library{Folders: []string{"$HOME/.local/lib", "${HOME}/lib", "$NOPE/lib", "$REL/lib", "/opt/x/lib"}}); !slices.Equal(got, []string{"/home/u/.local/lib", "/home/u/lib", "/opt/x/lib"}) {
		t.Fatalf("linux: %q", got)
	}
	folder := t.TempDir()
	os.WriteFile(filepath.Join(folder, "libmpv.so.2"), nil, 0o644)
	env["APPLIBS"] = folder
	found := format.Library{Name: "libmpv", File: "libmpv.so.2", Folders: []string{"$APPLIBS"}}
	if missing := (System{GOOS: "linux", Folders: []string{"/nonexistent"}, Getenv: getenv}).Missing([]format.Library{found}); len(missing) != 0 {
		t.Fatalf("not found in its own folder: %v", missing)
	}
	env["APPLIBS"] = ""
	if missing := (System{GOOS: "linux", Folders: []string{"/nonexistent"}, Getenv: getenv}).Missing([]format.Library{found}); len(missing) != 1 {
		t.Fatalf("found with its folder's variable unset: %v", missing)
	}
}

// TestDarwinManagers: MacPorts first on Intel, Homebrew first on Apple
// silicon; the architecture's own kept when not found; MacPorts' library
// folder looked in; port's hint.
func TestDarwinManagers(t *testing.T) {
	none := func(string) bool { return false }
	all := func(string) bool { return true }
	only := func(want string) func(string) bool { return func(path string) bool { return path == want } }
	for _, c := range []struct {
		arch   string
		exists func(string) bool
		want   []string
	}{
		{"amd64", none, []string{"port"}},
		{"amd64", all, []string{"port", "brew"}},
		{"amd64", only("/usr/local/bin/brew"), []string{"brew", "port"}},
		{"arm64", none, []string{"brew"}},
		{"arm64", all, []string{"brew", "port"}},
		{"arm64", only("/opt/local/bin/port"), []string{"port", "brew"}},
	} {
		if got := darwinManagers(c.arch, c.exists); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.arch, got, c.want)
		}
	}
	if !slices.Contains(Folders("darwin"), "/opt/local/lib") {
		t.Fatalf("MacPorts' lib not looked in: %q", Folders("darwin"))
	}
	mac := System{GOOS: "darwin", Managers: []string{"port", "brew"}}
	if command, manager := mac.Command([]format.Library{{Name: "libmpv", File: "libmpv.2.dylib", Packages: map[string]string{"port": "mpv"}}}); command != "sudo port install mpv" || manager != "port" {
		t.Fatalf("port: %q %q", command, manager)
	}
}

// TestMissing: a library found by its exact name or a longer soname, one
// not found missing; the command by the first manager with a package for
// every missing one.
func TestMissing(t *testing.T) {
	folder := t.TempDir()
	os.WriteFile(filepath.Join(folder, "libfound.so.1.2"), nil, 0o644)
	system := System{GOOS: "linux", Folders: []string{"/nonexistent", folder}, Managers: []string{"apt", "pacman"}}
	found := format.Library{Name: "found", File: "libfound.so.1"}
	missing := system.Missing([]format.Library{found, mpv})
	if len(missing) != 1 || missing[0].Name != "libmpv" {
		t.Fatalf("missing %v", missing)
	}
	if command, manager := system.Command(missing); command != "sudo apt install libmpv2" || manager != "apt" {
		t.Fatalf("apt: %q %q", command, manager)
	}
	system.Managers = []string{"apk", "pacman"} // no apk package: pacman's
	if command, _ := system.Command(missing); command != "sudo pacman -S mpv" {
		t.Fatalf("pacman: %q", command)
	}
	system.Managers = []string{"apk"}
	if command, manager := system.Command(missing); command != "" || manager != "" {
		t.Fatalf("none: %q %q", command, manager)
	}
	windows := System{GOOS: "windows", Managers: []string{"winget"}}
	if command, _ := windows.Command([]format.Library{{Name: "x", File: "x.dll", Packages: map[string]string{"winget": "Some.Thing"}}}); command != "winget install --exact --id Some.Thing" {
		t.Fatalf("winget: %q", command)
	}
}

func TestLinuxManagers(t *testing.T) {
	for text, want := range map[string][]string{
		"ID=debian\n": {"apt"},
		"ID=linuxmint\nID_LIKE=\"ubuntu debian\"":      {"apt"},
		"ID=\"rocky\"\nID_LIKE=\"rhel centos fedora\"": {"dnf"},
		"ID=arch\n":   {"pacman"},
		"ID=alpine\n": {"apk"},
		"ID=opensuse-tumbleweed\nID_LIKE=\"opensuse suse\"": {"zypper"},
		"ID=nixos\n": nil,
	} {
		if got := linuxManagers(text); !slices.Equal(got, want) {
			t.Errorf("%q: %v, want %v", text, got, want)
		}
	}
}

func TestLdConf(t *testing.T) {
	folder := t.TempDir()
	os.MkdirAll(filepath.Join(folder, "ld.so.conf.d"), 0o755)
	os.WriteFile(filepath.Join(folder, "ld.so.conf"), []byte("# c\ninclude ld.so.conf.d/*.conf\n/opt/x/lib\n"), 0o644)
	os.WriteFile(filepath.Join(folder, "ld.so.conf.d", "a.conf"), []byte("/usr/lib/x86_64-linux-gnu\n"), 0o644)
	if got := ldConf(filepath.Join(folder, "ld.so.conf"), 0); !slices.Equal(got, []string{"/usr/lib/x86_64-linux-gnu", "/opt/x/lib"}) {
		t.Fatalf("%v", got)
	}
}

// TestHasVersionedNamesOnUnixOnly: libfoo.so.1 is found as libfoo.so.1.2
// on Linux; on Windows and macOS only the name itself counts, so a copy
// put aside (libfoo.dll.bak) is no library.
func TestHasVersionedNamesOnUnixOnly(t *testing.T) {
	folder := t.TempDir()
	os.WriteFile(filepath.Join(folder, "libfoo.so.1.2"), nil, 0o644)
	os.WriteFile(filepath.Join(folder, "LibFoo-2.dll.bak"), nil, 0o644)
	os.WriteFile(filepath.Join(folder, "libbar.2.dylib.old"), nil, 0o644)
	if !(System{GOOS: "linux", Folders: []string{folder}}).Has("libfoo.so.1") {
		t.Error("linux: libfoo.so.1.2 not taken for libfoo.so.1")
	}
	if (System{GOOS: "windows", Folders: []string{folder}}).Has("libfoo-2.dll") {
		t.Error("windows: libfoo-2.dll.bak taken for libfoo-2.dll")
	}
	if (System{GOOS: "darwin", Folders: []string{folder}}).Has("libbar.2.dylib") {
		t.Error("darwin: libbar.2.dylib.old taken for libbar.2.dylib")
	}
	os.WriteFile(filepath.Join(folder, "LIBFOO-2.DLL"), nil, 0o644)
	if !(System{GOOS: "windows", Folders: []string{folder}}).Has("libfoo-2.dll") {
		t.Error("windows: LIBFOO-2.DLL not found, case aside")
	}
}
