// Package unpack is the install pipeline's unpacking (spec 5.1, step 4),
// shared by appkatalogd and the store service's checks (spec 9.2): an
// archive opened within its limits, every name checked, copied into a
// staging folder with links confined and modes made safe, every command's
// program checked there.
package unpack

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/codemodify/appkatalog/internal/format"
	"goframework.io/vfs"
	operations "goframework.io/vfs-operations"
	tar "goframework.io/vfs-source-archive-tar"
	zip "goframework.io/vfs-source-archive-zip"
	disk "goframework.io/vfs-source-disk"
)

// Options are Archive's.
type Options struct {
	// MaxUnpacked caps the archive's unpacked size, in bytes.
	MaxUnpacked int64
	// GOOS and GOARCH are the platform whose command paths are checked.
	GOOS, GOARCH string
}

// Refusal is an archive refused (not a failure to try again).
type Refusal struct{ Err error }

func (thisRef Refusal) Error() string { return thisRef.Err.Error() }
func (thisRef Refusal) Unwrap() error { return thisRef.Err }

func refused(format string, args ...any) error { return Refusal{fmt.Errorf(format, args...)} }

// IsRefusal is whether err is a refusal.
func IsRefusal(err error) bool {
	var r Refusal
	return errors.As(err, &r)
}

// tarSlack is what a tar's headers and padding may add to its files'
// bytes: a header and up to a block of padding for every entry, and long
// names; the precise bound is the walk's sum of the files' sizes against
// the signed size.
const tarSlack = 2048 * format.MaxEntries

// Archive unpacks the archive into staging/tree (spec 5.1, step 4):
// opened with entry and size limits (the signed unpacked size, never above
// the policy's cap); every name checked (safe paths, no two differing by
// case only), only files, folders and links; one top folder stripped when
// it is all the archive holds; copied through vfs-operations into a disk
// FS rooted at the staging folder, links kept only when they resolve
// inside the tree (ConfineLinks), modes made safe (SafeModes); then every
// command's program checked there.
func Archive(ctx context.Context, archive string, file format.File, release format.Release, staging string, options Options) (string, error) {
	limit := options.MaxUnpacked
	if file.Unpacked > limit {
		return "", refused("%s %s unpacks to %d bytes, more than the cap here (%d MB)", release.App, release.Version, file.Unpacked, limit/1_000_000)
	}
	if err := os.MkdirAll(staging, 0o700); err != nil {
		return "", err
	}
	stagingFS, err := disk.Create(staging, 0o700)
	if err != nil {
		return "", err
	}
	defer stagingFS.Close()
	if usage, err := stagingFS.Usage(ctx, "."); err == nil && usage.Available > 0 && usage.Available < file.Unpacked+file.Unpacked/10 {
		return "", fmt.Errorf("not enough free space: %d bytes are needed, %d available", file.Unpacked+file.Unpacked/10, usage.Available)
	}
	folder, err := disk.Open(filepath.Dir(archive))
	if err != nil {
		return "", err
	}
	defer folder.Close()
	var source vfs.FS
	switch file.Format {
	case format.TarXz:
		source, err = tar.Open(ctx, folder, filepath.Base(archive), tar.MaxEntries(format.MaxEntries), tar.MaxUnpacked(min(file.Unpacked+tarSlack, limit+tarSlack)), tar.NoAbsolute())
	case format.Zip:
		source, err = zip.Open(ctx, folder, filepath.Base(archive), zip.MaxEntries(format.MaxEntries), zip.MaxUnpacked(file.Unpacked))
	default:
		err = fmt.Errorf("the format %q", file.Format)
	}
	if err != nil {
		return "", refused("%s %s: the archive does not open within its limits: %v", release.App, release.Version, err)
	}
	defer source.Close()
	// names leading out of the archive ("..") and absolute names (tar's
	// NoAbsolute, goframework R318; zip leaves them out by itself), which
	// the archive readers leave out: refused, not skipped
	if skipping, ok := source.(interface{ Skipped() []string }); ok && len(skipping.Skipped()) > 0 {
		return "", refused("%s %s: entries leading outside the archive or absolute: %q", release.App, release.Version, skipping.Skipped())
	}
	if err := checkNames(ctx, source, file, release); err != nil {
		return "", err
	}
	from := "."
	var roots []vfs.Entry
	for entry, err := range source.List(ctx, ".") {
		if err != nil {
			return "", err
		}
		roots = append(roots, entry)
	}
	if len(roots) == 1 && roots[0].Kind == vfs.FolderKind && !commandsAt(ctx, source, ".", release, options.GOOS, options.GOARCH) &&
		commandsAt(ctx, source, roots[0].Name, release, options.GOOS, options.GOARCH) {
		// agoratool's packages hold <name>/: stripped when the commands are
		// found under it and not without it (an archive holding only bin/
		// keeps it)
		from = roots[0].Name
	}
	job := operations.Copy(ctx, source, from, stagingFS, "tree",
		operations.WithLinks(operations.CopyLinks), operations.ConfineLinks(), operations.SafeModes(), operations.StopOnError())
	if _, err := job.Wait(); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", refused("%s %s: unpacking refused: %v", release.App, release.Version, err)
	}
	tree := filepath.Join(staging, "tree")
	for _, command := range release.Commands {
		path := command.PathFor(options.GOOS, options.GOARCH)
		program := filepath.Join(tree, filepath.FromSlash(path))
		info, err := os.Stat(program)
		switch {
		case err != nil:
			return "", fmt.Errorf("%s %s: the archive has no %s (the command %s)", release.App, release.Version, path, command.Name)
		case !info.Mode().IsRegular():
			return "", fmt.Errorf("%s %s: %s (the command %s) is not a file", release.App, release.Version, path, command.Name)
		case runtime.GOOS != "windows" && options.GOOS != "windows" && info.Mode().Perm()&0o111 == 0:
			return "", fmt.Errorf("%s %s: %s (the command %s) is not executable", release.App, release.Version, path, command.Name)
		}
		if resolved, err := filepath.EvalSymlinks(program); err != nil || !inside(tree, resolved) {
			return "", refused("%s %s: %s leads outside the version's folder", release.App, release.Version, path)
		}
	}
	return tree, nil
}

