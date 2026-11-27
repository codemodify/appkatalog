// Package layoutmove moves appkatalog's folders, once, from where it kept
// them before the suite's one layout (the owner, 2026-11-26) to where they
// are now: the state and the cache out of ~/.appkatalog into the suite's
// data folder (~/.data/appkatalog; the system's data and cache folders),
// the commands' owner files from state/shims to shims, and the GUI's
// desktop-web folder to ~/.data/appkatalog-gui. A folder moves only when
// its new place does not exist: nothing is ever overwritten, and a folder
// already moved stays as it is. A move keeps the files' permissions: a
// rename where it can, else a copy that keeps them and the old folder
// removed after.
package layoutmove

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/codemodify/appkatalog/internal/launch"
)

// Layout moves layout's folders from their places before 2026-11-26
// (everything under its Root): Root/state/shims to Shims, Root/state to
// State, Root/cache to Cache. It returns what moved, "from -> to" each.
func Layout(layout launch.Layout) ([]string, error) {
	var moved []string
	old := filepath.Join(layout.Root, "state")
	steps := [][2]string{
		{filepath.Join(old, "shims"), layout.Shims()},
		{old, layout.State()},
		{filepath.Join(layout.Root, "cache"), layout.Cache()},
	}
	for _, step := range steps {
		done, err := Folder(step[0], step[1])
		if err != nil {
			return moved, err
		}
		if done {
			moved = append(moved, step[0]+" -> "+step[1])
		}
	}
	return moved, nil
}

// Folder moves the folder from to to, when from exists, to does not and
// they are not the same; true when it moved. to's parent is made (0700).
func Folder(from, to string) (bool, error) {
	if filepath.Clean(from) == filepath.Clean(to) {
		return false, nil
	}
	info, err := os.Lstat(from)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.IsDir() {
		return false, fmt.Errorf("%s is not a folder", from)
	}
	if _, err := os.Lstat(to); err == nil {
		return false, nil // already there: never overwritten
	} else if !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return false, err
	}
	if err := os.Rename(from, to); err == nil {
		return true, nil
	}
	// another file system: a copy keeping the permissions, into a folder
	// beside to that is renamed when whole, then the old one removed
	partial := to + ".moving"
	if err := os.RemoveAll(partial); err != nil {
		return false, err
	}
	if err := copyTree(from, partial); err != nil {
		os.RemoveAll(partial)
		return false, fmt.Errorf("moving %s to %s: %w", from, to, err)
	}
	if err := os.Rename(partial, to); err != nil {
		os.RemoveAll(partial)
		return false, err
	}
	return true, os.RemoveAll(from)
}

// copyTree copies a folder's files, folders and links, keeping their
// permissions.
func copyTree(from, to string) error {
	return filepath.WalkDir(from, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}
		target := filepath.Join(to, relative)
		info, err := entry.Info()
		if err != nil {
			return err
		}
		switch {
		case entry.IsDir():
			if err := os.MkdirAll(target, 0o700); err != nil {
				return err
			}
			return os.Chmod(target, info.Mode().Perm())
		case entry.Type()&fs.ModeSymlink != 0:
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}
			return os.Symlink(link, target)
		case entry.Type().IsRegular():
			return copyFile(path, target, info.Mode().Perm())
		}
		return nil // a socket or a device: not appkatalog's to keep
	})
}

func copyFile(from, to string, mode fs.FileMode) error {
	source, err := os.Open(from)
	if err != nil {
		return err
	}
	defer source.Close()
	target, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(target, source); err != nil {
		target.Close()
		return err
	}
	if err := target.Close(); err != nil {
		return err
	}
	return os.Chmod(to, mode) // past the umask
}
