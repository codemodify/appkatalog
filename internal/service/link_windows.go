package service

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"unicode/utf16"
)

// newFolderLink makes link point at the folder target. Windows: a
// symbolic link needs Developer Mode or a privilege an ordinary user
// lacks, so where os.Symlink is refused a junction (a mount point) is made
// instead, which any user may make for a folder (goframework R423 asks
// vfs-source-disk for it).
func newFolderLink(target, link string) error {
	if err := os.Symlink(target, link); err == nil {
		return nil
	}
	return junction(target, link)
}

// replaceLink puts fresh (a link newFolderLink made) at path: Windows
// cannot rename a folder over another, so the old link goes first.
func replaceLink(fresh, path string) error {
	if err := os.Rename(fresh, path); err == nil {
		return nil
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.Rename(fresh, path)
}

const (
	fsctlSetReparsePoint   = 0x000900A4
	ioReparseTagMountPoint = 0xA0000003
)

// junction makes link an empty folder whose reparse point mounts target.
func junction(target, link string) error {
	target, err := filepath.Abs(target)
	if err != nil {
		return err
	}
	if err := os.Mkdir(link, 0o755); err != nil {
		return err
	}
	substitute := utf16.Encode([]rune(`\??\` + target))
	print := utf16.Encode([]rune(target))
	// REPARSE_DATA_BUFFER, MountPointReparseBuffer: the substitute name and
	// the print name, each NUL-terminated
	names := append(append(append(substitute, 0), print...), 0)
	data := make([]byte, 8+8+2*len(names))
	put16 := func(at int, value int) { data[at], data[at+1] = byte(value), byte(value>>8) }
	tag := uint32(ioReparseTagMountPoint)
	data[0], data[1], data[2], data[3] = byte(tag), byte(tag>>8), byte(tag>>16), byte(tag>>24)
	put16(4, 8+2*len(names))         // ReparseDataLength
	put16(8, 0)                      // SubstituteNameOffset
	put16(10, 2*len(substitute))     // SubstituteNameLength
	put16(12, 2*(len(substitute)+1)) // PrintNameOffset
	put16(14, 2*len(print))          // PrintNameLength
	for i, unit := range names {
		put16(16+2*i, int(unit))
	}
	name, err := syscall.UTF16PtrFromString(link)
	if err != nil {
		os.Remove(link)
		return err
	}
	handle, err := syscall.CreateFile(name, syscall.GENERIC_WRITE, 0, nil, syscall.OPEN_EXISTING,
		syscall.FILE_FLAG_OPEN_REPARSE_POINT|syscall.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		os.Remove(link)
		return err
	}
	var returned uint32
	err = syscall.DeviceIoControl(handle, fsctlSetReparsePoint, &data[0], uint32(len(data)), nil, 0, &returned, nil)
	syscall.CloseHandle(handle)
	if err != nil {
		os.Remove(link)
		return &os.LinkError{Op: "junction", Old: target, New: link, Err: err}
	}
	return nil
}
