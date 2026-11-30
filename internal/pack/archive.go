package pack

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/codemodify/appkatalog/internal/format"
	"goframework.io/vfs"
	tar "goframework.io/vfs-source-archive-tar"
	zip "goframework.io/vfs-source-archive-zip"
	disk "goframework.io/vfs-source-disk"
)

// item is an entry of a platform's dist folder, as it goes into the
// archive.
type item struct {
	path       string // "/"-separated, relative to the dist folder
	kind       vfs.Kind
	size       int64
	executable bool
	target     string // a symlink's
	linkOf     string // a hard link's first name, packed before it
}

// tree is a dist folder read: its entries in the order they are packed
// (each folder before what it holds, names sorted bytewise element by
// element), and the total of its regular files.
type tree struct {
	items    []item
	unpacked int64
}

// scanDist reads a platform's dist folder and checks it: symlinks
// relative and leading inside the folder, devices, FIFOs and sockets
// refused, the entries and depth within the client's limits.
func scanDist(ctx context.Context, folder string) (tree, error) {
	var result tree
	fsys, err := disk.Open(folder)
	if err != nil {
		return result, err
	}
	defer fsys.Close()
	real, err := filepath.EvalSymlinks(folder)
	if err != nil {
		return result, err
	}
	firsts := map[vfs.ID]string{}
	for entry, err := range vfs.Walk(ctx, fsys, ".") {
		if err != nil {
			return result, err
		}
		name := entry.Path
		if !utf8.ValidString(name) || strings.ContainsFunc(name, func(r rune) bool { return unicode.IsControl(r) || r == '\\' }) {
			return result, refuse(name, "a name of UTF-8 without control characters or \\")
		}
		if strings.Count(name, "/")+1 > format.MaxDepth {
			return result, refuse(name, "deeper than %d levels", format.MaxDepth)
		}
		if len(result.items) >= format.MaxEntries {
			return result, refuse(folder, "more than %d entries", format.MaxEntries)
		}
		switch entry.Kind {
		case vfs.FolderKind:
			result.items = append(result.items, item{path: name, kind: vfs.FolderKind})
		case vfs.LinkKind:
			stat, err := fsys.Stat(ctx, name)
			if err != nil {
				return result, err
			}
			target := stat.Target
			if target == "" {
				raw, err := os.Readlink(filepath.Join(folder, filepath.FromSlash(name)))
				if err != nil {
					return result, err
				}
				target = filepath.ToSlash(raw)
			}
			if err := checkLink(folder, real, name, target); err != nil {
				return result, err
			}
			result.items = append(result.items, item{path: name, kind: vfs.LinkKind, target: target})
		case vfs.FileKind:
			stat, err := fsys.Stat(ctx, name)
			if err != nil {
				return result, err
			}
			one := item{path: name, kind: vfs.FileKind, size: stat.Size, executable: stat.Mode&0o111 != 0}
			if stat.Links > 1 && stat.ID.Known() {
				id := stat.ID
				id.Born = 0
				if first, ok := firsts[id]; ok {
					one.linkOf = first
				} else {
					firsts[id] = name
				}
			}
			result.unpacked += one.size
			result.items = append(result.items, one)
		default:
			return result, refuse(name, "a device, a FIFO or a socket: an archive holds files, folders and links only")
		}
	}
	slices.SortStableFunc(result.items, func(a, b item) int { return comparePaths(a.path, b.path) })
	// a hard link's first name, in the packing order, is the file
	firstOf := map[string]string{}
	for i := range result.items {
		one := &result.items[i]
		if one.kind != vfs.FileKind {
			continue
		}
		group := one.path
		if one.linkOf != "" {
			group = one.linkOf
		}
		if first, ok := firstOf[group]; ok {
			one.linkOf = first
		} else {
			firstOf[group] = one.path
			one.linkOf = ""
		}
	}
	return result, nil
}

// comparePaths orders paths element by element, bytewise: a folder before
// what it holds.
func comparePaths(a, b string) int {
	as, bs := strings.Split(a, "/"), strings.Split(b, "/")
	for i := 0; i < len(as) && i < len(bs); i++ {
		if c := strings.Compare(as[i], bs[i]); c != 0 {
			return c
		}
	}
	return cmp.Compare(len(as), len(bs))
}

