package ospkg

// appkatalog's Windows Installer package and macOS installer package
// (goframework R380: packaging-msi, packaging-macos-pkg). What they hold:
//
//   - Windows (.msi, per user, no elevation: %LocalAppData%\Programs\<name>):
//     the programs (.exe) in bin\, appk.exe a copy of appkatalog.exe, and
//     with the GUI (thin, WebView2) a Start menu shortcut to it. Nothing
//     runs at install: the GUI's first start, or `appkatalog setup`, makes
//     ~/.appkatalog, puts its bin on PATH and installs appkatalogd as the
//     user's service.
//   - macOS (.pkg, unsigned, into /): the programs in /usr/local/bin (a
//     brand's edition in /usr/local/lib/<name>, /usr/local/bin/<name> its
//     CLI), appk a hard link of appkatalog; the GUI (thin, WKWebView) as a
//     program beside them. No app bundle, no launchd plist yet: `appkatalog
//     setup` installs the user's agent.
//
// The fat GUI (CEF) is packed on Linux only (--runtime).

import (
	"crypto/sha1"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/codemodify/appkatalog/internal/format"
	msi "goframework.io/packaging-msi"
)

// appkatalogWindows lays out the MSI from a build folder of .exe programs.
func appkatalogWindows(p Package, options AppkatalogOptions, title format.Text) (Package, error) {
	present, err := listPrograms(options.Programs, ".exe")
	if err != nil {
		return p, err
	}
	for _, program := range Programs {
		file := filepath.Join(options.Programs, program+".exe")
		if err := checkPE(file, options.Arch); err != nil {
			return p, err
		}
		p.Files = append(p.Files, File{Path: "/bin/" + program + ".exe", Mode: 0o755, Source: file})
	}
	p.Files = append(p.Files, File{Path: "/bin/appk.exe", Kind: HardLink, Target: "/bin/appkatalog.exe", Mode: 0o755})
	if present[GUI] {
		file := filepath.Join(options.Programs, GUI+".exe")
		if err := checkPE(file, options.Arch); err != nil {
			return p, err
		}
		p.Files = append(p.Files, File{Path: "/bin/" + GUI + ".exe", Mode: 0o755, Source: file})
		p.Shortcuts = []msi.Shortcut{{Name: title.In("en"), Target: "/bin/" + GUI + ".exe", Description: "Find, install and update apps"}}
	}
	p.UpgradeCode = upgradeCode(p.Name)
	p.ProductName = title.In("en")
	return p, nil
}

// appkatalogMacOS lays out the macOS package from a build folder of
// Mach-O programs.
func appkatalogMacOS(p Package, options AppkatalogOptions, branded bool) (Package, error) {
	present, err := listPrograms(options.Programs, "")
	if err != nil {
		return p, err
	}
	home := "/usr/local/bin"
	if branded {
		home = "/usr/local/lib/" + options.Name
		p.Files = append(p.Files, File{Path: home, Kind: Dir, Mode: 0o755},
			File{Path: "/usr/local/bin/" + options.Name, Kind: Symlink, Target: "../lib/" + options.Name + "/appkatalog"})
	}
	names := slices.Clone(Programs)
	if present[GUI] {
		names = append(names, GUI)
	}
	for _, program := range names {
		file := filepath.Join(options.Programs, program)
		if err := checkMachO(file, options.Arch); err != nil {
			return p, err
		}
		p.Files = append(p.Files, File{Path: path.Join(home, program), Mode: 0o755, Source: file})
	}
	p.Files = append(p.Files, File{Path: path.Join(home, "appk"), Kind: HardLink, Target: path.Join(home, "appkatalog"), Mode: 0o755})
	p.Identifier = "net.appkatalog.pkg." + strings.ReplaceAll(options.Name, "_", "-")
	return p, nil
}

// listPrograms reads a Windows or macOS build folder: appkatalog's
// programs (each with suffix), optionally the GUI, brand build's appk and
// icons/, nothing else; which are there, by program name.
func listPrograms(folder, suffix string) (map[string]bool, error) {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return nil, fmt.Errorf("the programs: %w", err)
	}
	present := map[string]bool{}
	for _, entry := range entries {
		name := strings.TrimSuffix(entry.Name(), suffix)
		if suffix != "" && name == entry.Name() && !(entry.Name() == "icons" && entry.IsDir()) {
			return nil, fmt.Errorf("%s: %s is not one of appkatalog's programs (%s)", folder, entry.Name(), suffix)
		}
		if !slices.Contains(Programs, name) && name != GUI && name != "appk" && !(name == "icons" && entry.IsDir()) {
			return nil, fmt.Errorf("%s: %s is not one of appkatalog's programs", folder, entry.Name())
		}
		present[name] = true
	}
	for _, program := range Programs {
		if !present[program] {
			return nil, fmt.Errorf("%s has no %s%s (the programs: %s, and optionally %s)", folder, program, suffix, strings.Join(Programs, ", "), GUI)
		}
	}
	return present, nil
}

// checkPE checks a program is a Windows executable (PE32+) for the
// architecture.
func checkPE(file, arch string) error {
	handle, err := os.Open(file)
	if err != nil {
		return err
	}
	defer handle.Close()
	header := make([]byte, 64)
	if _, err := io.ReadFull(handle, header); err != nil || string(header[:2]) != "MZ" {
		return fmt.Errorf("%s: not a Windows program", file)
	}
	at := int64(binary.LittleEndian.Uint32(header[60:]))
	pe := make([]byte, 6)
	if _, err := handle.ReadAt(pe, at); err != nil || string(pe[:4]) != "PE\x00\x00" {
		return fmt.Errorf("%s: not a Windows program", file)
	}
	machine := map[string]uint16{"amd64": 0x8664, "arm64": 0xaa64}[arch]
	if binary.LittleEndian.Uint16(pe[4:]) != machine {
		return fmt.Errorf("%s: not an %s program", file, arch)
	}
	return nil
}

// checkMachO checks a program is a 64-bit Mach-O executable for the
// architecture (Go writes thin ones).
func checkMachO(file, arch string) error {
	handle, err := os.Open(file)
	if err != nil {
		return err
	}
	defer handle.Close()
	header := make([]byte, 8)
	if _, err := io.ReadFull(handle, header); err != nil || binary.LittleEndian.Uint32(header) != 0xfeedfacf {
		return fmt.Errorf("%s: not a 64-bit macOS program", file)
	}
	cpu := map[string]uint32{"amd64": 0x01000007, "arm64": 0x0100000c}[arch]
	if binary.LittleEndian.Uint32(header[4:]) != cpu {
		return fmt.Errorf("%s: not an %s program", file, arch)
	}
	return nil
}

// upgradeCode is the MSI's UpgradeCode for a package name: a GUID made
// from it (a name-based UUID, version 5, in appkatalog's own namespace),
// so every version of appkatalog's package, and of a brand's edition,
// keeps its own.
func upgradeCode(name string) string {
	sum := sha1.Sum([]byte("appkatalog.net/msi-upgrade-code/" + name))
	sum[6] = sum[6]&0x0f | 0x50
	sum[8] = sum[8]&0x3f | 0x80
	return fmt.Sprintf("{%X-%X-%X-%X-%X}", sum[0:4], sum[4:6], sum[6:8], sum[8:10], sum[10:16])
}
