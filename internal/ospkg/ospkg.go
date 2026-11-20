// Package ospkg lays out appkatalog's OS packages (appkatalog.go, spec
// 1.1, 1.2) and writes them with the framework's writers: a Debian .deb
// (packaging-deb), an RPM (packaging-rpm) and a FreeBSD pkg
// (packaging-freebsd-pkg), reproducible from the same files (goframework
// R330, where this package's own writers lived till then).
package ospkg

import (
	"fmt"
	"io"
	"strings"

	deb "goframework.io/packaging-deb"
	pkg "goframework.io/packaging-freebsd-pkg"
	rpm "goframework.io/packaging-rpm"
	packaging "goframework.io/packaging-spec"
)

// Formats.
const (
	Deb     = "deb"
	RPM     = "rpm"
	FreeBSD = "freebsd"
)

// Formats are the formats Write writes.
var Formats = []string{Deb, RPM, FreeBSD}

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
// Depends, the rpm's Requires, the pkg's dependencies.
type Package struct {
	packaging.Package
	Depends, Requires []string
	PkgDeps           []PkgDep
}

// FormatVersion is a version as a format writes it, so that a prerelease
// sorts before its release (deb and rpm 1.0~rc1, FreeBSD 1.0.rc1).
func FormatVersion(format, version string) string {
	switch format {
	case FreeBSD:
		return pkg.Version(version)
	case RPM:
		return rpm.Version(version)
	}
	return deb.Version(version)
}

// Write writes the package in a format.
func Write(w io.Writer, format string, p Package) error {
	switch format {
	case Deb:
		return deb.Write(w, p.Package, deb.Options{Depends: p.Depends})
	case RPM:
		return rpm.Write(w, p.Package, rpm.Options{Requires: p.Requires})
	case FreeBSD:
		return pkg.Write(w, p.Package, pkg.Options{Deps: p.PkgDeps})
	}
	return fmt.Errorf("the format %q: one of %s", format, strings.Join(Formats, ", "))
}

// FileName is the package's file name in a format:
// <name>_<version>_<amd64|arm64>.deb, <name>-<version>-<release>.<x86_64|
// aarch64>.rpm, <name>-<version>.pkg.
func FileName(format string, p Package) (string, error) {
	switch format {
	case Deb:
		return deb.FileName(p.Package), nil
	case RPM:
		return rpm.FileName(p.Package), nil
	case FreeBSD:
		return pkg.FileName(p.Package), nil
	}
	return "", fmt.Errorf("the format %q: one of %s", format, strings.Join(Formats, ", "))
}
