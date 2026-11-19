package ospkg

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

var when = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// program is a fake program: an ELF header for the system and machine,
// then its name.
func program(name string, freebsd bool, machine uint16) []byte {
	header := make([]byte, 64)
	copy(header, "\x7fELF\x02\x01\x01")
	if freebsd {
		header[7] = 9
	}
	binary.LittleEndian.PutUint16(header[16:], 2)
	binary.LittleEndian.PutUint16(header[18:], machine)
	return append(header, []byte("program "+name+"\n")...)
}

// buildFolder is a fake build folder: the programs, and with gui the GUI
// and a runtime beside it (a folder, an executable helper, a file linked
// from elsewhere), and what a package leaves out.
func buildFolder(t *testing.T, freebsd, gui bool) string {
	t.Helper()
	dir := t.TempDir()
	put := func(name string, data []byte, mode os.FileMode) {
		t.Helper()
		file := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, data, mode); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range append(Programs, "appkatalog-packager") {
		put(name, program(name, freebsd, 62), 0o755)
	}
	put(".cef/x", []byte("left out"), 0o644)
	if gui {
		put(GUI, program(GUI, freebsd, 62), 0o755)
		put("libcef.so", []byte("the engine"), 0o755)
		put("cwv_helper", []byte("a helper"), 0o755)
		put("locales/en-US.pak", []byte("English"), 0o644)
		elsewhere := filepath.Join(t.TempDir(), "resources.pak")
		if err := os.WriteFile(elsewhere, []byte("resources"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(elsewhere, filepath.Join(dir, "resources.pak")); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func build(t *testing.T, format, programs string) ([]byte, Package) {
	t.Helper()
	p, err := Appkatalog(AppkatalogOptions{Format: format, Programs: programs, Version: "0.1.0", Arch: "amd64",
		Maintainer: "appkatalog <packages@appkatalog.com>", Time: when})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := Write(&out, format, p); err != nil {
		t.Fatal(err)
	}
	return out.Bytes(), p
}

// entry is a file as read back from a package.
type entry struct {
	mode       int64
	kind       byte
	link, data string
	owner      string
	time       int64
}

func readTar(t *testing.T, data []byte) ([]string, map[string]entry) {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	reader := tar.NewReader(gz)
	var names []string
	files := map[string]entry{}
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		content, _ := io.ReadAll(reader)
		names = append(names, header.Name)
		files[header.Name] = entry{header.Mode, header.Typeflag, header.Linkname, string(content),
			fmt.Sprintf("%d:%d:%s:%s", header.Uid, header.Gid, header.Uname, header.Gname), header.ModTime.Unix()}
	}
	return names, files
}

func readAr(t *testing.T, data []byte) ([]string, map[string][]byte) {
	t.Helper()
	if !bytes.HasPrefix(data, []byte("!<arch>\n")) {
		t.Fatal("not an ar archive")
	}
	data = data[8:]
	var names []string
	members := map[string][]byte{}
	for len(data) > 0 {
		header := string(data[:60])
		if header[58:] != "`\n" {
			t.Fatalf("a bad ar header %q", header)
		}
		name := strings.TrimSpace(header[:16])
		size, err := strconv.Atoi(strings.TrimSpace(header[48:58]))
		if err != nil {
			t.Fatal(err)
		}
		if strings.TrimSpace(header[16:28]) != fmt.Sprint(when.Unix()) || strings.TrimSpace(header[28:34]) != "0" || strings.TrimSpace(header[40:48]) != "100644" {
			t.Fatalf("ar header %q", header)
		}
		names = append(names, name)
		members[name] = data[60 : 60+size]
		data = data[60+size+size%2:]
	}
	return names, members
}

func TestDeb(t *testing.T) {
	data, _ := build(t, Deb, buildFolder(t, false, true))
	names, members := readAr(t, data)
	if !slices.Equal(names, []string{"debian-binary", "control.tar.gz", "data.tar.gz"}) || string(members["debian-binary"]) != "2.0\n" {
		t.Fatalf("members %q", names)
	}
	controlNames, control := readTar(t, members["control.tar.gz"])
	if !slices.Equal(controlNames, []string{"./", "./control", "./md5sums", "./conffiles"}) {
		t.Fatalf("control.tar.gz: %q", controlNames)
	}
	text := control["./control"].data
	for _, want := range []string{"Package: appkatalog\n", "Version: 0.1.0\n", "Architecture: amd64\n", "Maintainer: appkatalog <packages@appkatalog.com>\n", "\nDescription: App market", "\n Each user runs"} {
		if !strings.Contains(text, want) {
			t.Errorf("control has no %q:\n%s", want, text)
		}
	}
	if control["./conffiles"].data != "/etc/profile.d/appkatalog.sh\n" {
		t.Errorf("conffiles %q", control["./conffiles"].data)
	}
	dataNames, files := readTar(t, members["data.tar.gz"])
	if dataNames[0] != "./" || !slices.IsSorted(dataNames) {
		t.Errorf("data.tar.gz is not sorted: %q", dataNames)
	}
	for _, want := range []string{"./usr/", "./usr/bin/", "./usr/lib/", "./usr/lib/appkatalog/", "./usr/lib/appkatalog/locales/", "./etc/profile.d/",
		"./usr/lib/systemd/user/appkatalogd.service", "./usr/share/applications/appkatalog.desktop", "./usr/share/icons/hicolor/48x48/apps/appkatalog.png",
		"./usr/lib/appkatalog/appkatalog-gui", "./usr/lib/appkatalog/libcef.so", "./usr/lib/appkatalog/locales/en-US.pak", "./usr/lib/appkatalog/resources.pak"} {
		if _, ok := files[want]; !ok {
			t.Errorf("data.tar.gz has no %s", want)
		}
	}
	for _, left := range []string{"./usr/bin/appkatalog-packager", "./usr/lib/appkatalog/.cef/", "./usr/lib/appkatalog/appkatalog-packager"} {
		if _, ok := files[left]; ok {
			t.Errorf("data.tar.gz has %s", left)
		}
	}
	for name, each := range files {
		if each.owner != "0:0:root:root" || each.time != when.Unix() {
			t.Errorf("%s: owner %s, time %d", name, each.owner, each.time)
		}
	}
	// appk sorts first, so it carries the content and appkatalog links to it
	if appk, cli := files["./usr/bin/appk"], files["./usr/bin/appkatalog"]; appk.kind != tar.TypeReg || cli.kind != tar.TypeLink || cli.link != "./usr/bin/appk" || appk.mode != 0o755 {
		t.Errorf("appk %+v, appkatalog %+v", appk, cli)
	}
	if gui := files["./usr/bin/appkatalog-gui"]; gui.kind != tar.TypeSymlink || gui.link != "../lib/appkatalog/appkatalog-gui" {
		t.Errorf("the GUI's link %+v", gui)
	}
	if files["./usr/lib/appkatalog/cwv_helper"].mode != 0o755 || files["./usr/lib/appkatalog/locales/en-US.pak"].mode != 0o644 || files["./usr/lib/appkatalog/resources.pak"].data != "resources" {
		t.Error("the runtime's modes or a linked file's content")
	}
	// md5sums: every file, with its content's MD5
	sums := strings.Split(strings.TrimSpace(control["./md5sums"].data), "\n")
	content := func(name string) string {
		each := files[name]
		if each.kind == tar.TypeLink {
			return files[each.link].data
		}
		return each.data
	}
	regular := 0
	for _, each := range files {
		if each.kind == tar.TypeReg || each.kind == tar.TypeLink {
			regular++
		}
	}
	if len(sums) != regular {
		t.Errorf("%d md5sums for %d files", len(sums), regular)
	}
	for _, line := range sums {
		sum, name, _ := strings.Cut(line, "  ")
		got := md5.Sum([]byte(content("./" + name)))
		if hex.EncodeToString(got[:]) != sum {
			t.Errorf("md5sums: %s", line)
		}
	}
	unit := files["./usr/lib/systemd/user/appkatalogd.service"].data
	for _, want := range []string{"ExecStart=/usr/bin/appkatalogd", "Restart=on-failure", "RestartPreventExitStatus=3", "WantedBy=default.target"} {
		if !strings.Contains(unit, want) {
			t.Errorf("the unit has no %q:\n%s", want, unit)
		}
	}
	if profile := files["./etc/profile.d/appkatalog.sh"].data; !strings.Contains(profile, `PATH="${HOME}/.appkatalog/bin${PATH:+:${PATH}}"`) {
		t.Errorf("the profile script:\n%s", profile)
	}
}

// rpmRead parses one header at data, checking it as rpm does (one
// region, its trailer last, data in index order and aligned), and gives
// its tags and its length.
func rpmRead(t *testing.T, data []byte, region uint32) (map[uint32]rpmEntry, int) {
	t.Helper()
	if !bytes.Equal(data[:8], []byte{0x8e, 0xad, 0xe8, 0x01, 0, 0, 0, 0}) {
		t.Fatal("no header magic")
	}
	il, dl := int(binary.BigEndian.Uint32(data[8:])), int(binary.BigEndian.Uint32(data[12:]))
	index, store := data[16:16+16*il], data[16+16*il:16+16*il+dl]
	tags := map[uint32]rpmEntry{}
	end, last := 0, uint32(0)
	for i := range il {
		e := index[16*i:]
		tag, kind, offset, count := binary.BigEndian.Uint32(e), binary.BigEndian.Uint32(e[4:]), int(binary.BigEndian.Uint32(e[8:])), binary.BigEndian.Uint32(e[12:])
		if i == 0 {
			if tag != region || kind != rpmBin || count != 16 || offset != dl-16 {
				t.Fatalf("the region entry %d %d %d %d", tag, kind, offset, count)
			}
			trailer := store[offset:]
			if binary.BigEndian.Uint32(trailer) != region || int32(binary.BigEndian.Uint32(trailer[8:])) != -int32(16*il) {
				t.Fatal("the region's trailer")
			}
			continue
		}
		if tag <= last || offset < end {
			t.Fatalf("tag %d out of order", tag)
		}
		last = tag
		if align := map[uint32]int{rpmInt16: 2, rpmInt32: 4}[kind]; align > 0 && offset%align != 0 {
			t.Fatalf("tag %d not aligned", tag)
		}
		var length int
		switch kind {
		case rpmInt16:
			length = 2 * int(count)
		case rpmInt32:
			length = 4 * int(count)
		case rpmBin:
			length = int(count)
		default:
			for n := uint32(0); n < count; n++ {
				length += bytes.IndexByte(store[offset+length:], 0) + 1
			}
		}
		end = offset + length
		tags[tag] = rpmEntry{tag, kind, count, store[offset:end]}
	}
	return tags, 16 + 16*il + dl
}

func rpmStrings(e rpmEntry) []string {
	return strings.Split(strings.TrimSuffix(string(e.data), "\x00"), "\x00")
}

func rpmInts(e rpmEntry) []uint32 {
	var result []uint32
	for i := 0; i+4 <= len(e.data); i += 4 {
		result = append(result, binary.BigEndian.Uint32(e.data[i:]))
	}
	return result
}

func TestRPM(t *testing.T) {
	data, _ := build(t, RPM, buildFolder(t, false, true))
	if !bytes.HasPrefix(data, []byte{0xed, 0xab, 0xee, 0xdb, 3, 0}) || binary.BigEndian.Uint16(data[78:]) != 5 || !strings.HasPrefix(string(data[10:]), "appkatalog-0.1.0-1\x00") {
		t.Fatal("the lead")
	}
	signature, length := rpmRead(t, data[96:], sigHeaderSignatures)
	start := 96 + length
	start += (8 - start%8) % 8
	main, length := rpmRead(t, data[start:], tagHeaderImmutable)
	header, payload := data[start:start+length], data[start+length:]
	sum := sha256.Sum256(header)
	sum1 := sha1.Sum(header)
	if rpmStrings(signature[sigSHA256])[0] != hex.EncodeToString(sum[:]) || rpmStrings(signature[sigSHA1])[0] != hex.EncodeToString(sum1[:]) {
		t.Error("the header's digests")
	}
	if int(rpmInts(signature[sigSize])[0]) != len(header)+len(payload) {
		t.Error("the signature's size")
	}
	payloadSum := sha256.Sum256(payload)
	if rpmStrings(main[tagPayloadDigest])[0] != hex.EncodeToString(payloadSum[:]) || rpmInts(main[tagFileDigestAlgo])[0] != hashSHA256 {
		t.Error("the payload's digest")
	}
	for tag, want := range map[uint32]string{tagName: "appkatalog", tagVersion: "0.1.0", tagRelease: "1", tagArch: "x86_64", tagOS: "linux",
		tagPayloadFormat: "cpio", tagPayloadComp: "gzip", tagSourceRPM: "appkatalog-0.1.0-1.src.rpm", tagLicense: "The Free License"} {
		if got := rpmStrings(main[tag])[0]; got != want {
			t.Errorf("tag %d: %q, not %q", tag, got, want)
		}
	}
	if main[tagSummary].kind != rpmI18NString || rpmStrings(main[tagI18NTable])[0] != "C" {
		t.Error("the summary's type")
	}
	dirs, bases, indexes := rpmStrings(main[tagDirNames]), rpmStrings(main[tagBaseNames]), rpmInts(main[tagDirIndexes])
	digests, links, users := rpmStrings(main[tagFileDigests]), rpmStrings(main[tagFileLinkTos]), rpmStrings(main[tagFileUserName])
	sizes, inodes, flags := rpmInts(main[tagFileSizes]), rpmInts(main[tagFileInodes]), rpmInts(main[tagFileFlags])
	var paths []string
	for i, base := range bases {
		paths = append(paths, dirs[indexes[i]]+base)
	}
	if !slices.IsSorted(paths) || len(digests) != len(paths) || len(sizes) != len(paths) || len(users) != len(paths) {
		t.Fatalf("the file lists: %q", paths)
	}
	at := map[string]int{}
	for i, each := range paths {
		at[each] = i
	}
	for _, want := range []string{"/usr/bin/appkatalogd", "/usr/bin/appk", "/usr/lib/appkatalog", "/usr/lib/appkatalog/locales", "/usr/lib/systemd/user/appkatalogd.service"} {
		if _, ok := at[want]; !ok {
			t.Errorf("the rpm has no %s", want)
		}
	}
	for _, system := range []string{"/usr", "/usr/bin", "/usr/lib", "/etc/profile.d"} {
		if _, ok := at[system]; ok {
			t.Errorf("the rpm owns %s", system)
		}
	}
	if inodes[at["/usr/bin/appk"]] != inodes[at["/usr/bin/appkatalog"]] || links[at["/usr/bin/appkatalog-gui"]] != "../lib/appkatalog/appkatalog-gui" || flags[at["/etc/profile.d/appkatalog.sh"]] != rpmFileConfig {
		t.Error("the hard link, the symbolic link or the config file")
	}
	// the payload: every file, in the header's order, its digest checked
	gz, err := gzip.NewReader(bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	cpio, err := io.ReadAll(gz)
	if err != nil {
		t.Fatal(err)
	}
	if int(rpmInts(signature[sigPayloadSize])[0]) != len(cpio) {
		t.Error("the payload's size")
	}
	var listed []string
	for len(cpio) > 0 {
		if string(cpio[:6]) != "070701" {
			t.Fatalf("a bad cpio header %q", cpio[:6])
		}
		field := func(n int) int {
			value, err := strconv.ParseUint(string(cpio[6+8*n:14+8*n]), 16, 32)
			if err != nil {
				t.Fatal(err)
			}
			return int(value)
		}
		mode, nlink, mtime, size, nameSize := field(1), field(4), field(5), field(6), field(11)
		name := string(cpio[110 : 110+nameSize-1])
		start := (110 + nameSize + 3) &^ 3
		content := cpio[start : start+size]
		cpio = cpio[(start+size+3)&^3:]
		if name == "TRAILER!!!" {
			break
		}
		path := strings.TrimPrefix(name, ".")
		listed = append(listed, path)
		i, ok := at[path]
		if !ok || mtime != int(when.Unix()) || uint16(mode) != binary.BigEndian.Uint16(main[tagFileModes].data[2*i:]) {
			t.Errorf("cpio %s: not listed, or its mode or time", name)
			continue
		}
		if mode&0o170000 == 0o100000 {
			if size == 0 && nlink > 1 {
				continue // a hard link's content comes on its last name
			}
			got := sha256.Sum256(content)
			if size != int(sizes[i]) || hex.EncodeToString(got[:]) != digests[i] {
				t.Errorf("cpio %s: its size or digest", name)
			}
		}
	}
	if !slices.Equal(listed, paths) {
		t.Errorf("the payload has %q,\nthe header %q", listed, paths)
	}
}

func TestFreeBSD(t *testing.T) {
	data, p := build(t, FreeBSD, buildFolder(t, true, true))
	names, files := readTar(t, data)
	if len(names) < 3 || names[0] != "+COMPACT_MANIFEST" || names[1] != "+MANIFEST" {
		t.Fatalf("entries %q", names)
	}
	var manifest, compact pkgManifest
	if err := json.Unmarshal([]byte(files["+MANIFEST"].data), &manifest); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(files["+COMPACT_MANIFEST"].data), &compact); err != nil {
		t.Fatal(err)
	}
	if manifest.Name != "appkatalog" || manifest.Version != "0.1.0" || manifest.ABI != "FreeBSD:*:amd64" || manifest.Prefix != "/usr/local" ||
		manifest.Origin != "sysutils/appkatalog" || compact.Files != nil || compact.ABI != manifest.ABI || compact.Flatsize != manifest.Flatsize {
		t.Errorf("the manifests: %+v %+v", manifest, compact)
	}
	var flatsize int64
	for name, sum := range manifest.Files {
		each, ok := files[name]
		if !ok {
			t.Errorf("%s is in the manifest, not the archive", name)
			continue
		}
		content := each.data
		switch each.kind {
		case tar.TypeLink:
			content = files[each.link].data
		case tar.TypeSymlink:
			content = each.link
		case tar.TypeReg:
			flatsize += int64(len(content))
		}
		got := sha256.Sum256([]byte(content))
		if sum != "1$"+hex.EncodeToString(got[:]) {
			t.Errorf("%s: %s", name, sum)
		}
		if each.owner != "0:0:root:wheel" {
			t.Errorf("%s: owner %s", name, each.owner)
		}
	}
	if flatsize != manifest.Flatsize {
		t.Errorf("flatsize %d, not %d", manifest.Flatsize, flatsize)
	}
	for _, want := range []string{"/usr/local/bin/appkatalogd", "/usr/local/bin/appk", "/usr/local/etc/profile.d/appkatalog.sh", "/usr/local/lib/appkatalog/libcef.so",
		"/usr/local/share/applications/appkatalog.desktop", "/usr/local/share/icons/hicolor/512x512/apps/appkatalog.png"} {
		if _, ok := manifest.Files[want]; !ok {
			t.Errorf("the manifest has no %s", want)
		}
	}
	if manifest.Directories["/usr/local/lib/appkatalog"] != "y" || !slices.Equal(manifest.Config, []string{"/usr/local/etc/profile.d/appkatalog.sh"}) {
		t.Errorf("directories %v, config %v", manifest.Directories, manifest.Config)
	}
	for _, each := range p.Files {
		if strings.Contains(each.Path, "systemd") {
			t.Errorf("a FreeBSD package with %s", each.Path)
		}
	}
	if len(names)-2 != len(manifest.Files)+len(manifest.Directories) {
		t.Errorf("%d entries for %d files and %d folders", len(names)-2, len(manifest.Files), len(manifest.Directories))
	}
}

// TestReproducible: the same files give the same bytes, whatever their
// times on disk.
func TestReproducible(t *testing.T) {
	for _, format := range Formats {
		folder := buildFolder(t, format == FreeBSD, true)
		first, _ := build(t, format, folder)
		later := time.Now().Add(time.Hour)
		for _, name := range append(Programs, GUI, "libcef.so") {
			if err := os.Chtimes(filepath.Join(folder, name), later, later); err != nil {
				t.Fatal(err)
			}
		}
		if second, _ := build(t, format, folder); !bytes.Equal(first, second) {
			t.Errorf("%s: two builds differ", format)
		}
	}
}

func TestWithoutGUI(t *testing.T) {
	_, p := build(t, Deb, buildFolder(t, false, false))
	for _, each := range p.Files {
		if strings.Contains(each.Path, "appkatalog-gui") || strings.Contains(each.Path, "/share/") || strings.HasPrefix(each.Path, "/usr/lib/appkatalog") {
			t.Errorf("%s without the GUI", each.Path)
		}
	}
	// a GUI without a runtime (desktop-web thin) goes in bin
	folder := buildFolder(t, false, false)
	if err := os.WriteFile(filepath.Join(folder, GUI), program(GUI, false, 62), 0o755); err != nil {
		t.Fatal(err)
	}
	_, p = build(t, RPM, folder)
	if !slices.ContainsFunc(p.Files, func(f File) bool { return f.Path == "/usr/bin/appkatalog-gui" && f.Kind == Regular }) {
		t.Error("a thin GUI is not in /usr/bin")
	}
}

func TestRefused(t *testing.T) {
	folder := buildFolder(t, false, false)
	options := AppkatalogOptions{Format: Deb, Programs: folder, Version: "0.1.0", Arch: "arm64", Maintainer: "m <m@example.com>", Time: when}
	if _, err := Appkatalog(options); err == nil || !strings.Contains(err.Error(), "not an arm64 program") {
		t.Errorf("amd64 programs in an arm64 package: %v", err)
	}
	options.Arch, options.Format = "amd64", FreeBSD
	if _, err := Appkatalog(options); err == nil || !strings.Contains(err.Error(), "not a FreeBSD program") {
		t.Errorf("Linux programs in a FreeBSD package: %v", err)
	}
	options.Format = "msi"
	if _, err := Appkatalog(options); err == nil {
		t.Error("an msi")
	}
	options.Format = Deb
	if err := os.Remove(filepath.Join(folder, "appkatalog-wui")); err != nil {
		t.Fatal(err)
	}
	if _, err := Appkatalog(options); err == nil || !strings.Contains(err.Error(), "no appkatalog-wui") {
		t.Errorf("a missing program: %v", err)
	}
	for _, p := range []Package{
		{Name: "x", Version: "1.0-beta", Arch: "amd64", Summary: "s", Maintainer: "m"},
		{Name: "X", Version: "1.0", Arch: "amd64", Summary: "s", Maintainer: "m"},
		{Name: "x", Version: "1.0", Arch: "386", Summary: "s", Maintainer: "m"},
		{Name: "x", Version: "1.0", Arch: "amd64", Summary: "s", Maintainer: "m", Files: []File{{Path: "/a/../b", Mode: 0o644}}},
		{Name: "x", Version: "1.0", Arch: "amd64", Summary: "s", Maintainer: "m", Files: []File{{Path: "/a", Kind: HardLink, Target: "/b"}}},
	} {
		if err := WriteDeb(io.Discard, p); err == nil {
			t.Errorf("%+v was written", p)
		}
	}
}

func TestFileName(t *testing.T) {
	p := Package{Name: "appkatalog", Version: "0.1.0", Arch: "arm64"}
	for format, want := range map[string]string{Deb: "appkatalog_0.1.0_arm64.deb", RPM: "appkatalog-0.1.0-1.aarch64.rpm", FreeBSD: "appkatalog-0.1.0.pkg"} {
		if got, err := FileName(format, p); err != nil || got != want {
			t.Errorf("%s: %s %v", format, got, err)
		}
	}
}

// TestBrandIcons: a brand's icons folder gives the hicolor PNGs.
func TestBrandIcons(t *testing.T) {
	folder := t.TempDir()
	pngs, err := iconFiles("")
	if err != nil || len(pngs) == 0 {
		t.Fatal(err)
	}
	file := filepath.Join(folder, "hicolor", "64x64", "apps", "appkatalog.png")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, pngs[64], 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := iconFiles(folder)
	if err != nil || len(got) != 1 || !bytes.Equal(got[64], pngs[64]) {
		t.Errorf("%d icons, %v", len(got), err)
	}
	if _, err := iconFiles(t.TempDir()); err == nil {
		t.Error("an empty icons folder")
	}
}
