package ospkg

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/codemodify/appkatalog/internal/format"
	"github.com/codemodify/appkatalog/internal/sign"
	packaging "goframework.io/packaging-spec"
)

var when = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// program is a fake program: an ELF header for the system and machine,
// then its name.
func program(name string, freebsd bool, machine uint16) []byte {
	header := make([]byte, 64)
	copy(header, "\x7fELF\x02\x01\x01")
	if freebsd {
		header[7] = 9
	}
	binary.LittleEndian.PutUint16(header[16:], 2)
	binary.LittleEndian.PutUint16(header[18:], machine)
	binary.LittleEndian.PutUint32(header[20:], 1) // EV_CURRENT
	return append(header, []byte("program "+name+"\n")...)
}

// fixture is an ELF library needing libc.so.6 (Go's debug/elf test
// file), standing in for CEF's, or a plain file when it is not there.
func fixture(t *testing.T) []byte {
	data, err := os.ReadFile(filepath.Join(runtime.GOROOT(), "src", "debug", "elf", "testdata", "gcc-amd64-linux-exec"))
	if err != nil {
		t.Logf("no ELF fixture (%v): the fat GUI's dependencies are not checked", err)
		return []byte("the engine")
	}
	return data
}

func write(t *testing.T, file string, data []byte, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, data, mode); err != nil {
		t.Fatal(err)
	}
}

// buildFolder is a fake build folder: the programs, appk and icons/ as
// brand build writes them, with gui the GUI; and with fat a runtime folder
// (an ELF library, an executable helper, a folder, a file linked from
// elsewhere).
func buildFolder(t *testing.T, freebsd, gui, fat bool) (string, string) {
	t.Helper()
	dir := t.TempDir()
	for _, name := range append(Programs, "appk") {
		write(t, filepath.Join(dir, name), program(name, freebsd, 62), 0o755)
	}
	if gui {
		write(t, filepath.Join(dir, GUI), program(GUI, freebsd, 62), 0o755)
	}
	if !fat {
		return dir, ""
	}
	runtimeDir := t.TempDir()
	write(t, filepath.Join(runtimeDir, "libcef.so"), fixture(t), 0o755)
	write(t, filepath.Join(runtimeDir, "cwv_helper"), []byte("a helper"), 0o755)
	write(t, filepath.Join(runtimeDir, "locales", "en-US.pak"), []byte("English"), 0o644)
	elsewhere := filepath.Join(t.TempDir(), "resources.pak")
	write(t, elsewhere, []byte("resources"), 0o644)
	if err := os.Symlink(elsewhere, filepath.Join(runtimeDir, "resources.pak")); err != nil {
		t.Fatal(err)
	}
	return dir, runtimeDir
}

func options(format, programs, runtimeDir string) AppkatalogOptions {
	return AppkatalogOptions{Format: format, Programs: programs, Runtime: runtimeDir, Version: "0.1.0", Arch: "amd64",
		Maintainer: "appkatalog <packages@appkatalog.com>", Time: when}
}

func buildWith(t *testing.T, o AppkatalogOptions) ([]byte, Package) {
	t.Helper()
	p, err := Appkatalog(o)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := Write(&out, o.Format, p); err != nil {
		t.Fatal(err)
	}
	return out.Bytes(), p
}

func build(t *testing.T, format, programs, runtimeDir string) ([]byte, Package) {
	t.Helper()
	return buildWith(t, options(format, programs, runtimeDir))
}

// file is the package's file at path (the zero File when it has none).
func file(p Package, at string) File {
	for _, each := range p.Files {
		if each.Path == at {
			return each
		}
	}
	return File{}
}

