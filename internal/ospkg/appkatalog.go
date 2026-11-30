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
	"slices"
	"strings"
	"time"

	"github.com/codemodify/appkatalog/internal/format"
	"github.com/codemodify/appkatalog/internal/icons"
	"goframework.io/app-plugin/client/ensure"
	packaging "goframework.io/packaging-spec"
	freebsd "goframework.io/system-service-freebsd/manage"
	spec "goframework.io/system-service-spec"
	systemd "goframework.io/system-service-systemd/manage"
)

// appkatalog's OS packages (spec 1.1, 1.2): the programs in the system
// place, appk a hard link of appkatalog, appkatalogd's user unit (Linux,
// opt-in) and a system unit or rc.d script for `appkatalogd --system`
// (not enabled), PATH for login shells, and, with the GUI, its menu entry,
// icons and the libraries it needs. Nothing runs at install: the user's
// first `appkatalog setup` or GUI start makes ~/.appkatalog, installs the
// user service and sets PATH.
//
// A branded edition (a name other than appkatalog) installs beside
// appkatalog's: every program in /usr/lib/<name>/ (their names stay
// appkatalog's, the owner's answer 10), /usr/bin/<name> its CLI, the menu
// entry <name>.desktop with the brand's title, <name>.png icons,
// <name>.sh, the system unit <name>-system; no user unit (its name,
// appkatalogd, is the one ensure starts, and setup writes it per user).

// Programs are the programs a package needs, in its build folder.
var Programs = []string{"appkatalogd", "appkatalog", "appkatalog-shim", "appkatalog-tui", "appkatalog-wui"}

// GUI is the GUI's program, packed when the build folder has it: thin
// (WebKitGTK) alone, fat (CEF) with its runtime (--runtime) beside it.
const GUI = "appkatalog-gui"

// AppkatalogOptions are Appkatalog's.
type AppkatalogOptions struct {
	// Format is Deb, RPM, Pacman, FreeBSD, MSI or MacOS.
	Format string
	// Programs is the build folder: Programs, optionally GUI, and what
	// `brand build` writes beside them (appk, which the package makes
	// itself, and icons/); anything else is refused.
	Programs string
	// Runtime is the fat GUI's runtime folder (CEF's files and
	// fat-native's): its entries go beside the GUI.
	Runtime string
	// SharedRuntime is the fat GUI's runtime as App Katalog installs it
	// once for every fat app (spec 2.5): never packed, the GUI ships
	// without it; its libraries' system needs become the package's
	// dependencies, so the runtime runs once installed.
	SharedRuntime string
	// Notices is the runtime's notices folder (CEF's LICENSE.txt and
	// CREDITS.html: the BSD notices of CEF and Chromium, the third
	// parties' credits): its files go to <share>/doc/<name>/cef/, with
	// the runtime only.
	Notices string
	// Icons is a brand's icons folder (brand build's OUT/icons:
	// hicolor/<n>x<n>/apps/appkatalog.png); default Programs/icons when
	// it is there, else appkatalog's mark.
	Icons string
	// Brand is a brand folder: its brand.json gives the package's name
	// (the brand's ID) and the menu's title (its name).
	Brand string
	// Name is the package's name (default the brand's ID, else
	// appkatalog); Version its version; Arch amd64 or arm64; Maintainer
	// "Name <email>".
	Name, Version, Arch, Maintainer string
	// Time is the files' time (reproducible builds: SOURCE_DATE_EPOCH's).
	Time time.Time
}

// places are a system's folders.
type places struct {
	bin, lib, profile, share, userUnit, systemUnit, rcd string
}

func placesFor(format string) places {
	if format == FreeBSD {
		return places{"/usr/local/bin", "/usr/local/lib", "/usr/local/etc/profile.d", "/usr/local/share", "", "", "/usr/local/etc/rc.d"}
	}
	return places{"/usr/bin", "/usr/lib", "/etc/profile.d", "/usr/share", "/usr/lib/systemd/user", "/usr/lib/systemd/system", ""}
}

