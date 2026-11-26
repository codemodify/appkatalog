package ospkg

import (
	"bytes"
	"debug/elf"
	"fmt"
	"io"
	"os"
	"path"
	"slices"
	"strings"
)

// The libraries the GUI needs (no GUI, no dependency: the other programs
// are Go's, linked statically).
//
// Thin (desktop-web thin) loads WebKitGTK 4.1 at run time (dlopen, so no
// ELF entry names it): deb libwebkit2gtk-4.1-0, rpm its soname
// (Fedora's webkit2gtk4.1, openSUSE's libwebkit2gtk-4_1-0 provide it),
// FreeBSD webkit2-gtk_41 (www/webkit2-gtk@41). GTK 3 and JavaScriptCore
// come with it.
//
// Fat (CEF) is what the GUI's and the runtime's ELF files name (DT_NEEDED)
// and the package does not hold itself: rpm takes the sonames as rpm's own
// dependency generator writes them ("libnss3.so()(64bit)"), which every
// rpm distribution resolves; deb takes the packages debSonames names
// (Debian 12 and 13, Ubuntu 22.04 and 24.04: the 64-bit time renames as
// alternatives). An unknown soname fails, naming it.

const thinSoname = "libwebkit2gtk-4.1.so.0"

var thinFreeBSD = PkgDep{Name: "webkit2-gtk_41", Origin: "www/webkit2-gtk", Version: "2.46.6_8"}

// debSonames are the Debian packages of the sonames the fat GUI needs.
var debSonames = map[string]string{
	"ld-linux-x86-64.so.2":   "libc6",
	"ld-linux-aarch64.so.1":  "libc6",
	"libc.so.6":              "libc6",
	"libdl.so.2":             "libc6",
	"libm.so.6":              "libc6",
	"libpthread.so.0":        "libc6",
	"libresolv.so.2":         "libc6",
	"librt.so.1":             "libc6",
	"libgcc_s.so.1":          "libgcc-s1",
	"libstdc++.so.6":         "libstdc++6",
	"libglib-2.0.so.0":       "libglib2.0-0t64 | libglib2.0-0",
	"libgobject-2.0.so.0":    "libglib2.0-0t64 | libglib2.0-0",
	"libgio-2.0.so.0":        "libglib2.0-0t64 | libglib2.0-0",
	"libnspr4.so":            "libnspr4",
	"libnss3.so":             "libnss3",
	"libnssutil3.so":         "libnss3",
	"libsmime3.so":           "libnss3",
	"libatk-1.0.so.0":        "libatk1.0-0t64 | libatk1.0-0",
	"libatk-bridge-2.0.so.0": "libatk-bridge2.0-0t64 | libatk-bridge2.0-0",
	"libatspi.so.0":          "libatspi2.0-0t64 | libatspi2.0-0",
	"libdbus-1.so.3":         "libdbus-1-3",
	"libcups.so.2":           "libcups2t64 | libcups2",
	"libX11.so.6":            "libx11-6",
	"libXcomposite.so.1":     "libxcomposite1",
	"libXdamage.so.1":        "libxdamage1",
	"libXext.so.6":           "libxext6",
	"libXfixes.so.3":         "libxfixes3",
	"libXrandr.so.2":         "libxrandr2",
	"libgbm.so.1":            "libgbm1",
	"libexpat.so.1":          "libexpat1",
	"libxcb.so.1":            "libxcb1",
	"libxkbcommon.so.0":      "libxkbcommon0",
	"libcairo.so.2":          "libcairo2",
	"libpango-1.0.so.0":      "libpango-1.0-0",
	"libudev.so.1":           "libudev1",
	"libasound.so.2":         "libasound2t64 | libasound2",
	"libdrm.so.2":            "libdrm2",
}