// commandsAt is whether every command's program is in the archive under
// root.
func commandsAt(ctx context.Context, source vfs.FS, root string, release format.Release, goos, goarch string) bool {
	for _, command := range release.Commands {
		if _, err := source.Stat(ctx, vfs.Join(root, command.PathFor(goos, goarch))); err != nil {
			return false
		}
	}
	return true
}

// inside is whether path is folder or below it.
func inside(folder, path string) bool {
	folder, _ = filepath.EvalSymlinks(folder)
	relative, err := filepath.Rel(folder, path)
	return err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) && !filepath.IsAbs(relative)
}

// checkNames walks the archive before anything is written: every name a
// safe path, none differing from another only by case, only files,
// folders and links, at most MaxEntries, its files' bytes within the
// signed unpacked size.
func checkNames(ctx context.Context, source vfs.FS, file format.File, release format.Release) error {
	seen := map[string]string{}
	var count, total int64
	for entry, err := range vfs.Walk(ctx, source, ".") {
		if err != nil {
			return refused("%s %s: the archive does not read: %v", release.App, release.Version, err)
		}
		if entry.Path == "." {
			continue
		}
		count++
		if count > format.MaxEntries {
			return refused("%s %s: more than %d entries", release.App, release.Version, format.MaxEntries)
		}
		if err := format.CheckSafePath("entry", entry.Path); err != nil {
			return refused("%s %s: an entry's name: %v", release.App, release.Version, err)
		}
		folded := strings.ToLower(entry.Path)
		if other, ok := seen[folded]; ok {
			return refused("%s %s: %q and %q differ only by case", release.App, release.Version, other, entry.Path)
		}
		seen[folded] = entry.Path
		switch entry.Kind {
		case vfs.FileKind:
			total += entry.Size
		case vfs.FolderKind, vfs.LinkKind:
		default:
			return refused("%s %s: %s is a device, a pipe or a socket", release.App, release.Version, entry.Path)
		}
	}
	if total > file.Unpacked {
		return refused("%s %s: the archive's files are %d bytes, more than its signed unpacked size (%d)", release.App, release.Version, total, file.Unpacked)
	}
	return nil
}