// Appkatalog lays out appkatalog's package from a build folder.
func Appkatalog(options AppkatalogOptions) (Package, error) {
	title := format.Text{"en": "App Katalog"}
	if options.Brand != "" {
		brand, err := readBrand(options.Brand)
		if err != nil {
			return Package{}, err
		}
		if options.Name == "" {
			options.Name = brand.ID
		}
		title = brand.Name
	}
	if options.Name == "" {
		options.Name = "appkatalog"
	}
	branded := options.Name != "appkatalog"
	if branded && options.Brand == "" {
		title = format.Text{"en": options.Name}
	}
	p := Package{Package: packaging.Package{Name: options.Name, Version: options.Version, Arch: options.Arch, Maintainer: options.Maintainer,
		Summary:     "App market: find, install and update apps from signed registries",
		Description: "appkatalog installs, updates and removes apps listed in signed registries, for each user in ~/.appkatalog.\nIt has a daemon (appkatalogd, a user service), a CLI (appkatalog, also appk), a terminal UI, a web UI and a desktop UI.\nEach user runs `appkatalog setup` once (the desktop UI does it at its first start).",
		License:     "The Free License", Homepage: "https://appkatalog.com", Time: options.Time}}
	if branded {
		p.Summary = title.In("en") + ": an app market (an edition of appkatalog)"
	}
	switch options.Format {
	case Deb, RPM, Pacman, FreeBSD, MSI, MacOS:
	default:
		return p, fmt.Errorf("the format %q: one of %s", options.Format, strings.Join(Formats, ", "))
	}
	if options.Arch != "amd64" && options.Arch != "arm64" {
		return p, fmt.Errorf("the architecture %q: amd64 or arm64", options.Arch)
	}
	switch options.Format {
	case MSI, MacOS:
		if options.Runtime != "" {
			return p, errors.New("--runtime: the fat GUI (CEF) is packed on Linux only; Windows' and macOS' GUI is thin")
		}
		if options.Format == MSI {
			return appkatalogWindows(p, options, title)
		}
		return appkatalogMacOS(p, options, branded)
	}
	at := placesFor(options.Format)
	lib := path.Join(at.lib, options.Name)
	entries, err := os.ReadDir(options.Programs)
	if err != nil {
		return p, fmt.Errorf("the programs: %w", err)
	}
	present := map[string]bool{}
	for _, entry := range entries {
		name := entry.Name()
		known := slices.Contains(Programs, name) || name == GUI || name == "appk" || (name == "icons" && entry.IsDir())
		if !known {
			return p, fmt.Errorf("%s: %s is not one of appkatalog's programs (the fat GUI's runtime goes in --runtime)", options.Programs, name)
		}
		present[name] = true
	}
	for _, program := range Programs {
		if !present[program] {
			return p, fmt.Errorf("%s has no %s (the programs: %s, and optionally %s)", options.Programs, program, strings.Join(Programs, ", "), GUI)
		}
	}
	gui, fat := present[GUI], options.Runtime != ""
	switch {
	case fat && options.SharedRuntime != "":
		return p, errors.New("--runtime and --shared-runtime: the runtime is packed beside the GUI, or shared, not both")
	case options.SharedRuntime != "" && (!gui || options.Format == FreeBSD || options.Format == MSI || options.Format == MacOS):
		return p, fmt.Errorf("--shared-runtime: with %s on Linux only (the fat GUI)", GUI)
	case fat && !gui:
		return p, fmt.Errorf("--runtime without %s in %s", GUI, options.Programs)
	case fat && options.Format == FreeBSD:
		return p, errors.New("--runtime: desktop-web fat (CEF) runs on Linux only; FreeBSD's GUI is thin (WebKitGTK)")
	}
	if options.Icons == "" && present["icons"] {
		options.Icons = filepath.Join(options.Programs, "icons")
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
	home := at.bin // the programs' folder
	if branded {
		home = lib
	}
	if branded || fat {
		add(File{Path: lib, Kind: Dir, Mode: 0o755})
	}
	for _, name := range Programs {
		if err := program(name, path.Join(home, name)); err != nil {
			return p, err
		}
	}
	add(File{Path: path.Join(home, "appk"), Kind: HardLink, Target: path.Join(home, "appkatalog"), Mode: 0o755})
	if branded {
		add(File{Path: path.Join(at.bin, options.Name), Kind: Symlink, Target: "../lib/" + options.Name + "/appkatalog"})
	}
	if gui {
		guiHome := home
		if fat {
			guiHome = lib
		}
		if err := program(GUI, path.Join(guiHome, GUI)); err != nil {
			return p, err
		}
		if fat {
			runtime, err := os.ReadDir(options.Runtime)
			if err != nil {
				return p, fmt.Errorf("the runtime: %w", err)
			}
			if len(runtime) == 0 {
				return p, fmt.Errorf("the runtime %s is empty", options.Runtime)
			}
			for _, entry := range runtime {
				if slices.Contains(Programs, entry.Name()) || entry.Name() == GUI || entry.Name() == "appk" {
					return p, fmt.Errorf("the runtime %s has %s, one of the programs", options.Runtime, entry.Name())
				}
				if err := addTree(&p, filepath.Join(options.Runtime, entry.Name()), path.Join(lib, entry.Name())); err != nil {
					return p, err
				}
			}
			if !branded {
				add(File{Path: path.Join(at.bin, GUI), Kind: Symlink, Target: "../lib/" + options.Name + "/" + GUI})
			}
			if options.Notices != "" {
				notices, err := os.ReadDir(options.Notices)
				if err != nil {
					return p, fmt.Errorf("the runtime's notices: %w", err)
				}
				for _, entry := range notices {
					if !entry.Type().IsRegular() {
						return p, fmt.Errorf("the runtime's notices %s: %s is not a file", options.Notices, entry.Name())
					}
					data, err := os.ReadFile(filepath.Join(options.Notices, entry.Name()))
					if err != nil {
						return p, err
					}
					add(File{Path: path.Join(at.share, "doc", options.Name, "cef", entry.Name()), Mode: 0o644, Data: data})
				}
			}
		} else if options.Notices != "" {
			return p, errors.New("the runtime's notices without the runtime")
		}
		exec := GUI
		if branded {
			exec = path.Join(guiHome, GUI)
		}
		add(File{Path: path.Join(at.share, "applications", options.Name+".desktop"), Mode: 0o644, Data: desktopEntry(title, exec, options.Name)})
		pngs, err := iconFiles(options.Icons)
		if err != nil {
			return p, err
		}
		for _, size := range icons.Freedesktop {
			if data, ok := pngs[size]; ok {
				add(File{Path: path.Join(at.share, "icons", "hicolor", fmt.Sprintf("%dx%d", size, size), "apps", options.Name+".png"), Mode: 0o644, Data: data})
			}
		}
		if options.SharedRuntime != "" {
			// the shared runtime's needs, as if it were packed: analysed, never added
			analysed := p
			analysed.Files = slices.Clone(p.Files)
			if err := addTree(&analysed, options.SharedRuntime, lib+"/cef"); err != nil {
				return p, fmt.Errorf("--shared-runtime: %w", err)
			}
			if err := guiDependencies(&analysed, options.Format, true, lib); err != nil {
				return p, err
			}
			p.Depends, p.Requires = analysed.Depends, analysed.Requires
		} else if err := guiDependencies(&p, options.Format, fat, lib); err != nil {
			return p, err
		}
	}
	add(File{Path: path.Join(at.profile, options.Name+".sh"), Mode: 0o644, Data: []byte(profileScript), Config: true})
	daemon := path.Join(home, "appkatalogd")
	if at.userUnit != "" && !branded {
		unit, err := UserUnit(daemon)
		if err != nil {
			return p, err
		}
		add(File{Path: path.Join(at.userUnit, "appkatalogd.service"), Mode: 0o644, Data: unit})
	}
	name, script, err := SystemService(options.Format, options.Name, daemon)
	if err != nil {
		return p, err
	}
	if options.Format == FreeBSD {
		add(File{Path: path.Join(at.rcd, name), Mode: 0o755, Data: script})
	} else {
		add(File{Path: path.Join(at.systemUnit, name+".service"), Mode: 0o644, Data: script})
	}
	return p, nil
}

// readBrand reads a brand folder's brand.json.
func readBrand(folder string) (format.Brand, error) {
	var brand format.Brand
	data, err := os.ReadFile(filepath.Join(folder, "brand.json"))
	if err != nil {
		return brand, fmt.Errorf("the brand: %w", err)
	}
	if err := format.Decode("brand.json", data, &brand); err != nil {
		return brand, err
	}
	return brand, format.CheckBrand(brand)
}

// addTree adds a file or a folder of the GUI's runtime, links followed
// (a build may link CEF's files from where they were unpacked); files
// keep whether they are executable.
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

// SystemService is the machine's daemon (`appkatalogd --system`, spec
// 4.7) as the system's service manager runs it, for the package name and
// the daemon at exe: its name and its systemd unit (appkatalogd-system;
// a brand's <name>-system) or FreeBSD rc.d script (appkatalogd; a
// brand's <name>, "-" written "_"), rendered by system-service-systemd or
// -freebsd. The package does not enable it: an administrator does
// (systemctl enable --now appkatalogd-system; sysrc appkatalogd_enable=YES).
func SystemService(packageFormat, name, exe string) (string, []byte, error) {
	service := spec.Service{
		Description:     "appkatalog's system daemon: apps installed for every user of the machine",
		Documentation:   "https://github.com/codemodify/appkatalog",
		Executable:      exe,
		Args:            []string{"--system"},
		Scope:           spec.ScopeSystem,
		StartAtBoot:     true, // the unit's [Install] section, for systemctl enable; the package enables nothing
		Restart:         spec.RestartOnFailure,
		RestartDelaySec: 5,
	}
	if packageFormat == FreeBSD {
		service.Name = "appkatalogd"
		if name != "appkatalog" {
			service.Name = strings.ReplaceAll(name, "-", "_")
		}
		service.StartAtBoot = false
		service.Restart = spec.RestartAlways // daemon(8) -r: rc.d restarts on any end
		manager, err := freebsd.New(service)
		if err != nil {
			return "", nil, err
		}
		script, err := manager.Render()
		return service.Name, script, err
	}
	service.Name = "appkatalogd-system"
	if name != "appkatalog" {
		service.Name = name + "-system"
	}
	service.Extras = map[string]map[string][]string{"systemd": {"Service.RestartPreventExitStatus": {fmt.Sprint(ensure.ExitAnother)}}}
	manager, err := systemd.New(service)
	if err != nil {
		return "", nil, err
	}
	unit, err := manager.Render()
	return service.Name, unit, err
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

// desktopEntry is the GUI's menu entry: its title in each language the
// brand gives, the program to run, the icon's name.
func desktopEntry(title format.Text, exec, icon string) []byte {
	var out strings.Builder
	out.WriteString("[Desktop Entry]\nType=Application\n")
	fmt.Fprintf(&out, "Name=%s\n", title.In("en"))
	langs := make([]string, 0, len(title))
	for lang := range title {
		if lang != "en" {
			langs = append(langs, lang)
		}
	}
	slices.Sort(langs)
	for _, lang := range langs {
		fmt.Fprintf(&out, "Name[%s]=%s\n", lang, strings.ReplaceAll(title[lang], "\n", " "))
	}
	out.WriteString("GenericName=App market\nComment=Find, install and update apps from signed registries\n")
	fmt.Fprintf(&out, "Exec=%s\nIcon=%s\n", exec, icon)
	out.WriteString("Terminal=false\nCategories=System;PackageManager;\nStartupWMClass=appkatalog-gui\n")
	return []byte(out.String())
}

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
