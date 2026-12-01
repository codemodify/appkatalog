package ospkg

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/codemodify/appkatalog/internal/format"
)

// fedoraSonames are Fedora's packages of the sonames CEF needs (dnf
// installs them by name).
var fedoraSonames = map[string]string{
	"libglib-2.0.so.0": "glib2", "libgobject-2.0.so.0": "glib2", "libgio-2.0.so.0": "glib2",
	"libnspr4.so": "nspr", "libnss3.so": "nss", "libnssutil3.so": "nss", "libsmime3.so": "nss",
	"libatk-1.0.so.0": "atk", "libatk-bridge-2.0.so.0": "at-spi2-atk", "libatspi.so.0": "at-spi2-core",
	"libdbus-1.so.3": "dbus-libs", "libcups.so.2": "cups-libs", "libX11.so.6": "libX11",
	"libXcomposite.so.1": "libXcomposite", "libXdamage.so.1": "libXdamage", "libXext.so.6": "libXext",
	"libXfixes.so.3": "libXfixes", "libXrandr.so.2": "libXrandr", "libgbm.so.1": "mesa-libgbm",
	"libexpat.so.1": "expat", "libxcb.so.1": "libxcb", "libxkbcommon.so.0": "libxkbcommon",
	"libcairo.so.2": "cairo", "libpango-1.0.so.0": "pango", "libudev.so.1": "systemd-libs",
	"libasound.so.2": "alsa-lib", "libdrm.so.2": "libdrm",
}

// always are the packages every system running a program has (the C
// library, the compiler's runtime): never a runtime's need.
var always = []string{"libc6", "libgcc-s1", "libstdc++6"}

// RuntimeLibraries are the system libraries a Linux runtime's files need
// and do not hold (spec 2.5: the CEF runtime's system_libraries), one per
// Debian package, with its apt, dnf and pacman names: an app needing the
// runtime on a system without them is refused with the command that
// installs them. An unknown soname is an error naming it.
func RuntimeLibraries(folder string) ([]format.Library, error) {
	var files []File
	err := filepath.WalkDir(folder, func(file string, entry os.DirEntry, err error) error {
		if err != nil || !entry.Type().IsRegular() {
			return err
		}
		relative, err := filepath.Rel(folder, file)
		if err != nil {
			return err
		}
		files = append(files, File{Path: path.Join("runtime", filepath.ToSlash(relative)), Source: file})
		return nil
	})
	if err != nil {
		return nil, err
	}
	needed, err := neededLibraries(files, "runtime")
	if err != nil {
		return nil, err
	}
	var made []format.Library
	byPackage := map[string]int{}
	for _, soname := range needed {
		deb, ok := debSonames[soname]
		if !ok {
			return nil, fmt.Errorf("the runtime needs %s, which no package of internal/ospkg's debSonames holds (add it there)", soname)
		}
		// the name every release answers to (the t64 renames provide it)
		if _, plain, found := strings.Cut(deb, " | "); found {
			deb = plain
		}
		if slices.Contains(always, deb) {
			continue
		}
		if _, ok := byPackage[deb]; ok {
			continue
		}
		packages := map[string]string{"apt": deb}
		if name, ok := archSonames[soname]; ok {
			packages["pacman"] = name
		}
		if name, ok := fedoraSonames[soname]; ok {
			packages["dnf"] = name
		}
		byPackage[deb] = len(made)
		made = append(made, format.Library{Name: deb, File: soname, Packages: packages})
	}
	return made, nil
}
