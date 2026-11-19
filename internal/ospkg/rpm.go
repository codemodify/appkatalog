package ospkg

import (
	"bytes"
	"compress/gzip"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"path"
	"sort"
	"strings"
)

// The RPM v4 file (rpm's lib/rpmlead.c, lib/header.c, lib/rpmtag.h): a
// 96-byte lead, the signature header (padded to 8 bytes), the main header
// and the payload, a gzip'd cpio "newc" archive. Both headers are one
// immutable region each (the region tag first, its trailer the data's last
// 16 bytes), entries sorted by tag, their data in that order, aligned.

// Header data types.
const (
	rpmInt16       = 3
	rpmInt32       = 4
	rpmString      = 6
	rpmBin         = 7
	rpmStringArray = 8
	rpmI18NString  = 9
)

// Tags.
const (
	sigHeaderSignatures = 62
	sigSHA1             = 269
	sigSHA256           = 273
	sigSize             = 1000
	sigPayloadSize      = 1007

	tagHeaderImmutable  = 63
	tagI18NTable        = 100
	tagName             = 1000
	tagVersion          = 1001
	tagRelease          = 1002
	tagSummary          = 1004
	tagDescription      = 1005
	tagBuildTime        = 1006
	tagSize             = 1009
	tagLicense          = 1014
	tagGroup            = 1016
	tagURL              = 1020
	tagOS               = 1021
	tagArch             = 1022
	tagFileSizes        = 1028
	tagFileModes        = 1030
	tagFileRdevs        = 1033
	tagFileMtimes       = 1034
	tagFileDigests      = 1035
	tagFileLinkTos      = 1036
	tagFileFlags        = 1037
	tagFileUserName     = 1039
	tagFileGroupName    = 1040
	tagSourceRPM        = 1044
	tagProvideName      = 1047
	tagRequireFlags     = 1048
	tagRequireName      = 1049
	tagRequireVersion   = 1050
	tagFileDevices      = 1095
	tagFileInodes       = 1096
	tagFileLangs        = 1097
	tagProvideFlags     = 1112
	tagProvideVersion   = 1113
	tagDirIndexes       = 1116
	tagBaseNames        = 1117
	tagDirNames         = 1118
	tagPayloadFormat    = 1124
	tagPayloadComp      = 1125
	tagPayloadFlags     = 1126
	tagFileDigestAlgo   = 5011
	tagPayloadDigest    = 5092
	tagPayloadDigestAlg = 5093
)

const (
	rpmSenseLess   = 0x02
	rpmSenseEqual  = 0x08
	rpmSenseRPMLib = 0x1000000
	rpmFileConfig  = 1
	hashSHA256     = 8 // PGPHASHALGO_SHA256
)

// rpmHeader is a header being built.
type rpmHeader struct{ entries []rpmEntry }

type rpmEntry struct {
	tag, kind, count uint32
	data             []byte
}

func (thisRef *rpmHeader) add(tag, kind, count uint32, data []byte) {
	if count > 0 {
		thisRef.entries = append(thisRef.entries, rpmEntry{tag, kind, count, data})
	}
}

func (thisRef *rpmHeader) str(tag uint32, value string) {
	thisRef.add(tag, rpmString, 1, append([]byte(value), 0))
}

func (thisRef *rpmHeader) i18n(tag uint32, value string) {
	thisRef.add(tag, rpmI18NString, 1, append([]byte(value), 0))
}

func (thisRef *rpmHeader) strs(tag uint32, values []string) {
	var data []byte
	for _, value := range values {
		data = append(append(data, value...), 0)
	}
	thisRef.add(tag, rpmStringArray, uint32(len(values)), data)
}

func (thisRef *rpmHeader) int32s(tag uint32, values ...uint32) {
	data := make([]byte, 4*len(values))
	for i, value := range values {
		binary.BigEndian.PutUint32(data[4*i:], value)
	}
	thisRef.add(tag, rpmInt32, uint32(len(values)), data)
}

func (thisRef *rpmHeader) int16s(tag uint32, values ...uint16) {
	data := make([]byte, 2*len(values))
	for i, value := range values {
		binary.BigEndian.PutUint16(data[2*i:], value)
	}
	thisRef.add(tag, rpmInt16, uint32(len(values)), data)
}

