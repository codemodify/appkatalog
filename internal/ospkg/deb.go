package ospkg

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"path"
	"sort"
	"strings"
	"time"
)

// WriteDeb writes a Debian binary package (deb(5)): an ar archive of
// debian-binary ("2.0"), control.tar.gz (control, md5sums, conffiles) and
// data.tar.gz (the files, every parent folder listed, as dpkg-deb does).
func WriteDeb(w io.Writer, p Package) error {
	items, err := prepare(&p)
	if err != nil {
		return err
	}
	p.Version = FormatVersion(Deb, p.Version)
	data, err := newSpool()
	if err != nil {
		return err
	}
	defer data.remove()
	if err := debData(data, items, p.Time); err != nil {
		return err
	}
	control, err := debControl(items, p)
	if err != nil {
		return err
	}
	dataSize, err := data.size()
	if err != nil {
		return err
	}
	if _, err := io.WriteString(w, "!<arch>\n"); err != nil {
		return err
	}
	if err := arMember(w, "debian-binary", p.Time, []byte("2.0\n")); err != nil {
		return err
	}
	if err := arMember(w, "control.tar.gz", p.Time, control); err != nil {
		return err
	}
	if err := arHeader(w, "data.tar.gz", p.Time, dataSize); err != nil {
		return err
	}
	if err := data.copyTo(w); err != nil {
		return err
	}
	if dataSize%2 == 1 {
		_, err = w.Write([]byte{'\n'})
	}
	return err
}

// arHeader writes an ar member's header (60 bytes, the common format).
func arHeader(w io.Writer, name string, at time.Time, size int64) error {
	header := fmt.Sprintf("%-16s%-12d%-6d%-6d%-8s%-10d`\n", name, at.Unix(), 0, 0, "100644", size)
	if len(header) != 60 {
		return fmt.Errorf("ar: the member %s does not fit its header", name)
	}
	_, err := io.WriteString(w, header)
	return err
}

func arMember(w io.Writer, name string, at time.Time, data []byte) error {
	if err := arHeader(w, name, at, int64(len(data))); err != nil {
		return err
	}
	if _, err := w.Write(data); err != nil {
		return err
	}
	if len(data)%2 == 1 {
		_, err := w.Write([]byte{'\n'})
		return err
	}
	return nil
}

// debData writes data.tar.gz: "./", then every folder and file, sorted, a
// hard link's content on its first name.
func debData(w io.Writer, items []item, at time.Time) error {
	compressed := gzip.NewWriter(w)
	archive := tar.NewWriter(compressed)
	folders := map[string]bool{}
	for _, each := range items {
		for dir := path.Dir(each.Path); dir != "/"; dir = path.Dir(dir) {
			folders[dir] = true
		}
		if each.Kind == Dir {
			folders[each.Path] = true
		}
	}
	type entry struct {
		path string
		item int // -1 for an implied folder
	}
	entries := []entry{}
	for folder := range folders {
		entries = append(entries, entry{folder, -1})
	}
	for i, each := range items {
		if each.Kind != Dir {
			entries = append(entries, entry{each.Path, i})
		}
	}
	sort.Slice(entries, func(a, b int) bool { return entries[a].path < entries[b].path })
	header := func(name string, kind byte, mode int64) *tar.Header {
		return &tar.Header{Name: name, Typeflag: kind, Mode: mode, Uname: "root", Gname: "root", ModTime: at, Format: tar.FormatGNU}
	}
	if err := archive.WriteHeader(header("./", tar.TypeDir, 0o755)); err != nil {
		return err
	}
	carriers := carrier(items, false)
	for _, each := range entries {
		name := "." + each.path
		if each.item < 0 {
			if err := archive.WriteHeader(header(name+"/", tar.TypeDir, 0o755)); err != nil {
				return err
			}
			continue
		}
		if err := tarItem(archive, items, each.item, name, carriers, header); err != nil {
			return err
		}
	}
	if err := archive.Close(); err != nil {
		return err
	}
	return compressed.Close()
}

