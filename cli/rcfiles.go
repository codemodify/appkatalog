//go:build !windows

package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// The interactive shells' start files (the owner, 2026-12-03): a terminal
// window (Konsole, GNOME Terminal) starts a non-login interactive shell,
// which reads ~/.bashrc (bash) or ~/.zshrc (zsh), not the login files
// pathenv writes (~/.profile, ~/.bash_profile, environment.d, fish's
// conf.d). The same guarded block goes in those two: only where the file
// is there or the user's shell is that shell; removed by uninstall as the
// others. App Katalog's until goframework's pathenv writes them (the
// framework request in app-requests.md).

const (
	rcBegin = "# >>> appkatalog (interactive shells) >>>"
	rcEnd   = "# <<< appkatalog (interactive shells) <<<"
)

// rcFiles are the interactive shells' files setup writes in home: ~/.bashrc
// where it is there or bash is the user's shell, ~/.zshrc the same for zsh.
func rcFiles(home string, adding bool) []string {
	shell := filepath.Base(os.Getenv("SHELL"))
	var list []string
	for _, each := range []struct{ file, shell string }{{".bashrc", "bash"}, {".zshrc", "zsh"}} {
		path := filepath.Join(home, each.file)
		if _, err := os.Stat(path); err == nil || !adding || shell == each.shell {
			list = append(list, path)
		}
	}
	return list
}

// rcBlock is the block putting dir first on PATH, once (pathenv's line).
func rcBlock(dir string) string {
	return rcBegin + "\n" + `case ":${PATH}:" in *:'` + dir + `':*) ;; *) PATH='` + dir + `'"${PATH:+:${PATH}}"; export PATH ;; esac` + "\n" + rcEnd + "\n"
}

// withoutBlock is text with App Katalog's block taken out.
func withoutBlock(text string) (string, bool) {
	begin := strings.Index(text, rcBegin)
	if begin < 0 {
		return text, false
	}
	end := strings.Index(text[begin:], rcEnd)
	if end < 0 {
		return text, false // a block cut in two by hand: left as it is
	}
	end += begin + len(rcEnd)
	if end < len(text) && text[end] == '\n' {
		end++
	}
	return text[:begin] + text[end:], true
}

// addRC puts dir on PATH in the interactive shells' files of home; the files
// written.
func addRC(home, dir string) ([]string, error) {
	var written []string
	var failed []error
	for _, path := range rcFiles(home, true) {
		data, err := os.ReadFile(path)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			failed = append(failed, err)
			continue
		}
		text, _ := withoutBlock(string(data))
		if text != "" && !strings.HasSuffix(text, "\n") {
			text += "\n"
		}
		mode := fs.FileMode(0o644)
		if info, err := os.Stat(path); err == nil {
			mode = info.Mode().Perm()
		}
		if err := os.WriteFile(path, []byte(text+rcBlock(dir)), mode); err != nil {
			failed = append(failed, err)
			continue
		}
		written = append(written, path)
	}
	return written, errors.Join(failed...)
}

// removeRC takes App Katalog's block out of the interactive shells' files
// of home (a file it alone made, empty then, goes); the files changed.
func removeRC(home string) []string {
	var changed []string
	for _, path := range rcFiles(home, false) {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		text, found := withoutBlock(string(data))
		if !found {
			continue
		}
		if strings.TrimSpace(text) == "" {
			err = os.Remove(path)
		} else {
			info, _ := os.Stat(path)
			err = os.WriteFile(path, []byte(text), info.Mode().Perm())
		}
		if err == nil {
			changed = append(changed, path)
		}
	}
	return changed
}
