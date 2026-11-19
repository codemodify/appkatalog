package ospkg

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/codemodify/appkatalog/internal/icons"
	"goframework.io/app-plugin/client/ensure"
	spec "goframework.io/system-service-spec"
	systemd "goframework.io/system-service-systemd/manage"
)

// appkatalog's OS packages (spec 1.1): the programs in the system place,
// appk a hard link of appkatalog, appkatalogd's user unit (Linux), PATH
// for login shells, and, with the GUI, its menu entry and icons. Nothing
// runs per user at install: the user's first `appkatalog setup` or GUI
// start makes ~/.appkatalog, installs the user service and sets PATH.

// Programs are the programs a package needs, in its build folder.
var Programs = []string{"appkatalogd", "appkatalog", "appkatalog-shim", "appkatalog-tui", "appkatalog-wui"}

// GUI is the GUI's program, packed when the build folder has it; with
// files beside it (desktop-web fat's runtime), they all go in the lib
// folder, the GUI linked from bin.
const GUI = "appkatalog-gui"

// AppkatalogOptions are Appkatalog's.
type AppkatalogOptions struct {
	// Format is Deb, RPM or FreeBSD.
	Format string
	// Programs is the build folder; Icons what `brand build` wrote into
	// OUT/icons (hicolor/<n>x<n>/apps/appkatalog.png), or "" for
	// appkatalog's own mark.
	Programs, Icons string
	// Name is the package's name (default appkatalog); Version its
	// version; Arch amd64 or arm64; Maintainer "Name <email>".
	Name, Version, Arch, Maintainer string
	// Time is the files' time (reproducible builds: SOURCE_DATE_EPOCH's).
	Time time.Time
}

// places are a system's folders.
type places struct {
	bin, lib, profile, share, unit string
}

func placesFor(format string) places {
	if format == FreeBSD {
		return places{"/usr/local/bin", "/usr/local/lib", "/usr/local/etc/profile.d", "/usr/local/share", ""}
	}
	return places{"/usr/bin", "/usr/lib", "/etc/profile.d", "/usr/share", "/usr/lib/systemd/user"}
}

