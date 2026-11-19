// Package ospkg writes OS packages from a list of files: a Debian .deb, an
// RPM (version 4, unsigned) and a FreeBSD pkg. Standard library only, and
// reproducible: the same files give the same bytes (entries sorted, one
// fixed time, every file root's, modes as given).
//
// goframework R330: the framework has no package writers yet. This is the
// smallest that ships appkatalog (spec 1.1) until its packaging modules
// land (then the writers go; appkatalog.go, the layout, stays).
package ospkg

import (
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Formats.
const (
	Deb     = "deb"
	RPM     = "rpm"
	FreeBSD = "freebsd"
)

// Formats are the formats Write writes.
var Formats = []string{Deb, RPM, FreeBSD}

// Kind is a file's kind.
type Kind uint8

// Kinds.
const (
	Regular Kind = iota
	Dir
	Symlink
	HardLink
)

// File is one file of a package.
type File struct {
	// Path is where it is installed: absolute, slash-separated, clean.
	Path string
	Kind Kind
	// Mode is its permission bits (0755, 0644).
	Mode fs.FileMode
	// Data is a regular file's content, or Source a file on disk read
	// instead.
	Data   []byte
	Source string
	// Target is where a symbolic link points (a relative target is best),
	// or the Path of the regular file a hard link is another name of.
	Target string
	// Config marks a configuration file the administrator may change
	// (deb conffiles, rpm %config, pkg config).
	Config bool
}

// Package is a package's description and its files. A writer owns the
// directories listed as files (Kind Dir); the deb also lists every parent
// (dpkg's way), the rpm and the pkg only those.
type Package struct {
	// Name is the package's name: lower case letters, digits, +, - and .
	Name string
	// Version is the version: a digit first, then letters, digits and ".",
	// and optionally a prerelease after "-" (1.0-rc1), which each format
	// writes so that it sorts before the release (Versions).
	Version string
	// Release is the rpm's release (default "1").
	Release string
	// Arch is a Go architecture: amd64 or arm64.
	Arch string
	// Summary is one line; Description a paragraph or more.
	Summary, Description string
	// Maintainer is "Name <email>"; License the licence's name; Homepage
	// a URL.
	Maintainer, License, Homepage string
	// Origin is the FreeBSD port origin, category/name (default
	// sysutils/<name>); Prefix the pkg's prefix (default /usr/local).
	Origin, Prefix string
	// Depends are the deb's dependencies ("libnss3", "libasound2t64 |
	// libasound2"), Requires the rpm's (names, as rpm writes a soname:
	// "libnss3.so()(64bit)"), PkgDeps the pkg's.
	Depends, Requires []string
	PkgDeps           []PkgDep
	// Time is every file's and the package's time.
	Time  time.Time
	Files []File
}

// PkgDep is a FreeBSD package's dependency: the package's name, its
// port's origin and the version it was built with.
type PkgDep struct{ Name, Origin, Version string }

// FormatVersion is a version as a format writes it, so that a prerelease
// sorts before its release: deb and rpm 1.0~rc1 (dpkg's and rpm's "~"),
// FreeBSD 1.0.rc1 (pkg version -t: 1.0.rc1 < 1.0, 1.0.beta2 < 1.0.rc1).
func FormatVersion(format, version string) string {
	if format == FreeBSD {
		return strings.Replace(version, "-", ".", 1)
	}
	return strings.Replace(version, "-", "~", 1)
}

var (
	nameRule    = regexp.MustCompile(`^[a-z0-9][a-z0-9+.-]*$`)
	versionRule = regexp.MustCompile(`^[0-9][A-Za-z0-9.]*(-[A-Za-z0-9.]+)?$`)
	releaseRule = regexp.MustCompile(`^[0-9][A-Za-z0-9.+]*$`)
)

// item is a file as the writers use it: checked, sized, hashed.
type item struct {
	File
	size   int64
	sha256 string // hex; a regular file's (a hard link's: its target's)
	md5    string
	// group is the index of the regular file a hard link names (itself for
	// a regular file), and links how many names it has.
	group, links int
}

// prepare checks a package and gives its files sorted by path, hashed.
func prepare(p *Package) ([]item, error) {
	if !nameRule.MatchString(p.Name) {
		return nil, fmt.Errorf("the package name %q: lower case letters, digits, +, - and .", p.Name)
	}
	if !versionRule.MatchString(p.Version) {
		return nil, fmt.Errorf("the version %q: a digit first, then letters, digits and ., optionally -prerelease", p.Version)
	}
	if p.Release == "" {
		p.Release = "1"
	}
	if !releaseRule.MatchString(p.Release) {
		return nil, fmt.Errorf("the release %q: a digit first, then letters, digits, . and +", p.Release)
	}
	if p.Arch != "amd64" && p.Arch != "arm64" {
		return nil, fmt.Errorf("the architecture %q: amd64 or arm64", p.Arch)
	}
	if strings.TrimSpace(p.Summary) == "" || strings.ContainsAny(p.Summary, "\n") {
		return nil, errors.New("the summary: one line")
	}
	if strings.TrimSpace(p.Maintainer) == "" {
		return nil, errors.New("the maintainer: Name <email>")
	}
	if p.Time.IsZero() {
		p.Time = time.Unix(0, 0)
	}
	p.Time = p.Time.UTC().Truncate(time.Second)
	if p.Time.Unix() < 0 || p.Time.Unix() > 1<<32-1 {
		return nil, errors.New("the time: from 1970 to 2106")
	}
	items := make([]item, len(p.Files))
	seen := map[string]bool{}
	for i, file := range p.Files {
		if !path.IsAbs(file.Path) || path.Clean(file.Path) != file.Path || file.Path == "/" || strings.ContainsAny(file.Path, "\x00\n") {
			return nil, fmt.Errorf("the path %q: absolute and clean", file.Path)
		}
		if seen[file.Path] {
			return nil, fmt.Errorf("%s: twice", file.Path)
		}
		seen[file.Path] = true
		if file.Mode&^fs.ModePerm != 0 {
			return nil, fmt.Errorf("%s: the mode %v has more than permission bits", file.Path, file.Mode)
		}
		items[i] = item{File: file}
	}
	sort.Slice(items, func(a, b int) bool { return items[a].Path < items[b].Path })
	index := map[string]int{}
	for i, each := range items {
		index[each.Path] = i
	}
	for i := range items {
		each := &items[i]
		each.group = i
		switch each.Kind {
		case Regular:
			if err := each.hash(); err != nil {
				return nil, err
			}
			each.links++
		case Dir:
		case Symlink:
			if each.Target == "" || strings.ContainsAny(each.Target, "\x00\n") {
				return nil, fmt.Errorf("%s: a link with no target", each.Path)
			}
			each.size = int64(len(each.Target))
		case HardLink:
		default:
			return nil, fmt.Errorf("%s: the kind %d", each.Path, each.Kind)
		}
		if each.Kind != Regular && (each.Data != nil || each.Source != "") {
			return nil, fmt.Errorf("%s: content on a file that is not a regular one", each.Path)
		}
	}
	for i := range items {
		each := &items[i]
		if each.Kind != HardLink {
			continue
		}
		target, ok := index[each.Target]
		if !ok || items[target].Kind != Regular {
			return nil, fmt.Errorf("%s: a hard link of %q, which is not a regular file of the package", each.Path, each.Target)
		}
		each.group, each.size, each.sha256, each.md5 = target, items[target].size, items[target].sha256, items[target].md5
		items[target].links++
	}
	for i := range items {
		if items[i].Kind == HardLink {
			items[i].links = items[items[i].group].links
		}
	}
	return items, nil
}

// hash reads a regular file once: its size and digests.
func (thisRef *item) hash() error {
	reader, err := thisRef.open()
	if err != nil {
		return err
	}
	defer reader.Close()
	sum256, sum5 := sha256.New(), md5.New()
	size, err := io.Copy(io.MultiWriter(sum256, sum5), reader)
	if err != nil {
		return fmt.Errorf("%s: %w", thisRef.Path, err)
	}
	thisRef.size, thisRef.sha256, thisRef.md5 = size, hex.EncodeToString(sum256.Sum(nil)), hex.EncodeToString(sum5.Sum(nil))
	return nil
}

// open opens a regular file's content.
func (thisRef *item) open() (io.ReadCloser, error) {
	if thisRef.Source == "" {
		return io.NopCloser(strings.NewReader(string(thisRef.Data))), nil
	}
	return os.Open(thisRef.Source)
}

// copyContent writes the content of items[i]'s group (a hard link's: its
// target's), checking it still has the size it had when hashed.
func copyContent(w io.Writer, items []item, i int) error {
	source := &items[items[i].group]
	reader, err := source.open()
	if err != nil {
		return err
	}
	defer reader.Close()
	written, err := io.Copy(w, reader)
	if err != nil {
		return fmt.Errorf("%s: %w", source.Path, err)
	}
	if written != source.size {
		return fmt.Errorf("%s changed while it was packed", source.Path)
	}
	return nil
}

// carrier is, for each hard-linked group, which name carries the content
// in an archive: the first in path order (tar, which links to an earlier
// entry), or the last (cpio, rpm's rule).
func carrier(items []item, last bool) map[int]int {
	result := map[int]int{}
	for i, each := range items {
		if each.Kind != Regular && each.Kind != HardLink {
			continue
		}
		if _, set := result[each.group]; !set || last {
			result[each.group] = i
		}
	}
	return result
}

// Write writes the package in a format.
func Write(w io.Writer, format string, p Package) error {
	switch format {
	case Deb:
		return WriteDeb(w, p)
	case RPM:
		return WriteRPM(w, p)
	case FreeBSD:
		return WritePkg(w, p)
	}
	return fmt.Errorf("the format %q: one of %s", format, strings.Join(Formats, ", "))
}

// FileName is the package's file name in a format:
// <name>_<version>_<amd64|arm64>.deb, <name>-<version>-<release>.<x86_64|
// aarch64>.rpm, <name>-<version>.pkg.
func FileName(format string, p Package) (string, error) {
	release := p.Release
	if release == "" {
		release = "1"
	}
	version := FormatVersion(format, p.Version)
	switch format {
	case Deb:
		return fmt.Sprintf("%s_%s_%s.deb", p.Name, version, p.Arch), nil
	case RPM:
		return fmt.Sprintf("%s-%s-%s.%s.rpm", p.Name, version, release, rpmArch(p.Arch)), nil
	case FreeBSD:
		return fmt.Sprintf("%s-%s.pkg", p.Name, version), nil
	}
	return "", fmt.Errorf("the format %q: one of %s", format, strings.Join(Formats, ", "))
}

// spool is a temporary file a writer fills before it knows its size.
type spool struct{ *os.File }

func newSpool() (*spool, error) {
	file, err := os.CreateTemp("", "ospkg-*")
	if err != nil {
		return nil, err
	}
	return &spool{file}, nil
}

// size is the bytes written so far.
func (thisRef *spool) size() (int64, error) { return thisRef.Seek(0, io.SeekCurrent) }

// copyTo writes the spool's whole content.
func (thisRef *spool) copyTo(w io.Writer) error {
	if _, err := thisRef.Seek(0, io.SeekStart); err != nil {
		return err
	}
	_, err := io.Copy(w, thisRef.File)
	return err
}

func (thisRef *spool) remove() {
	thisRef.Close()
	os.Remove(thisRef.Name())
}

func sha256Hex(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}
