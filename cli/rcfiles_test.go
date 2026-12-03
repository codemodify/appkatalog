//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestRC: the block goes in an existing ~/.bashrc among the user's lines,
// in ~/.zshrc only where zsh is the shell or the file is there, once on a
// second setup; uninstall takes it out, the user's lines kept, a file it
// alone made gone.
func TestRC(t *testing.T) {
	home := t.TempDir()
	t.Setenv("SHELL", "/bin/bash")
	bashrc, zshrc := filepath.Join(home, ".bashrc"), filepath.Join(home, ".zshrc")
	os.WriteFile(bashrc, []byte("alias ll='ls -l'"), 0o600)
	for range 2 {
		if _, err := addRC(home, "/h/.appkatalog/bin"); err != nil {
			t.Fatal(err)
		}
	}
	data, _ := os.ReadFile(bashrc)
	if strings.Count(string(data), rcBegin) != 1 || !strings.HasPrefix(string(data), "alias ll='ls -l'\n") || !strings.Contains(string(data), "'/h/.appkatalog/bin'") {
		t.Fatalf(".bashrc: %q", data)
	}
	if info, _ := os.Stat(bashrc); info.Mode().Perm() != 0o600 {
		t.Errorf(".bashrc's mode changed: %v", info.Mode())
	}
	if _, err := os.Stat(zshrc); err == nil {
		t.Error(".zshrc made though zsh is not the shell and there was none")
	}
	if _, err := os.Stat(filepath.Join(home, ".bash_profile")); err == nil {
		t.Error(".bash_profile made")
	}
	t.Setenv("SHELL", "/usr/bin/zsh")
	addRC(home, "/h/.appkatalog/bin")
	if _, err := os.Stat(zshrc); err != nil {
		t.Fatal("no .zshrc with zsh the shell")
	}
	if changed := removeRC(home); len(changed) != 2 {
		t.Fatalf("removed from %v", changed)
	}
	data, _ = os.ReadFile(bashrc)
	if string(data) != "alias ll='ls -l'\n" {
		t.Errorf(".bashrc after: %q", data)
	}
	if _, err := os.Stat(zshrc); err == nil {
		t.Error(".zshrc it alone made stays")
	}
}