// checkLink refuses a link whose target is absolute or leads outside the
// dist folder: by its text, and where it exists, by where the OS resolves
// it (a chain of links each inside on paper can lead out).
func checkLink(folder, real, name, target string) error {
	if target == "" || path.IsAbs(target) || filepath.IsAbs(target) || strings.HasPrefix(target, "\\") || filepath.VolumeName(target) != "" {
		return refuse(name, "a link to %q: absolute links are refused", target)
	}
	joined := path.Join(path.Dir(name), target)
	if joined == ".." || strings.HasPrefix(joined, "../") {
		return refuse(name, "a link to %q leads outside the platform folder", target)
	}
	resolved, err := filepath.EvalSymlinks(filepath.Join(folder, filepath.FromSlash(name)))
	if err != nil {
		return nil // dangling: its text alone decides
	}
	inside, err := filepath.Rel(real, resolved)
	if err != nil || inside == ".." || strings.HasPrefix(inside, ".."+string(filepath.Separator)) || filepath.IsAbs(inside) {
		return refuse(name, "a link to %q leads outside the platform folder", target)
	}
	return nil
}

// archiveFS is what both archive writers are.
type archiveFS interface {
	vfs.FS
	Abort() error
}

// pack writes a platform's dist folder as an archive named name in out:
// entries in tree order, every folder, file and link at the time at (the
// writers' Times, goframework R317), owner and group "0" (tar), modes 0644
// and 0755, so the same tree packs to the same bytes every time; a zip
// holds a hard link as a copy (zip has none). Then the archive is opened
// again and compared with the tree.
func pack(ctx context.Context, folder string, content tree, out vfs.FS, name, kind string, at time.Time) error {
	source, err := disk.Open(folder)
	if err != nil {
		return err
	}
	defer source.Close()
	var writer archiveFS
	if kind == format.Zip {
		writer, err = zip.Create(ctx, out, name, zip.Times(at))
	} else {
		writer, err = tar.Create(ctx, out, name, tar.Compress(tar.Xz), tar.Times(at))
	}
	if err != nil {
		return err
	}
	if err := writeEntries(ctx, source, content, writer, kind, at); err != nil {
		writer.Abort()
		return err
	}
	if err := writer.Close(); err != nil {
		return err
	}
	return checkArchive(ctx, out, name, kind, content)
}

func writeEntries(ctx context.Context, source vfs.FS, content tree, writer archiveFS, kind string, at time.Time) error {
	var owner []vfs.Option
	if kind != format.Zip {
		owner = []vfs.Option{vfs.Owner("0", "0")}
	}
	options := append([]vfs.Option{vfs.Modified(at)}, owner...)
	for _, one := range content.items {
		switch {
		case one.kind == vfs.FolderKind:
			if err := writer.Mkdir(ctx, one.path, append(owner, vfs.Mode(0o755))...); err != nil {
				return err
			}
		case one.kind == vfs.LinkKind:
			if err := writer.Symlink(ctx, one.target, one.path); err != nil {
				return err
			}
		case one.linkOf != "" && kind != format.Zip:
			if err := writer.Link(ctx, one.linkOf, one.path); err != nil {
				return err
			}
		default:
			mode := vfs.FileMode(0o644)
			if one.executable {
				mode = 0o755
			}
			if err := copyEntry(ctx, source, one, writer, append(options, vfs.Mode(mode), vfs.SizeHint(one.size))); err != nil {
				return err
			}
		}
	}
	return nil
}

func copyEntry(ctx context.Context, source vfs.FS, one item, writer vfs.FS, options []vfs.Option) error {
	file, err := source.Open(ctx, one.path)
	if err != nil {
		return err
	}
	defer file.Close()
	entry, err := writer.Create(ctx, one.path, options...)
	if err != nil {
		return err
	}
	copied, err := io.Copy(entry, io.LimitReader(file, one.size+1))
	if err == nil && copied != one.size {
		err = fmt.Errorf("%s: %d bytes, %d when the folder was read (it changed while packing)", one.path, copied, one.size)
	}
	if err != nil {
		entry.Abort()
		return err
	}
	return entry.Close()
}

// checkArchive opens the archive just written and compares it with the
// tree: the same paths, kinds, sizes and link targets.
func checkArchive(ctx context.Context, out vfs.FS, name, kind string, content tree) error {
	var archive vfs.FS
	var err error
	if kind == format.Zip {
		archive, err = zip.Open(ctx, out, name, zip.MaxEntries(format.MaxEntries))
	} else {
		archive, err = tar.Open(ctx, out, name, tar.MaxEntries(format.MaxEntries), tar.MaxUnpacked(content.unpacked+int64(len(content.items)+16)*4096+1<<20))
	}
	if err != nil {
		return fmt.Errorf("%s: written, but does not read back: %w", name, err)
	}
	defer archive.Close()
	want := map[string]item{}
	for _, one := range content.items {
		want[one.path] = one
	}
	seen := 0
	for entry, err := range vfs.Walk(ctx, archive, ".") {
		if err != nil {
			return fmt.Errorf("%s: written, but does not read back: %w", name, err)
		}
		one, ok := want[entry.Path]
		if !ok {
			return fmt.Errorf("%s: holds %q, which the dist folder has not", name, entry.Path)
		}
		seen++
		if entry.Kind != one.kind || one.kind == vfs.FileKind && entry.Size != one.size ||
			one.kind == vfs.LinkKind && entry.Target != "" && entry.Target != one.target {
			return fmt.Errorf("%s: %q reads back as a %s of %d bytes, not the %s of %d bytes packed", name, entry.Path, entry.Kind, entry.Size, one.kind, one.size)
		}
	}
	if seen != len(want) {
		return fmt.Errorf("%s: reads back %d entries, %d were packed", name, seen, len(want))
	}
	return nil
}