// tarItem writes one item (not a folder) as a tar entry named name.
func tarItem(archive *tar.Writer, items []item, i int, name string, carriers map[int]int, header func(string, byte, int64) *tar.Header) error {
	each := items[i]
	switch each.Kind {
	case Symlink:
		entry := header(name, tar.TypeSymlink, 0o777)
		entry.Linkname = each.Target
		return archive.WriteHeader(entry)
	case Dir:
		return archive.WriteHeader(header(name+"/", tar.TypeDir, int64(each.Mode)))
	}
	if carry := carriers[each.group]; carry != i {
		entry := header(name, tar.TypeLink, int64(each.Mode))
		entry.Linkname = linkName(name, items[carry].Path)
		return archive.WriteHeader(entry)
	}
	entry := header(name, tar.TypeReg, int64(each.Mode))
	entry.Size = each.size
	if err := archive.WriteHeader(entry); err != nil {
		return err
	}
	return copyContent(archive, items, i)
}

// linkName is a hard link's target written as the entry's own name is:
// "./usr/bin/x" in a deb, "/usr/local/bin/x" in a pkg.
func linkName(name, target string) string {
	if strings.HasPrefix(name, "./") {
		return "." + target
	}
	return target
}

// debControl is control.tar.gz.
func debControl(items []item, p Package) ([]byte, error) {
	var installed int64
	var sums, conffiles strings.Builder
	for _, each := range items {
		switch each.Kind {
		case Regular:
			installed += (each.size + 1023) / 1024
		case Dir, Symlink:
			installed++
		}
		if each.Kind == Regular || each.Kind == HardLink {
			fmt.Fprintf(&sums, "%s  %s\n", each.md5, strings.TrimPrefix(each.Path, "/"))
			if each.Config {
				fmt.Fprintf(&conffiles, "%s\n", each.Path)
			}
		}
	}
	var control strings.Builder
	field := func(name, value string) {
		if value != "" {
			fmt.Fprintf(&control, "%s: %s\n", name, value)
		}
	}
	field("Package", p.Name)
	field("Version", p.Version)
	field("Architecture", p.Arch) // Go's amd64 and arm64 are Debian's names too
	field("Maintainer", p.Maintainer)
	field("Installed-Size", fmt.Sprint(installed))
	field("Depends", strings.Join(p.Depends, ", "))
	field("Section", "admin")
	field("Priority", "optional")
	field("Homepage", p.Homepage)
	fmt.Fprintf(&control, "Description: %s\n", strings.TrimSpace(p.Summary))
	for _, line := range strings.Split(strings.TrimSpace(p.Description), "\n") {
		if line = strings.TrimRight(line, " \t"); line == "" {
			line = "."
		}
		fmt.Fprintf(&control, " %s\n", line)
	}
	files := []struct{ name, text string }{{"control", control.String()}, {"md5sums", sums.String()}}
	if conffiles.Len() > 0 {
		files = append(files, struct{ name, text string }{"conffiles", conffiles.String()})
	}
	var out bytes.Buffer
	compressed := gzip.NewWriter(&out)
	archive := tar.NewWriter(compressed)
	if err := archive.WriteHeader(&tar.Header{Name: "./", Typeflag: tar.TypeDir, Mode: 0o755, Uname: "root", Gname: "root", ModTime: p.Time, Format: tar.FormatGNU}); err != nil {
		return nil, err
	}
	for _, file := range files {
		if err := archive.WriteHeader(&tar.Header{Name: "./" + file.name, Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(file.text)),
			Uname: "root", Gname: "root", ModTime: p.Time, Format: tar.FormatGNU}); err != nil {
			return nil, err
		}
		if _, err := io.WriteString(archive, file.text); err != nil {
			return nil, err
		}
	}
	if err := archive.Close(); err != nil {
		return nil, err
	}
	if err := compressed.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
