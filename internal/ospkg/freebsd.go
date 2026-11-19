package ospkg

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"io"
)

// pkgManifest is a FreeBSD pkg's +MANIFEST (+COMPACT_MANIFEST is the same
// without the files, the folders and the configuration files), as
// pkg-create(8) writes it: JSON, which pkg reads as UCL.
type pkgManifest struct {
	Name         string            `json:"name"`
	Origin       string            `json:"origin"`
	Version      string            `json:"version"`
	Comment      string            `json:"comment"`
	Maintainer   string            `json:"maintainer"`
	WWW          string            `json:"www,omitempty"`
	ABI          string            `json:"abi"`
	Arch         string            `json:"arch"`
	Prefix       string            `json:"prefix"`
	Flatsize     int64             `json:"flatsize"`
	LicenseLogic string            `json:"licenselogic"`
	Licenses     []string          `json:"licenses,omitempty"`
	Desc         string            `json:"desc"`
	Categories   []string          `json:"categories"`
	Deps         map[string]pkgDep `json:"deps,omitempty"`
	Files        map[string]string `json:"files,omitempty"`
	Directories  map[string]string `json:"directories,omitempty"`
	Config       []string          `json:"config,omitempty"`
}

type pkgDep struct {
	Origin  string `json:"origin"`
	Version string `json:"version"`
}

// pkgABI is the ABI a package runs on: any FreeBSD release on the
// architecture (pkg matches it as a pattern), and the older "arch" form.
func pkgABI(arch string) (string, string) {
	if arch == "arm64" {
		return "FreeBSD:*:aarch64", "freebsd:*:aarch64:64"
	}
	return "FreeBSD:*:amd64", "freebsd:*:x86:64"
}

// WritePkg writes a FreeBSD package (pkg(8)'s .pkg): a gzip'd tar of
// +COMPACT_MANIFEST, +MANIFEST, then the files under their absolute
// names, a hard link's content on its first name. The manifest lists
// every file with its SHA-256 as pkg writes it ("1$" and hex: type 1,
// sha256_hex; a link's is the SHA-256 of its target) and the folders the
// package owns.
func WritePkg(w io.Writer, p Package) error {
	items, err := prepare(&p)
	if err != nil {
		return err
	}
	p.Version = FormatVersion(FreeBSD, p.Version)
	if p.Prefix == "" {
		p.Prefix = "/usr/local"
	}
	if p.Origin == "" {
		p.Origin = "sysutils/" + p.Name
	}
	abi, arch := pkgABI(p.Arch)
	description := p.Description
	if description == "" {
		description = p.Summary
	}
	manifest := pkgManifest{Name: p.Name, Origin: p.Origin, Version: p.Version, Comment: p.Summary, Maintainer: p.Maintainer,
		WWW: p.Homepage, ABI: abi, Arch: arch, Prefix: p.Prefix, LicenseLogic: "single", Desc: description, Categories: []string{"sysutils"}}
	if p.License != "" {
		manifest.Licenses = []string{p.License}
	}
	for _, dep := range p.PkgDeps {
		if manifest.Deps == nil {
			manifest.Deps = map[string]pkgDep{}
		}
		manifest.Deps[dep.Name] = pkgDep{dep.Origin, dep.Version}
	}
	for _, each := range items {
		if each.Kind == Regular {
			manifest.Flatsize += each.size
		}
	}
	compact, err := json.Marshal(manifest)
	if err != nil {
		return err
	}
	manifest.Files, manifest.Directories = map[string]string{}, map[string]string{}
	for _, each := range items {
		switch each.Kind {
		case Dir:
			manifest.Directories[each.Path] = "y"
			continue
		case Regular:
			manifest.Files[each.Path] = "1$" + each.sha256
		case HardLink:
			manifest.Files[each.Path] = "1$" + each.sha256
		case Symlink:
			manifest.Files[each.Path] = "1$" + sha256Hex(each.Target)
		}
		if each.Config {
			manifest.Config = append(manifest.Config, each.Path)
		}
	}
	full, err := json.Marshal(manifest)
	if err != nil {
		return err
	}
	compressed := gzip.NewWriter(w)
	archive := tar.NewWriter(compressed)
	header := func(name string, kind byte, mode int64) *tar.Header {
		return &tar.Header{Name: name, Typeflag: kind, Mode: mode, Uname: "root", Gname: "wheel", ModTime: p.Time, Format: tar.FormatGNU}
	}
	for _, file := range []struct {
		name string
		data []byte
	}{{"+COMPACT_MANIFEST", compact}, {"+MANIFEST", full}} {
		entry := header(file.name, tar.TypeReg, 0o644)
		entry.Size = int64(len(file.data))
		if err := archive.WriteHeader(entry); err != nil {
			return err
		}
		if _, err := archive.Write(file.data); err != nil {
			return err
		}
	}
	carriers := carrier(items, false)
	for i, each := range items {
		if err := tarItem(archive, items, i, each.Path, carriers, header); err != nil {
			return err
		}
	}
	if err := archive.Close(); err != nil {
		return err
	}
	return compressed.Close()
}