// Appkatalog lays out appkatalog's package from a build folder.
func Appkatalog(options AppkatalogOptions) (Package, error) {
	if options.Name == "" {
		options.Name = "appkatalog"
	}
	p := Package{Name: options.Name, Version: options.Version, Arch: options.Arch, Maintainer: options.Maintainer,
		Summary:     "App market: find, install and update apps from signed registries",
		Description: "appkatalog installs, updates and removes apps listed in signed registries, for each user in ~/.appkatalog.\nIt has a daemon (appkatalogd, a user service), a CLI (appkatalog, also appk), a terminal UI, a web UI and a desktop UI.\nEach user runs `appkatalog setup` once (the desktop UI does it at its first start).",
		License:     "The Free License", Homepage: "https://appkatalog.com", Time: options.Time}
	switch options.Format {
	case Deb, RPM, FreeBSD:
	default:
		return p, fmt.Errorf("the format %q: one of %s", options.Format, strings.Join(Formats, ", "))
	}
	if options.Arch != "amd64" && options.Arch != "arm64" {
		return p, fmt.Errorf("the architecture %q: amd64 or arm64", options.Arch)
	}
	at := placesFor(options.Format)
	entries, err := os.ReadDir(options.Programs)
	if err != nil {
		return p, fmt.Errorf("the programs: %w", err)
	}
	present := map[string]bool{}
	for _, entry := range entries {
		present[entry.Name()] = true
	}
	for _, program := range Programs {
		if !present[program] {
			return p, fmt.Errorf("%s has no %s (the programs: %s, and optionally %s)", options.Programs, program, strings.Join(Programs, ", "), GUI)
		}
	}
	add := func(file File) { p.Files = append(p.Files, file) }
	program := func(name, to string) error {
		source := filepath.Join(options.Programs, name)
		if err := checkProgram(source, options.Format, options.Arch); err != nil {
			return err
		}
		add(File{Path: to, Mode: 0o755, Source: source})
		return nil
	}
	for _, name := range Programs {
		if err := program(name, path.Join(at.bin, name)); err != nil {
			return p, err
		}
	}
	add(File{Path: path.Join(at.bin, "appk"), Kind: HardLink, Target: path.Join(at.bin, "appkatalog"), Mode: 0o755})
	if present[GUI] {
		var runtime []string
		for _, entry := range entries {
			if name := entry.Name(); isRuntime(name) {
				runtime = append(runtime, name)
			}
		}
		if len(runtime) == 0 {
			if err := program(GUI, path.Join(at.bin, GUI)); err != nil {
				return p, err
			}
		} else {
			lib := path.Join(at.lib, options.Name)
			add(File{Path: lib, Kind: Dir, Mode: 0o755})
			if err := program(GUI, path.Join(lib, GUI)); err != nil {
				return p, err
			}
			for _, name := range runtime {
				if err := addTree(&p, filepath.Join(options.Programs, name), path.Join(lib, name)); err != nil {
					return p, err
				}
			}
			add(File{Path: path.Join(at.bin, GUI), Kind: Symlink, Target: "../lib/" + options.Name + "/" + GUI})
		}
		add(File{Path: path.Join(at.share, "applications", "appkatalog.desktop"), Mode: 0o644, Data: []byte(desktopEntry)})
		pngs, err := iconFiles(options.Icons)
		if err != nil {
			return p, err
		}
		for _, size := range icons.Freedesktop {
			if data, ok := pngs[size]; ok {
				add(File{Path: path.Join(at.share, "icons", "hicolor", fmt.Sprintf("%dx%d", size, size), "apps", "appkatalog.png"), Mode: 0o644, Data: data})
			}
		}
	}
	add(File{Path: path.Join(at.profile, "appkatalog.sh"), Mode: 0o644, Data: []byte(profileScript), Config: true})
	if at.unit != "" {
		unit, err := UserUnit(path.Join(at.bin, "appkatalogd"))
		if err != nil {
			return p, err
		}
		add(File{Path: path.Join(at.unit, "appkatalogd.service"), Mode: 0o644, Data: unit})
	}
	return p, nil
}

// isRuntime reports whether a build folder's entry is the GUI's runtime:
// anything but appkatalog's programs (appkatalog*, appk), hidden entries
// and the brand's icons folder.
func isRuntime(name string) bool {
	return !strings.HasPrefix(name, ".") && !strings.HasPrefix(name, "appk") && name != "icons"
}

// addTree adds a file or a folder of the GUI's runtime, links followed
// (a build folder may link CEF's files from where they were unpacked);
// files keep whether they are executable.
func addTree(p *Package, source, to string) error {
	info, err := os.Stat(source)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s: not a file or a folder", source)
		}
		mode := fs.FileMode(0o644)
		if info.Mode()&0o111 != 0 {
			mode = 0o755
		}
		p.Files = append(p.Files, File{Path: to, Mode: mode, Source: source})
		return nil
	}
	p.Files = append(p.Files, File{Path: to, Kind: Dir, Mode: 0o755})
	entries, err := os.ReadDir(source)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err := addTree(p, filepath.Join(source, entry.Name()), path.Join(to, entry.Name())); err != nil {
			return err
		}
	}
	return nil
}

// checkProgram checks a program is an ELF executable for the system and
// the architecture (a build folder of another system's programs fails
// here, not on the user's machine).
func checkProgram(file, format, arch string) error {
	handle, err := os.Open(file)
	if err != nil {
		return err
	}
	defer handle.Close()
	header := make([]byte, 20)
	if _, err := io.ReadFull(handle, header); err != nil || !bytes.HasPrefix(header, []byte("\x7fELF")) || header[4] != 2 || header[5] != 1 {
		return fmt.Errorf("%s: not a 64-bit ELF program", file)
	}
	machine := map[string]uint16{"amd64": 62, "arm64": 183}[arch]
	if binary.LittleEndian.Uint16(header[18:]) != machine {
		return fmt.Errorf("%s: not an %s program", file, arch)
	}
	freebsd := header[7] == 9 // ELFOSABI_FREEBSD, which Go writes for FreeBSD
	if freebsd != (format == FreeBSD) {
		want := "Linux"
		if format == FreeBSD {
			want = "FreeBSD"
		}
		return fmt.Errorf("%s: not a %s program", file, want)
	}
	return nil
}