// archSonames are Arch Linux's packages of the sonames the fat GUI needs
// (pacman resolves them by package name: Arch's packages provide no sonames
// by default).
var archSonames = map[string]string{
	"ld-linux-x86-64.so.2":   "glibc",
	"ld-linux-aarch64.so.1":  "glibc",
	"libc.so.6":              "glibc",
	"libdl.so.2":             "glibc",
	"libm.so.6":              "glibc",
	"libpthread.so.0":        "glibc",
	"libresolv.so.2":         "glibc",
	"librt.so.1":             "glibc",
	"libgcc_s.so.1":          "gcc-libs",
	"libstdc++.so.6":         "gcc-libs",
	"libglib-2.0.so.0":       "glib2",
	"libgobject-2.0.so.0":    "glib2",
	"libgio-2.0.so.0":        "glib2",
	"libnspr4.so":            "nspr",
	"libnss3.so":             "nss",
	"libnssutil3.so":         "nss",
	"libsmime3.so":           "nss",
	"libatk-1.0.so.0":        "at-spi2-core",
	"libatk-bridge-2.0.so.0": "at-spi2-core",
	"libatspi.so.0":          "at-spi2-core",
	"libdbus-1.so.3":         "dbus",
	"libcups.so.2":           "libcups",
	"libX11.so.6":            "libx11",
	"libXcomposite.so.1":     "libxcomposite",
	"libXdamage.so.1":        "libxdamage",
	"libXext.so.6":           "libxext",
	"libXfixes.so.3":         "libxfixes",
	"libXrandr.so.2":         "libxrandr",
	"libgbm.so.1":            "mesa",
	"libexpat.so.1":          "expat",
	"libxcb.so.1":            "libxcb",
	"libxkbcommon.so.0":      "libxkbcommon",
	"libcairo.so.2":          "cairo",
	"libpango-1.0.so.0":      "pango",
	"libudev.so.1":           "systemd-libs",
	"libasound.so.2":         "alsa-lib",
	"libdrm.so.2":            "libdrm",
}

// guiDependencies sets the package's dependencies for its GUI: thin, or
// fat with its runtime in lib.
func guiDependencies(p *Package, format string, fat bool, lib string) error {
	if !fat {
		switch format {
		case Deb:
			p.Depends = []string{"libwebkit2gtk-4.1-0"}
		case RPM:
			p.Requires = []string{thinSoname + "()(64bit)"}
		case Pacman:
			p.Depends = []string{"webkit2gtk-4.1"}
		case FreeBSD:
			p.PkgDeps = []PkgDep{thinFreeBSD}
		}
		return nil
	}
	needed, err := neededLibraries(p.Files, lib)
	if err != nil {
		return err
	}
	var result []string
	for _, soname := range needed {
		if format == RPM {
			result = append(result, soname+"()(64bit)")
			continue
		}
		names, list := debSonames, "debSonames"
		if format == Pacman {
			names, list = archSonames, "archSonames"
		}
		name, ok := names[soname]
		if !ok {
			return fmt.Errorf("the GUI's runtime needs %s, which no package of internal/ospkg's %s holds (add it there)", soname, list)
		}
		result = append(result, name)
	}
	slices.Sort(result)
	result = slices.Compact(result)
	if format == RPM {
		p.Requires = result
	} else {
		p.Depends = result
	}
	return nil
}

// neededLibraries are the sonames the ELF files under lib need and the
// package does not hold (by file name or DT_SONAME), sorted.
func neededLibraries(files []File, lib string) ([]string, error) {
	held := map[string]bool{}
	needs := map[string]bool{}
	for _, file := range files {
		held[path.Base(file.Path)] = true
		if file.Kind != Regular || file.Source == "" || !strings.HasPrefix(file.Path, lib+"/") {
			continue
		}
		if !isELF(file.Source) {
			continue
		}
		program, err := elf.Open(file.Source)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", file.Source, err)
		}
		libraries, err := program.ImportedLibraries()
		if err == nil {
			var names []string
			if names, err = program.DynString(elf.DT_SONAME); err == nil {
				for _, name := range names {
					held[name] = true
				}
			}
		}
		program.Close()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", file.Source, err)
		}
		for _, library := range libraries {
			needs[library] = true
		}
	}
	var result []string
	for library := range needs {
		if !held[library] {
			result = append(result, library)
		}
	}
	slices.Sort(result)
	return result, nil
}

func isELF(file string) bool {
	handle, err := os.Open(file)
	if err != nil {
		return false
	}
	defer handle.Close()
	magic := make([]byte, 4)
	_, err = io.ReadFull(handle, magic)
	return err == nil && bytes.Equal(magic, []byte("\x7fELF"))
}