// hashFile is a file's size and SHA-256 in lowercase hex.
func hashFile(ctx context.Context, fsys vfs.FS, name string) (int64, string, error) {
	file, err := fsys.Open(ctx, name)
	if err != nil {
		return 0, "", err
	}
	defer file.Close()
	sum := sha256.New()
	size, err := io.Copy(sum, file)
	if err != nil {
		return 0, "", err
	}
	return size, hex.EncodeToString(sum.Sum(nil)), nil
}

// checkCommands checks that each command's path for a platform is a file
// of its dist folder, executable on a POSIX host for a POSIX platform.
func checkCommands(commands []format.Command, platform string, content tree) error {
	goos, goarch, _ := strings.Cut(platform, "/")
	files := map[string]item{}
	links := map[string]string{}
	for _, one := range content.items {
		switch one.kind {
		case vfs.FileKind:
			files[one.path] = one
		case vfs.LinkKind:
			links[one.path] = path.Join(path.Dir(one.path), one.target)
		}
	}
	for i, command := range commands {
		field := fmt.Sprintf("commands[%d].path", i)
		where := command.PathFor(goos, goarch)
		if where == "" {
			return refuse(field, "no path for %s", platform)
		}
		resolved := where
		for range 40 {
			next, ok := links[resolved]
			if !ok {
				break
			}
			resolved = next
		}
		found, ok := files[resolved]
		if !ok {
			return refuse(field, "%s: %q is not a file of the %s folder", command.Name, where, platform)
		}
		if goos != "windows" && runtime.GOOS != "windows" && !found.executable {
			return refuse(field, "%s: %q in the %s folder is not executable (chmod +x)", command.Name, where, platform)
		}
	}
	return nil
}

// cefFiles are the files of a CEF runtime beside a fat program (CEF's
// Release distribution's and fat-native's), on Linux and Windows.
var cefFiles = []string{
	"libcef.so", "libchromium_webview.so", "cwv_helper", "chrome-sandbox", "libEGL.so", "libGLESv2.so",
	"libvk_swiftshader.so", "libvulkan.so.1", "vk_swiftshader_icd.json",
	"libcef.dll", "chromium_webview.dll", "cwv_helper.exe", "chrome_elf.dll", "d3dcompiler_47.dll", "dxcompiler.dll",
	"dxil.dll", "libEGL.dll", "libGLESv2.dll", "vk_swiftshader.dll", "vulkan-1.dll", "bootstrap.exe", "bootstrapc.exe",
	"icudtl.dat", "resources.pak", "chrome_100_percent.pak", "chrome_200_percent.pak",
	"v8_context_snapshot.bin", "snapshot_blob.bin",
}

// withoutCEF is a dist tree without CEF's files: in each folder holding
// libcef.so or libcef.dll, the files cefFiles names and its locales/
// folder; the count left out.
func withoutCEF(content tree) (tree, int) {
	folders := map[string]bool{}
	for _, one := range content.items {
		if base := path.Base(one.path); one.kind == vfs.FileKind && (base == "libcef.so" || base == "libcef.dll") {
			folders[path.Dir(one.path)] = true
		}
	}
	if len(folders) == 0 {
		return content, 0
	}
	var kept tree
	left := 0
	for _, one := range content.items {
		dir := path.Dir(one.path)
		cef := folders[dir] && slices.Contains(cefFiles, path.Base(one.path))
		for folder := range folders {
			locales := path.Join(folder, "locales")
			if folder == "." {
				locales = "locales"
			}
			if one.path == locales || strings.HasPrefix(one.path, locales+"/") {
				cef = true
			}
		}
		if cef {
			left++
			continue
		}
		kept.items = append(kept.items, one)
		if one.kind == vfs.FileKind {
			kept.unpacked += one.size
		}
	}
	return kept, left
}
