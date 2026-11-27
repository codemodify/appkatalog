// Package syslib checks for the system libraries a release declares
// (format.Release.SystemLibraries, spec 2.3 and 5.1) and says how this
// system installs the missing ones: the exact command for its package
// manager. appkatalog never runs it (no sudo of its own): the person does,
// then Retry checks again.
package syslib

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/codemodify/appkatalog/internal/format"
)

// System is what a check looks at; tests stand in for it.
type System struct {
	// GOOS is the system (runtime.GOOS).
	GOOS string
	// Folders are the library folders searched, in order.
	Folders []string
	// Managers are the package managers found, the preferred first.
	Managers []string
}

// Local is this machine.
func Local() System {
	return System{GOOS: runtime.GOOS, Folders: Folders(runtime.GOOS), Managers: Managers(runtime.GOOS)}
}

// Missing is the libraries of libraries not found in the system's
// library folders.
func (thisRef System) Missing(libraries []format.Library) []format.Library {
	var missing []format.Library
	for _, library := range libraries {
		if !thisRef.Has(library.File) {
			missing = append(missing, library)
		}
	}
	return missing
}

// Has is whether a file named file, or file followed by "." and more, is
// in one of the folders (case aside on Windows and macOS).
func (thisRef System) Has(file string) bool {
	fold := thisRef.GOOS == "windows" || thisRef.GOOS == "darwin"
	if fold {
		file = strings.ToLower(file)
	}
	for _, folder := range thisRef.Folders {
		if _, err := os.Stat(filepath.Join(folder, file)); err == nil {
			return true
		}
		entries, err := os.ReadDir(folder)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			name := entry.Name()
			if fold {
				name = strings.ToLower(name)
			}
			if name == file || strings.HasPrefix(name, file+".") {
				return true
			}
		}
	}
	return false
}

// Command is the command that installs missing on this system, by the
// first of its package managers that has a package for each; "" when
// none has. Manager is that one's name.
func (thisRef System) Command(missing []format.Library) (command, manager string) {
	for _, manager := range thisRef.Managers {
		var names []string
		for _, library := range missing {
			if name := library.Packages[manager]; name != "" {
				if !slices.Contains(names, name) {
					names = append(names, name)
				}
			} else {
				names = nil
				break
			}
		}
		if len(names) > 0 {
			return installLine(manager, names), manager
		}
	}
	return "", ""
}

// installLine is manager's command line installing names, with sudo
// where the manager needs root (the person runs it, not appkatalog).
func installLine(manager string, names []string) string {
	packages := strings.Join(names, " ")
	switch manager {
	case "apt":
		return "sudo apt install " + packages
	case "dnf":
		return "sudo dnf install " + packages
	case "pacman":
		return "sudo pacman -S " + packages
	case "apk":
		return "sudo apk add " + packages
	case "zypper":
		return "sudo zypper install " + packages
	case "pkg":
		return "sudo pkg install " + packages
	case "pkg_add":
		return "doas pkg_add " + packages
	case "pkgin":
		return "sudo pkgin install " + packages
	case "brew":
		return "brew install " + packages
	case "winget":
		lines := make([]string, len(names))
		for i, name := range names {
			lines[i] = "winget install --exact --id " + name
		}
		return strings.Join(lines, " && ")
	case "choco":
		return "choco install " + packages + " (in an administrator's terminal)"
	}
	return ""
}

// Folders are goos's library folders: the loader's own and the package
// managers' (Linux's ld.so.conf and musl's path file read too; then
// LD_LIBRARY_PATH, DYLD_LIBRARY_PATH or Windows' System32 and PATH).
func Folders(goos string) []string {
	var folders []string
	add := func(list ...string) {
		for _, folder := range list {
			if folder != "" && filepath.IsAbs(folder) && !slices.Contains(folders, folder) {
				folders = append(folders, folder)
			}
		}
	}
	switch goos {
	case "windows":
		root := os.Getenv("SystemRoot")
		if root == "" {
			root = `C:\Windows`
		}
		add(filepath.Join(root, "System32"))
		add(filepath.SplitList(os.Getenv("PATH"))...)
		return folders
	case "darwin":
		add(filepath.SplitList(os.Getenv("DYLD_LIBRARY_PATH"))...)
		add("/opt/homebrew/lib", "/usr/local/lib", "/opt/local/lib", "/usr/lib")
		return folders
	}
	add(filepath.SplitList(os.Getenv("LD_LIBRARY_PATH"))...)
	if goos == "linux" {
		add(ldConf("/etc/ld.so.conf", 0)...)
		if paths, _ := filepath.Glob("/etc/ld-musl-*.path"); len(paths) > 0 {
			for _, path := range paths {
				data, _ := os.ReadFile(path)
				add(strings.FieldsFunc(string(data), func(r rune) bool { return r == ':' || r == '\n' || r == ' ' })...)
			}
		}
		triplets, _ := filepath.Glob("/usr/lib/*-linux-*")
		add(triplets...)
		triplets, _ = filepath.Glob("/lib/*-linux-*")
		add(triplets...)
		add("/lib64", "/usr/lib64")
	}
	add("/lib", "/usr/lib", "/usr/local/lib")
	switch goos {
	case "freebsd":
		add("/usr/local/lib/compat")
		add(ldHints()...) // the ports' own folders, as ldconfig has them
	case "openbsd":
		add("/usr/X11R6/lib")
	case "netbsd":
		add("/usr/pkg/lib", "/usr/X11R7/lib")
	}
	return folders
}