// bytes is the header as stored: the magic, the counts, the index (the
// region's entry first), the data with the region's trailer last.
func (thisRef *rpmHeader) bytes(region uint32) []byte {
	entries := append([]rpmEntry(nil), thisRef.entries...)
	sort.SliceStable(entries, func(a, b int) bool { return entries[a].tag < entries[b].tag })
	var data []byte
	index := make([]byte, 0, 16*(len(entries)+1))
	put := func(tag, kind, offset, count uint32) {
		index = binary.BigEndian.AppendUint32(index, tag)
		index = binary.BigEndian.AppendUint32(index, kind)
		index = binary.BigEndian.AppendUint32(index, offset)
		index = binary.BigEndian.AppendUint32(index, count)
	}
	var body []byte
	for _, entry := range entries {
		align := map[uint32]int{rpmInt16: 2, rpmInt32: 4}[entry.kind]
		for align > 0 && len(data)%align != 0 {
			data = append(data, 0)
		}
		offset := uint32(len(data))
		data = append(data, entry.data...)
		body = binary.BigEndian.AppendUint32(body, entry.tag)
		body = binary.BigEndian.AppendUint32(body, entry.kind)
		body = binary.BigEndian.AppendUint32(body, offset)
		body = binary.BigEndian.AppendUint32(body, entry.count)
	}
	count := uint32(len(entries) + 1)
	put(region, rpmBin, uint32(len(data)), 16)
	index = append(index, body...)
	data = binary.BigEndian.AppendUint32(data, region)
	data = binary.BigEndian.AppendUint32(data, rpmBin)
	data = binary.BigEndian.AppendUint32(data, uint32(-int32(16*count)))
	data = binary.BigEndian.AppendUint32(data, 16)
	out := []byte{0x8e, 0xad, 0xe8, 0x01, 0, 0, 0, 0}
	out = binary.BigEndian.AppendUint32(out, count)
	out = binary.BigEndian.AppendUint32(out, uint32(len(data)))
	return append(append(out, index...), data...)
}

func rpmArch(arch string) string {
	if arch == "arm64" {
		return "aarch64"
	}
	return "x86_64"
}

// WriteRPM writes an RPM package, unsigned (rpm -K says "digests OK"): the
// signature header holds the main header's SHA-1 and SHA-256 and the
// sizes; the main header the package, its files (owned folders included),
// the payload's SHA-256; the payload a gzip'd cpio newc archive, "./"
// names, a hard-linked file's content on its last name.
func WriteRPM(w io.Writer, p Package) error {
	items, err := prepare(&p)
	if err != nil {
		return err
	}
	p.Version = FormatVersion(RPM, p.Version)
	payload, err := newSpool()
	if err != nil {
		return err
	}
	defer payload.remove()
	digest := sha256.New()
	compressed := gzip.NewWriter(io.MultiWriter(payload, digest))
	counter := &counting{w: compressed}
	if err := rpmCpio(counter, items, p); err != nil {
		return err
	}
	if err := compressed.Close(); err != nil {
		return err
	}
	payloadSize, err := payload.size()
	if err != nil {
		return err
	}
	header, err := rpmMain(items, p, hex.EncodeToString(digest.Sum(nil)))
	if err != nil {
		return err
	}
	if int64(len(header))+payloadSize > 1<<32-1 || counter.n > 1<<32-1 {
		return fmt.Errorf("%s: over 4 GiB, which this writer does not do", p.Name)
	}
	var signature rpmHeader
	sum1, sum256 := sha1.Sum(header), sha256.Sum256(header)
	signature.str(sigSHA1, hex.EncodeToString(sum1[:]))
	signature.str(sigSHA256, hex.EncodeToString(sum256[:]))
	signature.int32s(sigSize, uint32(int64(len(header))+payloadSize))
	signature.int32s(sigPayloadSize, uint32(counter.n))
	sig := signature.bytes(sigHeaderSignatures)
	for len(sig)%8 != 0 {
		sig = append(sig, 0)
	}
	lead := make([]byte, 96)
	copy(lead, []byte{0xed, 0xab, 0xee, 0xdb, 3, 0})
	// type 0 (binary), then the architecture's number (1 x86, 19 aarch64)
	archNumber := uint16(1)
	if p.Arch == "arm64" {
		archNumber = 19
	}
	binary.BigEndian.PutUint16(lead[8:], archNumber)
	copy(lead[10:76], fmt.Sprintf("%s-%s-%s", p.Name, p.Version, p.Release))
	lead[75] = 0
	binary.BigEndian.PutUint16(lead[76:], 1) // Linux
	binary.BigEndian.PutUint16(lead[78:], 5) // a header-style signature
	for _, part := range [][]byte{lead, sig, header} {
		if _, err := w.Write(part); err != nil {
			return err
		}
	}
	return payload.copyTo(w)
}