// content is a regular file's content, from Data or its Source.
func content(t *testing.T, f File) string {
	t.Helper()
	if f.Source == "" {
		return string(f.Data)
	}
	data, err := os.ReadFile(f.Source)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// TestLinux: the Linux layout (a fat GUI): the programs in /usr/bin, appk
// a hard link of appkatalog, the GUI and its runtime in
// /usr/lib/appkatalog, the menu entry and icons, the user unit, the
// profile script a config file, the dependencies the writers get. The
// formats themselves are packaging-deb's and packaging-rpm's (R330).
func TestLinux(t *testing.T) {
	for _, pkgFormat := range []string{Deb, RPM} {
		programs, runtimeDir := buildFolder(t, false, true, true)
		data, p := build(t, pkgFormat, programs, runtimeDir)
		for _, want := range []string{"/usr/bin/appkatalogd", "/usr/bin/appkatalog", "/usr/bin/appk", "/usr/lib/appkatalog", "/usr/lib/appkatalog/locales",
			"/usr/lib/systemd/user/appkatalogd.service", "/usr/share/applications/appkatalog.desktop", "/usr/share/icons/hicolor/48x48/apps/appkatalog.png",
			"/usr/lib/appkatalog/appkatalog-gui", "/usr/lib/appkatalog/libcef.so", "/usr/lib/appkatalog/locales/en-US.pak", "/usr/lib/appkatalog/resources.pak",
			"/etc/profile.d/appkatalog.sh"} {
			if file(p, want).Path == "" {
				t.Errorf("%s: no %s", pkgFormat, want)
			}
		}
		for _, left := range []string{"/usr/bin/appkatalog-packager", "/usr/lib/appkatalog/.cef", "/usr/lib/appkatalog/appkatalog-packager", "/usr", "/usr/bin", "/etc/profile.d"} {
			if file(p, left).Path != "" {
				t.Errorf("%s: has %s", pkgFormat, left)
			}
		}
		if appk := file(p, "/usr/bin/appk"); appk.Kind != HardLink || appk.Target != "/usr/bin/appkatalog" {
			t.Errorf("%s: appk %+v", pkgFormat, appk)
		}
		if gui := file(p, "/usr/bin/appkatalog-gui"); gui.Kind != Symlink || gui.Target != "../lib/appkatalog/appkatalog-gui" {
			t.Errorf("%s: the GUI's link %+v", pkgFormat, gui)
		}
		if file(p, "/usr/lib/appkatalog/cwv_helper").Mode != 0o755 || file(p, "/usr/lib/appkatalog/locales/en-US.pak").Mode != 0o644 ||
			content(t, file(p, "/usr/lib/appkatalog/resources.pak")) != "resources" {
			t.Errorf("%s: the runtime's modes or a linked file's content", pkgFormat)
		}
		if entry := string(file(p, "/usr/share/applications/appkatalog.desktop").Data); !strings.Contains(entry, "Name=App Katalog\n") {
			t.Errorf("%s: the menu entry's name (the owner, 2026-11-22: App Katalog)\n%s", pkgFormat, entry)
		}
		profile := file(p, "/etc/profile.d/appkatalog.sh")
		if !profile.Config || !strings.Contains(string(profile.Data), `PATH="${HOME}/.appkatalog/bin${PATH:+:${PATH}}"`) {
			t.Errorf("%s: the profile script %+v", pkgFormat, profile)
		}
		unit := string(file(p, "/usr/lib/systemd/user/appkatalogd.service").Data)
		for _, want := range []string{"ExecStart=/usr/bin/appkatalogd", "Restart=on-failure", "RestartPreventExitStatus=3", "WantedBy=default.target"} {
			if !strings.Contains(unit, want) {
				t.Errorf("the unit has no %q:\n%s", want, unit)
			}
		}
		switch pkgFormat {
		case Deb:
			if len(p.Depends) == 0 || p.Requires != nil || !bytes.HasPrefix(data, []byte("!<arch>\ndebian-binary")) {
				t.Errorf("deb: depends %v, requires %v, %d bytes", p.Depends, p.Requires, len(data))
			}
		case RPM:
			if len(p.Requires) == 0 || p.Depends != nil || !bytes.HasPrefix(data, []byte{0xed, 0xab, 0xee, 0xdb}) || !bytes.Contains(data, []byte(p.Requires[0]+"\x00")) {
				t.Errorf("rpm: requires %v, depends %v, %d bytes", p.Requires, p.Depends, len(data))
			}
		}
	}
}

// TestFreeBSD: the FreeBSD layout (a thin GUI) under /usr/local, the rc.d
// script, WebKitGTK as the pkg's dependency, no systemd.
func TestFreeBSD(t *testing.T) {
	programs, _ := buildFolder(t, true, true, false)
	data, p := build(t, FreeBSD, programs, "")
	for _, want := range []string{"/usr/local/bin/appkatalogd", "/usr/local/bin/appk", "/usr/local/bin/appkatalog-gui", "/usr/local/etc/profile.d/appkatalog.sh",
		"/usr/local/etc/rc.d/appkatalogd", "/usr/local/share/applications/appkatalog.desktop", "/usr/local/share/icons/hicolor/512x512/apps/appkatalog.png"} {
		if file(p, want).Path == "" {
			t.Errorf("no %s", want)
		}
	}
	rc := file(p, "/usr/local/etc/rc.d/appkatalogd")
	for _, want := range []string{"rcvar=appkatalogd_enable", ": ${appkatalogd_enable:=NO}", "/usr/local/bin/appkatalogd", "--system"} {
		if !strings.Contains(string(rc.Data), want) {
			t.Errorf("the rc.d script has no %q:\n%s", want, rc.Data)
		}
	}
	if rc.Mode != 0o755 || !file(p, "/usr/local/etc/profile.d/appkatalog.sh").Config {
		t.Errorf("the rc.d script's mode %o, or the profile script not a config file", rc.Mode)
	}
	if len(p.PkgDeps) != 1 || p.PkgDeps[0].Origin != "www/webkit2-gtk" || len(data) == 0 {
		t.Errorf("deps %v", p.PkgDeps)
	}
	for _, each := range p.Files {
		if strings.Contains(each.Path, "systemd") {
			t.Errorf("a FreeBSD package with %s", each.Path)
		}
	}
}

// TestReproducible: the same files give the same bytes, whatever their
// times on disk.
func TestReproducible(t *testing.T) {
	for _, format := range linuxFormats {
		programs, runtimeDir := buildFolder(t, format == FreeBSD, true, format != FreeBSD)
		first, _ := build(t, format, programs, runtimeDir)
		later := time.Now().Add(time.Hour)
		for _, name := range append(Programs, GUI) {
			if err := os.Chtimes(filepath.Join(programs, name), later, later); err != nil {
				t.Fatal(err)
			}
		}
		if second, _ := build(t, format, programs, runtimeDir); !bytes.Equal(first, second) {
			t.Errorf("%s: two builds differ", format)
		}
	}
}

func has(p Package, path string, kind packaging.Kind) bool {
	return slices.ContainsFunc(p.Files, func(f File) bool { return f.Path == path && f.Kind == kind })
}

// TestDependencies: none without a GUI; WebKitGTK for the thin one; the
// fat one's ELF needs, less what the package holds.
func TestDependencies(t *testing.T) {
	for _, format := range linuxFormats {
		programs, _ := buildFolder(t, format == FreeBSD, false, false)
		if _, p := build(t, format, programs, ""); p.Depends != nil || p.Requires != nil || p.PkgDeps != nil {
			t.Errorf("%s without a GUI: %v %v %v", format, p.Depends, p.Requires, p.PkgDeps)
		}
		programs, _ = buildFolder(t, format == FreeBSD, true, false)
		_, p := build(t, format, programs, "")
		if !has(p, placesFor(format).bin+"/"+GUI, Regular) {
			t.Errorf("%s: a thin GUI is not in bin", format)
		}
		want := map[string]string{Deb: "[libwebkit2gtk-4.1-0] [] []", RPM: "[] [libwebkit2gtk-4.1.so.0()(64bit)] []",
			FreeBSD: "[] [] [{webkit2-gtk_41 www/webkit2-gtk 2.46.6_8}]", Pacman: "[webkit2gtk-4.1] [] []"}[format]
		if got := fmt.Sprint(p.Depends, " ", p.Requires, " ", p.PkgDeps); got != want {
			t.Errorf("%s thin: %s, not %s", format, got, want)
		}
	}
	if _, err := os.Stat(filepath.Join(runtime.GOROOT(), "src", "debug", "elf", "testdata", "libtiffxx.so_")); err != nil {
		t.Skip("no ELF fixtures")
	}
	programs, runtimeDir := buildFolder(t, false, true, true)
	_, p := build(t, Deb, programs, runtimeDir)
	if !slices.Equal(p.Depends, []string{"libc6"}) {
		t.Errorf("deb fat: %v", p.Depends)
	}
	_, p = build(t, RPM, programs, runtimeDir)
	if !slices.Equal(p.Requires, []string{"libc.so.6()(64bit)"}) {
		t.Errorf("rpm fat: %v", p.Requires)
	}
	if _, p = build(t, Pacman, programs, runtimeDir); !slices.Equal(p.Depends, []string{"glibc"}) {
		t.Errorf("pacman fat: %v (Arch's names)", p.Depends)
	}
	// a library the runtime holds is not needed; one no list knows fails
	tiff, err := os.ReadFile(filepath.Join(runtime.GOROOT(), "src", "debug", "elf", "testdata", "libtiffxx.so_"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(runtimeDir, "libtiffxx.so.6"), tiff, 0o644)
	_, p = build(t, RPM, programs, runtimeDir)
	if !slices.Equal(p.Requires, []string{"libc.so.6()(64bit)", "libstdc++.so.6()(64bit)", "libtiff.so.6()(64bit)"}) {
		t.Errorf("rpm fat: %v", p.Requires)
	}
	if _, err := Appkatalog(options(Deb, programs, runtimeDir)); err == nil || !strings.Contains(err.Error(), "libtiff.so.6") {
		t.Errorf("an unknown soname: %v", err)
	}
	write(t, filepath.Join(runtimeDir, "libtiff.so.6"), []byte("held"), 0o644)
	if _, p = build(t, Deb, programs, runtimeDir); !slices.Equal(p.Depends, []string{"libc6", "libstdc++6"}) {
		t.Errorf("deb fat with libtiff held: %v", p.Depends)
	}
}

// TestSystemService: the system daemon's unit, not enabled (no package
// scripts), and the user unit only in appkatalog's own Linux packages.
func TestSystemService(t *testing.T) {
	programs, _ := buildFolder(t, false, false, false)
	_, p := build(t, Deb, programs, "")
	unit := string(file(p, "/usr/lib/systemd/system/appkatalogd-system.service").Data)
	for _, want := range []string{"ExecStart=/usr/bin/appkatalogd --system", "Restart=on-failure", "WantedBy=multi-user.target"} {
		if !strings.Contains(unit, want) {
			t.Errorf("the system unit has no %q:\n%s", want, unit)
		}
	}
	if !has(p, "/usr/lib/systemd/user/appkatalogd.service", Regular) {
		t.Error("no user unit")
	}
}

// TestBrand: a brand's edition installs beside appkatalog's.
func TestBrand(t *testing.T) {
	brand := t.TempDir()
	key, err := sign.Generate()
	if err != nil {
		t.Fatal(err)
	}
	public := key.Public()
	write(t, filepath.Join(brand, "brand.json"), []byte(`{"kind":"`+format.KindBrand+`","schema":1,"id":"acme-apps","name":{"en":"ACME Apps","de":"ACME-Apps"},
		"brand_key":{"id":"`+public.ID+`","public":"`+sign.FormatPublic(public.Key)+`"}}`), 0o644)
	if _, err := readBrand(brand); err != nil {
		t.Fatal(err)
	}
	for _, pkgFormat := range linuxFormats {
		programs, runtimeDir := buildFolder(t, pkgFormat == FreeBSD, true, pkgFormat != FreeBSD)
		o := options(pkgFormat, programs, runtimeDir)
		o.Brand = brand
		data, p := buildWith(t, o)
		at := placesFor(pkgFormat)
		lib := at.lib + "/acme-apps"
		if p.Name != "acme-apps" || !has(p, lib, Dir) || !has(p, lib+"/appkatalogd", Regular) || !has(p, lib+"/appk", HardLink) || !has(p, lib+"/"+GUI, Regular) ||
			!has(p, at.bin+"/acme-apps", Symlink) || !has(p, at.profile+"/acme-apps.sh", Regular) || !has(p, at.share+"/applications/acme-apps.desktop", Regular) ||
			!has(p, at.share+"/icons/hicolor/64x64/apps/acme-apps.png", Regular) {
			t.Errorf("%s: the edition's layout: %v", pkgFormat, p.Files)
		}
		for _, each := range p.Files {
			if strings.HasPrefix(each.Path, at.bin+"/") && each.Path != at.bin+"/acme-apps" || strings.Contains(each.Path, "/systemd/user/") ||
				strings.Contains(path.Base(each.Path), "appkatalog.") {
				t.Errorf("%s: an edition's %s would clash with appkatalog's", pkgFormat, each.Path)
			}
		}
		for _, each := range p.Files {
			if strings.HasSuffix(each.Path, ".desktop") {
				entry := string(each.Data)
				if !strings.Contains(entry, "Name=ACME Apps\n") || !strings.Contains(entry, "Name[de]=ACME-Apps\n") || !strings.Contains(entry, "Exec="+lib+"/"+GUI+"\n") || !strings.Contains(entry, "Icon=acme-apps\n") {
					t.Errorf("%s: the menu entry:\n%s", pkgFormat, entry)
				}
			}
		}
		switch pkgFormat {
		case FreeBSD:
			if !has(p, "/usr/local/etc/rc.d/acme_apps", Regular) {
				t.Error("no rc.d script for the edition")
			}
		default:
			if !has(p, "/usr/lib/systemd/system/acme-apps-system.service", Regular) {
				t.Errorf("%s: no system unit for the edition", pkgFormat)
			}
		}
		if file, _ := FileName(pkgFormat, p); !strings.HasPrefix(file, "acme-apps") || len(data) == 0 {
			t.Errorf("%s: %s", pkgFormat, file)
		}
	}
}

// TestPrerelease: a prerelease sorts before its release in each format.
func TestPrerelease(t *testing.T) {
	programs, _ := buildFolder(t, false, false, false)
	o := options(Deb, programs, "")
	o.Version = "1.0.0-rc.1"
	_, p := buildWith(t, o)
	for format, want := range map[string]string{Deb: "appkatalog_1.0.0~rc.1_amd64.deb", RPM: "appkatalog-1.0.0~rc.1-1.x86_64.rpm", FreeBSD: "appkatalog-1.0.0.rc.1.pkg"} {
		if got, _ := FileName(format, p); got != want {
			t.Errorf("%s: %s, not %s", format, got, want)
		}
	}
}

func TestRefused(t *testing.T) {
	folder, _ := buildFolder(t, false, false, false)
	o := options(Deb, folder, "")
	o.Arch = "arm64"
	if _, err := Appkatalog(o); err == nil || !strings.Contains(err.Error(), "not an arm64 program") {
		t.Errorf("amd64 programs in an arm64 package: %v", err)
	}
	o.Arch, o.Format = "amd64", FreeBSD
	if _, err := Appkatalog(o); err == nil || !strings.Contains(err.Error(), "not a FreeBSD program") {
		t.Errorf("Linux programs in a FreeBSD package: %v", err)
	}
	o.Format = "msi"
	if _, err := Appkatalog(o); err == nil {
		t.Error("an msi")
	}
	o.Format, o.Runtime = Deb, t.TempDir()
	if _, err := Appkatalog(o); err == nil || !strings.Contains(err.Error(), "--runtime without") {
		t.Errorf("a runtime without the GUI: %v", err)
	}
	guiFolder, runtimeDir := buildFolder(t, true, true, true)
	if _, err := Appkatalog(options(FreeBSD, guiFolder, runtimeDir)); err == nil || !strings.Contains(err.Error(), "Linux only") {
		t.Errorf("a fat GUI on FreeBSD: %v", err)
	}
	o.Runtime = ""
	write(t, filepath.Join(folder, "libcef.so"), []byte("x"), 0o755)
	if _, err := Appkatalog(o); err == nil || !strings.Contains(err.Error(), "libcef.so is not one of appkatalog's programs") {
		t.Errorf("an unknown file: %v", err)
	}
	os.Remove(filepath.Join(folder, "libcef.so"))
	if err := os.Remove(filepath.Join(folder, "appkatalog-wui")); err != nil {
		t.Fatal(err)
	}
	if _, err := Appkatalog(o); err == nil || !strings.Contains(err.Error(), "no appkatalog-wui") {
		t.Errorf("a missing program: %v", err)
	}
}

func TestFileName(t *testing.T) {
	p := Package{Package: packaging.Package{Name: "appkatalog", Version: "0.1.0", Arch: "arm64"}}
	for format, want := range map[string]string{Deb: "appkatalog_0.1.0_arm64.deb", RPM: "appkatalog-0.1.0-1.aarch64.rpm", FreeBSD: "appkatalog-0.1.0.pkg",
		Pacman: "appkatalog-0.1.0-1-aarch64.pkg.tar.zst"} {
		if got, err := FileName(format, p); err != nil || got != want {
			t.Errorf("%s: %s %v", format, got, err)
		}
	}
}

// TestBrandIcons: a brand's icons folder gives the hicolor PNGs, and
// PROGRAMS/icons is the default.
func TestBrandIcons(t *testing.T) {
	pngs, err := iconFiles("")
	if err != nil || len(pngs) == 0 {
		t.Fatal(err)
	}
	programs, _ := buildFolder(t, false, true, false)
	write(t, filepath.Join(programs, "icons", "hicolor", "64x64", "apps", "appkatalog.png"), pngs[64], 0o644)
	got, err := iconFiles(filepath.Join(programs, "icons"))
	if err != nil || len(got) != 1 || !bytes.Equal(got[64], pngs[64]) {
		t.Errorf("%d icons, %v", len(got), err)
	}
	_, p := build(t, Deb, programs, "")
	count := 0
	for _, each := range p.Files {
		if strings.Contains(each.Path, "/hicolor/") {
			count++
		}
	}
	if count != 1 {
		t.Errorf("%d icons from PROGRAMS/icons", count)
	}
	if _, err := iconFiles(t.TempDir()); err == nil {
		t.Error("an empty icons folder")
	}
}

// windowsProgram is a fake Windows program: an MZ stub pointing at a PE
// header for the machine, then its name.
func windowsProgram(name string, machine uint16) []byte {
	data := make([]byte, 70)
	copy(data, "MZ")
	binary.LittleEndian.PutUint32(data[60:], 64)
	copy(data[64:], "PE\x00\x00")
	binary.LittleEndian.PutUint16(data[68:], machine)
	return append(data, []byte("program "+name+"\n")...)
}

// macProgram is a fake macOS program: a 64-bit Mach-O header for the CPU.
func macProgram(name string, cpu uint32) []byte {
	data := make([]byte, 32)
	binary.LittleEndian.PutUint32(data, 0xfeedfacf)
	binary.LittleEndian.PutUint32(data[4:], cpu)
	return append(data, []byte("program "+name+"\n")...)
}

// TestWindows: the MSI (goframework R380): the programs in bin\, appk.exe a
// copy of appkatalog.exe, the GUI's Start menu shortcut, an UpgradeCode of
// the package's name; Linux programs and a runtime refused.
func TestWindows(t *testing.T) {
	dir := t.TempDir()
	for _, name := range append(Programs, GUI) {
		write(t, filepath.Join(dir, name+".exe"), windowsProgram(name, 0x8664), 0o755)
	}
	data, p := buildWith(t, AppkatalogOptions{Format: MSI, Programs: dir, Version: "0.1.0", Arch: "amd64",
		Maintainer: "appkatalog <packages@appkatalog.com>", Time: when})
	if !bytes.HasPrefix(data, []byte{0xd0, 0xcf, 0x11, 0xe0, 0xa1, 0xb1, 0x1a, 0xe1}) {
		t.Fatal("not a compound file (an MSI)")
	}
	for _, want := range []string{"/bin/appkatalogd.exe", "/bin/appkatalog.exe", "/bin/appkatalog-gui.exe"} {
		if file(p, want).Path == "" {
			t.Errorf("no %s", want)
		}
	}
	if appk := file(p, "/bin/appk.exe"); appk.Kind != HardLink || appk.Target != "/bin/appkatalog.exe" {
		t.Errorf("appk.exe %+v", appk)
	}
	if len(p.Shortcuts) != 1 || p.Shortcuts[0].Target != "/bin/appkatalog-gui.exe" || p.Shortcuts[0].Name != "App Katalog" {
		t.Errorf("shortcuts %+v", p.Shortcuts)
	}
	if p.UpgradeCode != upgradeCode("appkatalog") || p.UpgradeCode == upgradeCode("acme-apps") || len(p.UpgradeCode) != 38 {
		t.Errorf("the upgrade code %q", p.UpgradeCode)
	}
	if name, _ := FileName(MSI, p); name != "appkatalog-0.1.0-x64.msi" {
		t.Errorf("file name %s", name)
	}
	if _, err := Appkatalog(AppkatalogOptions{Format: MSI, Programs: dir, Version: "0.1.0", Arch: "arm64", Maintainer: "m"}); err == nil || !strings.Contains(err.Error(), "not an arm64 program") {
		t.Errorf("amd64 programs in an arm64 MSI: %v", err)
	}
	if _, err := Appkatalog(AppkatalogOptions{Format: MSI, Programs: dir, Runtime: t.TempDir(), Version: "0.1.0", Arch: "amd64", Maintainer: "m"}); err == nil {
		t.Error("a runtime in an MSI")
	}
	linux, _ := buildFolder(t, false, false, false)
	if _, err := Appkatalog(AppkatalogOptions{Format: MSI, Programs: linux, Version: "0.1.0", Arch: "amd64", Maintainer: "m"}); err == nil {
		t.Error("Linux programs in an MSI")
	}
}

// TestMacOS: the macOS package (goframework R380): the programs and the
// GUI in /usr/local/bin, appk a hard link, the identifier; a brand's
// edition in /usr/local/lib/<name> with its CLI linked; Linux programs
// refused.
func TestMacOS(t *testing.T) {
	dir := t.TempDir()
	for _, name := range append(Programs, GUI) {
		write(t, filepath.Join(dir, name), macProgram(name, 0x0100000c), 0o755)
	}
	data, p := buildWith(t, AppkatalogOptions{Format: MacOS, Programs: dir, Version: "0.1.0-rc1", Arch: "arm64",
		Maintainer: "appkatalog <packages@appkatalog.com>", Time: when})
	if !bytes.HasPrefix(data, []byte("xar!")) {
		t.Fatal("not a xar archive (a flat package)")
	}
	for _, want := range []string{"/usr/local/bin/appkatalogd", "/usr/local/bin/appkatalog", "/usr/local/bin/appkatalog-gui"} {
		if file(p, want).Path == "" {
			t.Errorf("no %s", want)
		}
	}
	if appk := file(p, "/usr/local/bin/appk"); appk.Kind != HardLink || appk.Target != "/usr/local/bin/appkatalog" {
		t.Errorf("appk %+v", appk)
	}
	if p.Identifier != "net.appkatalog.pkg.appkatalog" {
		t.Errorf("identifier %q", p.Identifier)
	}
	if name, _ := FileName(MacOS, p); name != "appkatalog-0.1.0-rc1.pkg" {
		t.Errorf("file name %s", name)
	}
	_, p = buildWith(t, AppkatalogOptions{Format: MacOS, Programs: dir, Name: "acme-apps", Version: "1.0", Arch: "arm64", Maintainer: "m <m@x>", Time: when})
	if file(p, "/usr/local/lib/acme-apps/appkatalogd").Path == "" || file(p, "/usr/local/bin/acme-apps").Kind != Symlink || file(p, "/usr/local/bin/appkatalog").Path != "" {
		t.Errorf("the edition's layout: %+v", p.Files)
	}
	linux, _ := buildFolder(t, false, false, false)
	if _, err := Appkatalog(AppkatalogOptions{Format: MacOS, Programs: linux, Version: "0.1.0", Arch: "amd64", Maintainer: "m"}); err == nil {
		t.Error("Linux programs in a macOS package")
	}
}

// linuxFormats are the formats of the Linux and FreeBSD layout
// (appkatalog.go); MSI and MacOS have their own tests.
var linuxFormats = []string{Deb, RPM, Pacman, FreeBSD}

// TestMSIDated: the owner's dated versions (2026-11-25) fit an MSI's
// ProductVersion, in order; others as they are.
func TestMSIDated(t *testing.T) {
	for _, each := range [][2]string{{"2026.11.25", "26.11.25000"}, {"2026.11.25.1", "26.11.25001"}, {"2026.12.1", "26.12.1000"},
		{"0.1.0", "0.1.0"}, {"1.2.3.4", "1.2.3.4"}, {"2026.13.1", "2026.13.1"}, {"2026.11.25.1000", "2026.11.25.1000"}} {
		if got := msiDated(each[0]); got != each[1] {
			t.Errorf("msiDated(%q) = %q, want %q", each[0], got, each[1])
		}
	}
}

// TestRuntimeNotices: CEF's notices go with its runtime, to
// <share>/doc/<name>/cef/ (deb, rpm, pacman: /usr/share; FreeBSD
// /usr/local/share), and only with the runtime.
func TestRuntimeNotices(t *testing.T) {
	notices := t.TempDir()
	write(t, filepath.Join(notices, "LICENSE.txt"), []byte("CEF's BSD license"), 0o644)
	write(t, filepath.Join(notices, "CREDITS.html"), []byte("<html>credits</html>"), 0o644)
	programs, runtimeDir := buildFolder(t, false, true, true)
	for _, format := range []string{Deb, RPM, Pacman} {
		o := options(format, programs, runtimeDir)
		o.Notices = notices
		_, p := buildWith(t, o)
		for name, want := range map[string]string{"LICENSE.txt": "CEF's BSD license", "CREDITS.html": "<html>credits</html>"} {
			f := file(p, "/usr/share/doc/appkatalog/cef/"+name)
			if f.Path == "" {
				t.Fatalf("%s: no /usr/share/doc/appkatalog/cef/%s", format, name)
			}
			if got := content(t, f); got != want || f.Mode != 0o644 {
				t.Errorf("%s: %s is %q, mode %o", format, name, got, f.Mode)
			}
		}
	}
	thin, _ := buildFolder(t, false, true, false)
	o := options(Deb, thin, "")
	o.Notices = notices
	if _, err := Appkatalog(o); err == nil {
		t.Error("notices without the runtime: no error")
	}
}

// The fat GUI shipped slim (spec 2.5): nothing of the shared runtime is
// packed, its libraries' system needs are the package's dependencies, the
// GUI with the other programs.
func TestSharedRuntime(t *testing.T) {
	programs, runtimeDir := buildFolder(t, false, true, true)
	for _, format := range []string{Deb, RPM, Pacman} {
		o := options(format, programs, "")
		o.SharedRuntime = runtimeDir
		_, p := buildWith(t, o)
		for _, each := range p.Files {
			if strings.Contains(each.Path, "libcef") || strings.Contains(each.Path, "locales") || strings.Contains(each.Path, "cwv_helper") {
				t.Fatalf("%s: %s packed: the shared runtime is never packed", format, each.Path)
			}
		}
		if file(p, "/usr/bin/"+GUI).Path == "" {
			t.Fatalf("%s: no /usr/bin/%s", format, GUI)
		}
		deps := strings.Join(append(p.Depends, p.Requires...), " ")
		if strings.Contains(string(fixture(t)), "ELF") && !strings.Contains(deps, "libc") {
			t.Fatalf("%s: the runtime's needs are not the package's: %q", format, deps)
		}
		if strings.Contains(deps, "webkit") {
			t.Fatalf("%s: the thin GUI's dependency for the fat one: %q", format, deps)
		}
	}
	o := options(Deb, programs, runtimeDir)
	o.SharedRuntime = runtimeDir
	if _, err := Appkatalog(o); err == nil {
		t.Error("--runtime and --shared-runtime together: no error")
	}
	o = options(FreeBSD, programs, "")
	o.SharedRuntime = runtimeDir
	if _, err := Appkatalog(o); err == nil {
		t.Error("--shared-runtime on FreeBSD: no error")
	}
}