// ldConf is the folders an ld.so.conf names, its includes followed.
func ldConf(path string, depth int) []string {
	if depth > 4 {
		return nil
	}
	file, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer file.Close()
	var folders []string
	lines := bufio.NewScanner(file)
	for lines.Scan() {
		line := strings.TrimSpace(lines.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if rest, ok := strings.CutPrefix(line, "include "); ok {
			pattern := strings.TrimSpace(rest)
			if !filepath.IsAbs(pattern) {
				pattern = filepath.Join(filepath.Dir(path), pattern)
			}
			included, _ := filepath.Glob(pattern)
			for _, each := range included {
				folders = append(folders, ldConf(each, depth+1)...)
			}
			continue
		}
		folders = append(folders, line)
	}
	return folders
}

// ldHints is FreeBSD's ports' library folders (/usr/local/libdata/
// ldconfig/*: each file a folder per line).
func ldHints() []string {
	var folders []string
	paths, _ := filepath.Glob("/usr/local/libdata/ldconfig/*")
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		folders = append(folders, strings.Fields(string(data))...)
	}
	return folders
}

// Managers are goos's package managers found, the system's own first:
// Linux by /etc/os-release (ID, then ID_LIKE), then those on PATH; the
// BSDs' own; macOS Homebrew; Windows winget, then Chocolatey.
func Managers(goos string) []string {
	switch goos {
	case "freebsd":
		return []string{"pkg"}
	case "openbsd":
		return []string{"pkg_add"}
	case "netbsd":
		return []string{"pkgin"}
	case "darwin":
		return []string{"brew"}
	case "windows":
		var found []string
		for _, manager := range []string{"winget", "choco"} {
			if _, err := exec.LookPath(manager); err == nil {
				found = append(found, manager)
			}
		}
		if len(found) == 0 {
			found = []string{"winget"} // Windows 11's own: shown even when not found
		}
		return found
	}
	data, _ := os.ReadFile("/etc/os-release")
	found := linuxManagers(string(data))
	for _, each := range []struct{ manager, program string }{{"apt", "apt-get"}, {"dnf", "dnf"}, {"pacman", "pacman"}, {"apk", "apk"}, {"zypper", "zypper"}} {
		if slices.Contains(found, each.manager) {
			continue
		}
		if _, err := exec.LookPath(each.program); err == nil {
			found = append(found, each.manager)
		}
	}
	return found
}

// linuxManagers is the package managers an os-release names by its ID and
// ID_LIKE.
func linuxManagers(osRelease string) []string {
	var ids []string
	for _, line := range strings.Split(osRelease, "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if ok && (key == "ID" || key == "ID_LIKE") {
			ids = append(ids, strings.Fields(strings.Trim(value, `"'`))...)
		}
	}
	var found []string
	for _, id := range ids {
		manager := ""
		switch id {
		case "debian", "ubuntu", "linuxmint", "pop", "raspbian":
			manager = "apt"
		case "fedora", "rhel", "centos", "rocky", "almalinux":
			manager = "dnf"
		case "arch", "manjaro", "endeavouros":
			manager = "pacman"
		case "alpine":
			manager = "apk"
		case "opensuse", "suse", "opensuse-leap", "opensuse-tumbleweed", "sles":
			manager = "zypper"
		}
		if manager != "" && !slices.Contains(found, manager) {
			found = append(found, manager)
		}
	}
	return found
}