// counting counts the bytes written through it.
type counting struct {
	w io.Writer
	n int64
}

func (thisRef *counting) Write(data []byte) (int, error) {
	n, err := thisRef.w.Write(data)
	thisRef.n += int64(n)
	return n, err
}

// rpmMain is the main header: the package, its requirements on rpm
// itself, every file it lists (the folders it owns included).
func rpmMain(items []item, p Package, payloadDigest string) ([]byte, error) {
	var h rpmHeader
	h.strs(tagI18NTable, []string{"C"})
	h.str(tagName, p.Name)
	h.str(tagVersion, p.Version)
	h.str(tagRelease, p.Release)
	h.i18n(tagSummary, p.Summary)
	description := p.Description
	if description == "" {
		description = p.Summary
	}
	h.i18n(tagDescription, description)
	h.int32s(tagBuildTime, uint32(p.Time.Unix()))
	if p.License != "" {
		h.str(tagLicense, p.License)
	}
	h.i18n(tagGroup, "Unspecified")
	if p.Homepage != "" {
		h.str(tagURL, p.Homepage)
	}
	h.str(tagOS, "linux")
	h.str(tagArch, rpmArch(p.Arch))
	h.str(tagSourceRPM, fmt.Sprintf("%s-%s-%s.src.rpm", p.Name, p.Version, p.Release))
	full := p.Version + "-" + p.Release
	h.strs(tagProvideName, []string{p.Name})
	h.int32s(tagProvideFlags, rpmSenseEqual)
	h.strs(tagProvideVersion, []string{full})
	requires := []struct{ name, version string }{
		{"rpmlib(CompressedFileNames)", "3.0.4-1"},
		{"rpmlib(FileDigests)", "4.6.0-1"},
		{"rpmlib(PayloadFilesHavePrefix)", "4.0-1"},
	}
	if strings.Contains(p.Version, "~") {
		requires = append(requires, struct{ name, version string }{"rpmlib(TildeInVersions)", "4.10.0-1"})
	}
	var names, versions []string
	var flags []uint32
	for _, name := range p.Requires {
		names, versions, flags = append(names, name), append(versions, ""), append(flags, 0)
	}
	for _, each := range requires {
		names, versions = append(names, each.name), append(versions, each.version)
		flags = append(flags, rpmSenseLess|rpmSenseEqual|rpmSenseRPMLib)
	}
	h.strs(tagRequireName, names)
	h.int32s(tagRequireFlags, flags...)
	h.strs(tagRequireVersion, versions)

	var sizes, mtimes, fileFlags, devices, inodes, dirIndexes []uint32
	var modes, rdevs []uint16
	var digests, linkTos, users, groups, langs, baseNames, dirNames []string
	dirIndex := map[string]uint32{}
	var total int64
	for _, each := range items {
		dir, base := path.Split(each.Path)
		at, ok := dirIndex[dir]
		if !ok {
			at = uint32(len(dirNames))
			dirIndex[dir] = at
			dirNames = append(dirNames, dir)
		}
		dirIndexes, baseNames = append(dirIndexes, at), append(baseNames, base)
		mode, digest, link := rpmMode(each), "", ""
		switch each.Kind {
		case Regular, HardLink:
			digest = each.sha256
			if each.Kind == Regular {
				total += each.size
			}
		case Symlink:
			link = each.Target
		}
		var flag uint32
		if each.Config {
			flag = rpmFileConfig
		}
		size := each.size
		if each.Kind == Dir {
			size = 0
		}
		sizes, mtimes, fileFlags = append(sizes, uint32(size)), append(mtimes, uint32(p.Time.Unix())), append(fileFlags, flag)
		devices, inodes = append(devices, 1), append(inodes, uint32(each.group+1))
		modes, rdevs = append(modes, mode), append(rdevs, 0)
		digests, linkTos = append(digests, digest), append(linkTos, link)
		users, groups, langs = append(users, "root"), append(groups, "root"), append(langs, "")
	}
	h.int32s(tagSize, uint32(min(total, 1<<32-1)))
	h.int32s(tagFileSizes, sizes...)
	h.int16s(tagFileModes, modes...)
	h.int16s(tagFileRdevs, rdevs...)
	h.int32s(tagFileMtimes, mtimes...)
	h.strs(tagFileDigests, digests)
	h.strs(tagFileLinkTos, linkTos)
	h.int32s(tagFileFlags, fileFlags...)
	h.strs(tagFileUserName, users)
	h.strs(tagFileGroupName, groups)
	h.int32s(tagFileDevices, devices...)
	h.int32s(tagFileInodes, inodes...)
	h.strs(tagFileLangs, langs)
	h.int32s(tagDirIndexes, dirIndexes...)
	h.strs(tagBaseNames, baseNames)
	h.strs(tagDirNames, dirNames)
	h.str(tagPayloadFormat, "cpio")
	h.str(tagPayloadComp, "gzip")
	h.str(tagPayloadFlags, "6")
	h.int32s(tagFileDigestAlgo, hashSHA256)
	h.strs(tagPayloadDigest, []string{payloadDigest})
	h.int32s(tagPayloadDigestAlg, hashSHA256)
	return h.bytes(tagHeaderImmutable), nil
}

