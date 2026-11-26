// Package ospkg lays out appkatalog's OS packages (appkatalog.go,
// windows_macos.go, spec 1.1, 1.2) and writes them with the framework's
// writers: a Debian .deb (packaging-deb), an RPM (packaging-rpm), a FreeBSD
// pkg (packaging-freebsd-pkg) (goframework R330), a Windows Installer .msi
// (packaging-msi) and a macOS installer .pkg (packaging-macos-pkg)
// (R380), reproducible from the same files.
package ospkg

import (
	"fmt"
	"io"
	"strconv"
	"strings"

	deb "goframework.io/packaging-deb"
	pkg "goframework.io/packaging-freebsd-pkg"
	macpkg "goframework.io/packaging-macos-pkg"
	msi "goframework.io/packaging-msi"
	pacman "goframework.io/packaging-pacman"
	rpm "goframework.io/packaging-rpm"
	packaging "goframework.io/packaging-spec"
)

// Formats.
const (
	Deb     = "deb"
	RPM     = "rpm"
	FreeBSD = "freebsd"
	MSI     = "msi"
	MacOS   = "macos"
	Pacman  = "pacman" // Arch Linux's .pkg.tar.zst (goframework R403)
)

// Formats are the formats Write writes.
var Formats = []string{Deb, RPM, Pacman, FreeBSD, MSI, MacOS}

// File is one file of a package, and its kinds, packaging-spec's.
type File = packaging.File

// Kinds.
const (
	Regular  = packaging.Regular
	Dir      = packaging.Dir
	Symlink  = packaging.Symlink
	HardLink = packaging.HardLink
)

// PkgDep is a FreeBSD package's dependency.
type PkgDep = pkg.Dep

// Package is a package and what its format's writer adds: the deb's
// Depends, the rpm's Requires, the pkg's dependencies; the MSI's
// UpgradeCode, product name and Start menu shortcuts; the macOS package's
// identifier.
type Package struct {
	packaging.Package
	Depends, Requires []string
	PkgDeps           []PkgDep
	UpgradeCode       string
	ProductName       string
	Shortcuts         []msi.Shortcut
	Identifier        string
}

// FormatVersion is a version as a format writes it, so that a prerelease
// sorts before its release (deb and rpm 1.0~rc1, FreeBSD 1.0.rc1).
func FormatVersion(format, version string) string {
	switch format {
	case FreeBSD:
		return pkg.Version(version)
	case RPM:
		return rpm.Version(version)
	case MSI:
		return msi.Version(version)
	case MacOS:
		return macpkg.Version(version)
	case Pacman:
		return pacman.Version(version)
	}
	return deb.Version(version)
}

// msiDated is a dated version (the owner's YYYY.MM.DD and YYYY.MM.DD.N,
// 2026-11-25) as an MSI's ProductVersion can hold it (its major and minor
// at most 255, its build at most 65535): YYYY-2000, MM, DD*1000+N, so
// later dates and later builds of a day stay larger; any other version as
// it is. (Reported to goframework: packaging-msi could take dated
// versions itself.)
func msiDated(version string) string {
	parts := strings.Split(version, ".")
	if len(parts) != 3 && len(parts) != 4 {
		return version
	}
	numbers := make([]int, 4)
	for i, part := range parts {
		number, err := strconv.Atoi(part)
		if err != nil || number < 0 || part == "" {
			return version
		}
		numbers[i] = number
	}
	year, month, day, n := numbers[0], numbers[1], numbers[2], numbers[3]
	if year < 2000 || year > 2255 || month < 1 || month > 12 || day < 1 || day > 31 || n > 999 {
		return version
	}
	return fmt.Sprintf("%d.%d.%d", year-2000, month, day*1000+n)
}

// Write writes the package in a format.
func Write(w io.Writer, format string, p Package) error {
	switch format {
	case Deb:
		return deb.Write(w, p.Package, deb.Options{Depends: p.Depends})
	case RPM:
		return rpm.Write(w, p.Package, rpm.Options{Requires: p.Requires})
	case Pacman:
		return pacman.Write(w, p.Package, pacman.Options{Depends: p.Depends})
	case FreeBSD:
		return pkg.Write(w, p.Package, pkg.Options{Deps: p.PkgDeps})
	case MSI:
		inMSI := p.Package
		inMSI.Version = msiDated(p.Version)
		return msi.Write(w, inMSI, msi.Options{UpgradeCode: p.UpgradeCode, ProductName: p.ProductName, InstallDir: p.Name, Shortcuts: p.Shortcuts})
	case MacOS:
		return macpkg.Write(w, p.Package, macpkg.Options{Identifier: p.Identifier})
	}
	return fmt.Errorf("the format %q: one of %s", format, strings.Join(Formats, ", "))
}

// FileName is the package's file name in a format:
// <name>_<version>_<amd64|arm64>.deb, <name>-<version>-<release>.<x86_64|
// aarch64>.rpm, <name>-<version>-<release>-<x86_64|aarch64>.pkg.tar.zst
// (Arch), <name>-<version>.pkg (FreeBSD and macOS),
// <name>-<version>-<x64|arm64>.msi.
func FileName(format string, p Package) (string, error) {
	switch format {
	case Deb:
		return deb.FileName(p.Package), nil
	case RPM:
		return rpm.FileName(p.Package), nil
	case Pacman:
		return pacman.FileName(p.Package), nil
	case FreeBSD:
		return pkg.FileName(p.Package), nil
	case MSI:
		return msi.FileName(p.Package), nil
	case MacOS:
		return macpkg.FileName(p.Package), nil
	}
	return "", fmt.Errorf("the format %q: one of %s", format, strings.Join(Formats, ", "))
}
