package site

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/codemodify/appkatalog/internal/format"
)

// Categories are the site's categories in their order, from the
// freedesktop main categories of an app's menu entries (spec 2.3); an app
// with none takes the first of its tags that names one, else Other.
// Runtimes (spec 2.5) are their own.
var Categories = []string{"Office", "Media", "Graphics", "Internet", "Development", "Education", "Games", "Science", "Utilities", "System", "Runtimes", "Other"}

var mainCategories = map[string]string{
	"Office": "Office", "AudioVideo": "Media", "Audio": "Media", "Video": "Media", "Graphics": "Graphics",
	"Network": "Internet", "Development": "Development", "Education": "Education", "Game": "Games",
	"Science": "Science", "Utility": "Utilities", "System": "System", "Settings": "System",
}

func category(release format.Release, record format.AppRecord) string {
	if release.Runtime != nil {
		return "Runtimes"
	}
	main := release.MainCommand()
	commands := append([]format.Command{main}, release.Commands...)
	for _, command := range commands {
		if command.Menu == nil {
			continue
		}
		for _, name := range command.Menu.Categories {
			if found, ok := mainCategories[name]; ok {
				return found
			}
		}
	}
	for _, tag := range record.Tags {
		for _, name := range Categories {
			if strings.EqualFold(tag, name) {
				return name
			}
		}
	}
	return "Other"
}

// CategorySlug is a category's anchor.
func CategorySlug(name string) string { return strings.ToLower(name) }

var systems = map[string]string{"linux": "Linux", "windows": "Windows", "darwin": "macOS", "freebsd": "FreeBSD", "openbsd": "OpenBSD", "netbsd": "NetBSD"}
var systemOrder = []string{"linux", "windows", "darwin", "freebsd", "openbsd", "netbsd"}
var arches = map[string]string{"amd64": "x86-64", "arm64": "ARM64", "386": "x86", "arm": "ARM", "riscv64": "RISC-V"}

func systemLabel(goos string) string {
	if label, ok := systems[goos]; ok {
		return label
	}
	return goos
}

func platformLabel(id string) string {
	goos, goarch, _ := strings.Cut(id, "/")
	arch := arches[goarch]
	if arch == "" {
		arch = goarch
	}
	return systemLabel(goos) + " " + arch
}

func platformOrder(id string) string {
	goos, goarch, _ := strings.Cut(id, "/")
	at := slices.Index(systemOrder, goos)
	if at < 0 {
		at = len(systemOrder)
	}
	return fmt.Sprintf("%02d %s %s", at, goos, goarch)
}

// systemsLabel names an OS or a platform key of system_libraries or
// requires ("linux", "darwin/arm64").
func systemsLabel(key string) string {
	if strings.Contains(key, "/") {
		return platformLabel(key)
	}
	return systemLabel(key)
}

// libraries are the release's system libraries, one row per library:
// the systems it is needed on, and per system the packages that bring it
// ("Linux: apt libmpv2, dnf mpv-libs").
func libraries(release format.Release) []LibraryNeed {
	var rows []LibraryNeed
	for _, each := range librariesBySystem(release) {
		line := each.Systems + ": " + strings.ReplaceAll(strings.Join(each.Packages, ", "), ": ", " ")
		if len(each.Packages) == 0 {
			line = each.Systems + ": its own installer"
		}
		found := false
		for i := range rows {
			if rows[i].Name == each.Name {
				rows[i].Systems += ", " + each.Systems
				rows[i].Packages = append(rows[i].Packages, line)
				found = true
			}
		}
		if !found {
			rows = append(rows, LibraryNeed{Systems: each.Systems, Name: each.Name, File: each.File, Packages: []string{line}})
		}
	}
	return rows
}

func librariesBySystem(release format.Release) []LibraryNeed {
	keys := make([]string, 0, len(release.SystemLibraries))
	for key := range release.SystemLibraries {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool { return platformOrder(keys[i]) < platformOrder(keys[j]) })
	var rows []LibraryNeed
	for _, key := range keys {
		for _, library := range release.SystemLibraries[key] {
			managers := make([]string, 0, len(library.Packages))
			for manager := range library.Packages {
				managers = append(managers, manager)
			}
			sort.Slice(managers, func(i, j int) bool {
				return slices.Index(format.PackageManagers, managers[i]) < slices.Index(format.PackageManagers, managers[j])
			})
			var packages []string
			for _, manager := range managers {
				packages = append(packages, manager+": "+library.Packages[manager])
			}
			rows = append(rows, LibraryNeed{Systems: systemsLabel(key), Name: library.Name, File: library.File, Packages: packages})
		}
	}
	return rows
}

// requires are the runtimes the release needs, one row per runtime and
// range, the systems joined.
func requires(release format.Release) []Need {
	keys := make([]string, 0, len(release.Requires))
	for key := range release.Requires {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool { return platformOrder(keys[i]) < platformOrder(keys[j]) })
	var rows []Need
	for _, key := range keys {
		for _, need := range release.Requires[key] {
			found := false
			for i := range rows {
				if rows[i].ID == need.App && rows[i].Versions == need.Versions {
					rows[i].Systems += ", " + systemsLabel(key)
					found = true
				}
			}
			if !found {
				rows = append(rows, Need{ID: need.App, Versions: need.Versions, Systems: systemsLabel(key)})
			}
		}
	}
	return rows
}

// Size is a byte count in words.
func Size(bytes int64) string {
	switch {
	case bytes >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(bytes)/(1<<30))
	case bytes >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(bytes)/(1<<20))
	case bytes >= 1<<10:
		return fmt.Sprintf("%d KB", bytes>>10)
	}
	return fmt.Sprintf("%d bytes", bytes)
}