// rpmMode is a file's st_mode: its type and permissions.
func rpmMode(each item) uint16 {
	perm := uint16(each.Mode & fs.ModePerm)
	switch each.Kind {
	case Dir:
		return 0o040000 | perm
	case Symlink:
		return 0o120777
	}
	return 0o100000 | perm
}

// rpmCpio writes the payload: a cpio "newc" archive of every item, in the
// header's order, and its trailer.
func rpmCpio(w io.Writer, items []item, p Package) error {
	carriers := carrier(items, true)
	entry := func(name string, inode, mode, links uint32, size int64) error {
		var header bytes.Buffer
		fmt.Fprintf(&header, "070701%08x%08x%08x%08x%08x%08x%08x%08x%08x%08x%08x%08x%08x",
			inode, mode, 0, 0, links, uint32(p.Time.Unix()), uint32(size), 0, 0, 0, 0, len(name)+1, 0)
		header.WriteString(name)
		header.WriteByte(0)
		for header.Len()%4 != 0 {
			header.WriteByte(0)
		}
		_, err := w.Write(header.Bytes())
		return err
	}
	pad := func(size int64) error {
		if size%4 != 0 {
			_, err := w.Write(make([]byte, 4-size%4))
			return err
		}
		return nil
	}
	for i, each := range items {
		mode, inode := uint32(rpmMode(each)), uint32(each.group+1)
		name := "." + each.Path
		switch each.Kind {
		case Dir:
			if err := entry(name, inode, mode, 2, 0); err != nil {
				return err
			}
		case Symlink:
			if err := entry(name, inode, mode, 1, each.size); err != nil {
				return err
			}
			if _, err := io.WriteString(w, each.Target); err != nil {
				return err
			}
			if err := pad(each.size); err != nil {
				return err
			}
		default:
			size := int64(0)
			if carriers[each.group] == i {
				size = each.size
			}
			if err := entry(name, inode, mode, uint32(each.links), size); err != nil {
				return err
			}
			if size > 0 {
				if err := copyContent(w, items, i); err != nil {
					return err
				}
				if err := pad(size); err != nil {
					return err
				}
			}
		}
	}
	return entry("TRAILER!!!", 0, 0, 1, 0)
}
