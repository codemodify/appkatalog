package syslib

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/codemodify/appkatalog/internal/format"
)

var mpv = format.Library{Name: "libmpv", File: "libmpv.so.2", Packages: map[string]string{"apt": "libmpv2", "pacman": "mpv", "dnf": "mpv-libs", "pkg": "mpv"}}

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