// UserUnit is appkatalogd's systemd user unit, for exe: the service
// daemon/install.go's userService describes (keep them the same),
// rendered by system-service-systemd.
func UserUnit(exe string) ([]byte, error) {
	manager, err := systemd.New(spec.Service{
		Name:            "appkatalogd",
		Description:     "appkatalog's daemon: it installs, updates and removes apps from signed registries",
		Documentation:   "https://github.com/codemodify/appkatalog",
		Executable:      exe,
		Scope:           spec.ScopeUser,
		StartAtBoot:     true,
		Restart:         spec.RestartOnFailure,
		RestartDelaySec: 5,
		Extras: map[string]map[string][]string{
			"systemd": {"Service.RestartPreventExitStatus": {fmt.Sprint(ensure.ExitAnother)}},
		},
	})
	if err != nil {
		return nil, err
	}
	return manager.Render()
}

// profileScript puts ~/.appkatalog/bin first on PATH for login shells, as
// the user's own setup does (vfs-source-disk pathenv's line).
const profileScript = `# appkatalog: the commands of the apps it installs, in ~/.appkatalog/bin,
# on PATH for login shells (` + "`appkatalog setup`" + ` also adds it for the user's
# own sessions).
if [ -n "${HOME}" ]; then
	case ":${PATH}:" in
	*:"${HOME}/.appkatalog/bin":*) ;;
	*) PATH="${HOME}/.appkatalog/bin${PATH:+:${PATH}}"; export PATH ;;
	esac
fi
`

const desktopEntry = `[Desktop Entry]
Type=Application
Name=appkatalog
GenericName=App market
Comment=Find, install and update apps from signed registries
Exec=appkatalog-gui
Icon=appkatalog
Terminal=false
Categories=System;PackageManager;
StartupWMClass=appkatalog-gui
`

// iconFiles are the hicolor PNGs by size: from a brand's icons folder, or
// appkatalog's mark drawn.
func iconFiles(folder string) (map[int][]byte, error) {
	if folder == "" {
		return icons.Render(mark(512), icons.Freedesktop)
	}
	pngs := map[int][]byte{}
	for _, size := range icons.Freedesktop {
		file := filepath.Join(folder, "hicolor", fmt.Sprintf("%dx%d", size, size), "apps", "appkatalog.png")
		data, err := os.ReadFile(file)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if _, err := png.Decode(bytes.NewReader(data)); err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		pngs[size] = data
	}
	if len(pngs) == 0 {
		return nil, fmt.Errorf("%s has no hicolor/<n>x<n>/apps/appkatalog.png (brand build writes them into OUT/icons)", folder)
	}
	return pngs, nil
}

// mark draws appkatalog's mark at size pixels: gui/icon.go's (a blue box,
// a darker band, a white down arrow), its 64-pixel grid scaled.
func mark(size int) image.Image {
	picture := image.NewNRGBA(image.Rect(0, 0, size, size))
	blue, dark, white := color.NRGBA{47, 111, 208, 255}, color.NRGBA{31, 79, 154, 255}, color.NRGBA{255, 255, 255, 255}
	scale := float64(size) / 64
	fill := func(x0, y0, x1, y1 float64, colour color.NRGBA) {
		for y := int(y0 * scale); y < int(y1*scale); y++ {
			for x := int(x0 * scale); x < int(x1*scale); x++ {
				picture.SetNRGBA(x, y, colour)
			}
		}
	}
	fill(12, 18, 52, 60, blue) // the box, its corners cut
	fill(6, 24, 58, 54, blue)
	fill(6, 26, 58, 28, dark)
	fill(29, 4, 35, 38, white)             // the arrow's stem
	for i := 0.0; i < 12; i += 1 / scale { // its head
		fill(20+i, 28+i, 44-i, 28+i+1/scale, white)
	}
	return picture
}
