//go:build !windows

package service

import "os"

// newFolderLink makes link point at the folder target: a symbolic link.
func newFolderLink(target, link string) error { return os.Symlink(target, link) }

// replaceLink puts fresh at path: one rename, atomically.
func replaceLink(fresh, path string) error { return os.Rename(fresh, path) }
