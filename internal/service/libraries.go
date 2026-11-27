package service

import (
	"strings"

	"github.com/codemodify/appkatalog/akapi"
	"github.com/codemodify/appkatalog/internal/format"
	"github.com/codemodify/appkatalog/internal/syslib"
)

// uisOf is a release's user interfaces (its commands with a ui role) in
// Run's order: gui, tui, wui.
func uisOf(release format.Release) []akapi.UI {
	var uis []akapi.UI
	for _, kind := range format.UIs {
		for _, command := range release.Commands {
			if command.UI == kind {
				uis = append(uis, akapi.UI{Kind: kind, Command: command.Name})
			}
		}
	}
	return uis
}

// libraries is the machine the libraries are looked for on: Options.Libraries
// for tests, else this one for the platform installed for.
func (thisRef *Service) libraries() syslib.System {
	if thisRef.options.Libraries != nil {
		return thisRef.options.Libraries()
	}
	system := syslib.Local()
	system.GOOS = thisRef.options.GOOS
	return system
}

// needsOf is the system libraries release needs here and the machine has
// not, in words for the UIs (spec 5.1), nil when none. fresh looks again;
// else the last look is taken (a row, at most a minute old). Under the
// lock.
func (thisRef *Service) needsOf(title string, release format.Release, fresh bool) *akapi.Needs {
	libraries := release.LibrariesFor(thisRef.options.GOOS, thisRef.options.GOARCH)
	if len(libraries) == 0 {
		return nil
	}
	now := thisRef.now()
	if fresh || thisRef.libraryLook == nil || now.Sub(thisRef.libraryLooked) > libraryLookAge {
		thisRef.libraryLook, thisRef.libraryLooked = map[string]bool{}, now
	}
	system := thisRef.libraries()
	var missing []format.Library
	for _, library := range libraries {
		folders := system.LibraryFolders(library)
		key := strings.Join(append([]string{library.File}, folders...), "\x00")
		has, ok := thisRef.libraryLook[key]
		if !ok {
			has = system.Has(library.File, folders...)
			thisRef.libraryLook[key] = has
		}
		if !has {
			missing = append(missing, library)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	needs := &akapi.Needs{}
	for _, library := range missing {
		needs.Libraries = append(needs.Libraries, library.Name)
		needs.Files = append(needs.Files, library.File)
	}
	needs.Command, _ = system.Command(missing)
	needs.Text = NeedsText(title, needs)
	return needs
}

// NeedsText is Needs in words, the same in every UI: "Hello needs libmpv
// (libmpv.so.2), which this system does not have. Install it with: sudo
// apt install libmpv2, then Retry."
func NeedsText(title string, needs *akapi.Needs) string {
	var names []string
	for i, name := range needs.Libraries {
		names = append(names, name+" ("+needs.Files[i]+")")
	}
	it := "it"
	if len(names) > 1 {
		it = "them"
	}
	text := title + " needs " + strings.Join(names, ", ") + ", which this system does not have. "
	if needs.Command != "" {
		return text + "Install " + it + " with: " + needs.Command + ", then Retry."
	}
	return text + "Install " + it + " with the system's package manager, then Retry."
}
