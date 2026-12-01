package pack

import (
	"debug/elf"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/codemodify/appkatalog/internal/format"
	"github.com/codemodify/appkatalog/internal/ospkg"
)

// CEFRuntimeOptions are CEFRuntime's.
type CEFRuntimeOptions struct {
	// CEF is the runtime's files as the build machine laid them out: CEF's
	// Release distribution with its Resources flattened beside libcef,
	// fat-native's wrapper (libchromium_webview.so, chromium_webview.dll)
	// and helper (cwv_helper) built against exactly that CEF, and the
	// distribution's LICENSE.txt and CREDITS.html.
	CEF string
	// Out is the source folder made: appkatalog-app.json and
	// dist/<os>-<arch>/, ready for Build.
	Out string
	// App is the runtime's ID (codemodify.net/cef); Publisher its
	// publisher's name.
	App, Publisher string
	// API is the wrapper's API version (cwv_api_version): the runtime's
	// link is desktop-web/cef/<API>, where desktop-web looks.
	API int
	// Platform is the platform the files are for (linux/amd64).
	Platform string
	// NoStrip keeps the libraries' debug information (CEF's minimal
	// distribution's libcef.so is 1.48 GB with it, 278 MB without).
	NoStrip bool
}

// cefLeftOut are the distribution's files a runtime does not ship: the
// headers, the wrapper's sources, the build files, the tests.
var cefLeftOut = []string{"include", "libcef_dll", "cmake", "bazel", "WORKSPACE", "MODULE.bazel", ".bazelversion",
	"tests", "CMakeLists.txt", "README.txt", "e2e", "wlpointer"}

// CEFRuntime makes a CEF runtime's source folder (spec 2.5): its files
// copied (links followed), the wrapper's and the helper's RUNPATH set to
// $ORIGIN (they find libcef beside them), the libraries stripped, and an
// appkatalog-app.json whose release is a runtime linked at
// desktop-web/cef/<API>.
func CEFRuntime(options CEFRuntimeOptions) error {
	if err := format.CheckAppID(options.App); err != nil {
		return fmt.Errorf("--app: %w", err)
	}
	if err := format.CheckPlatform("--platform", options.Platform); err != nil {
		return err
	}
	if options.API < 1 || options.API > 9999 {
		return refuse("--api", "%d: the wrapper's API version, 1 or more", options.API)
	}
	goos, goarch, _ := strings.Cut(options.Platform, "/")
	needed := []string{"libcef.so", "libchromium_webview.so", "cwv_helper"}
	if goos == "windows" {
		needed = []string{"libcef.dll", "chromium_webview.dll", "cwv_helper.exe"}
	}
	needed = append(needed, "LICENSE.txt", "CREDITS.html")
	for _, name := range needed {
		if info, err := os.Stat(filepath.Join(options.CEF, name)); err != nil || !info.Mode().IsRegular() {
			return refuse("--cef", "%s: no %s (CEF's Release files, fat-native's wrapper and helper, the distribution's LICENSE.txt and CREDITS.html)", options.CEF, name)
		}
	}
	if entries, err := os.ReadDir(options.Out); err == nil && len(entries) > 0 {
		return refuse("--out", "%s is not empty", options.Out)
	}
	dist := filepath.Join(options.Out, "dist", goos+"-"+goarch)
	if err := os.MkdirAll(dist, 0o755); err != nil {
		return err
	}
	entries, err := os.ReadDir(options.CEF)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		if slices.Contains(cefLeftOut, name) || strings.HasSuffix(name, ".bazel") || strings.HasSuffix(name, ".bazelrc") {
			continue
		}
		if err := copyFollowing(filepath.Join(options.CEF, name), filepath.Join(dist, name)); err != nil {
			return err
		}
	}
	if goos != "windows" && goos != "darwin" {
		for _, name := range []string{"libchromium_webview.so", "cwv_helper"} {
			if err := runpathOrigin(filepath.Join(dist, name)); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
		}
		if !options.NoStrip {
			strip, err := exec.LookPath("strip")
			if err != nil {
				return refuse("--cef", "no strip (binutils) on this machine: the runtime ships stripped (or --no-strip)")
			}
			err = filepath.WalkDir(dist, func(path string, entry os.DirEntry, err error) error {
				if err != nil || !entry.Type().IsRegular() || !isELF(path) {
					return err
				}
				if output, err := exec.Command(strip, "--strip-unneeded", path).CombinedOutput(); err != nil {
					return fmt.Errorf("strip %s: %v: %s", path, err, output)
				}
				return nil
			})
			if err != nil {
				return err
			}
		}
	}
	// what CEF needs of the system (spec 2.5): an app needing it on a system
	// without them is refused with the command that installs them
	var libraries []format.Library
	if goos == "linux" {
		if libraries, err = ospkg.RuntimeLibraries(dist); err != nil {
			return err
		}
	}
	link := fmt.Sprintf("desktop-web/cef/%d", options.API)
	publisher := options.Publisher
	if publisher == "" {
		publisher, _, _ = strings.Cut(options.App, "/")
	}
	source := map[string]any{
		"kind": format.KindSource, "schema": format.Schema, "app": options.App,
		"publisher": map[string]any{"name": map[string]string{"en": publisher}},
		"title":     map[string]string{"en": "CEF"},
		"summary":   map[string]string{"en": "The Chromium web engine desktop-web's fat apps draw with, shared by every app needing it"},
		"description": map[string]string{"en": "The Chromium Embedded Framework (CEF) with the desktop-web wrapper, API version " +
			fmt.Sprint(options.API) + ". App Katalog installs it with the first app that needs it and removes it with the last; " +
			"it is never run by itself. Its licences: LICENSE.txt (CEF and Chromium, BSD) and CREDITS.html (the third parties' credits), in its folder."},
		"tags":     []string{"runtime", "web"},
		"license":  map[string]string{"spdx": "BSD-3-Clause", "url": "https://bitbucket.org/chromiumembedded/cef/src/master/LICENSE.txt"},
		"links":    map[string]string{"source": "https://bitbucket.org/chromiumembedded/cef"},
		"channels": []string{"stable"}, "platforms": []string{options.Platform},
		"dist": DefaultDist, "format": map[string]string{"*": format.TarXz},
		"commands": []any{},
		"runtime":  map[string]any{"link": map[string]string{options.Platform: link}},
	}
	if len(libraries) > 0 {
		source["system_libraries"] = map[string]any{options.Platform: libraries}
	}
	data, err := json.MarshalIndent(source, "", "\t")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(options.Out, SourceFile), append(data, '\n'), 0o644)
}

// copyFollowing copies a file or a folder, links followed.
func copyFollowing(from, to string) error {
	info, err := os.Stat(from)
	if err != nil {
		return err
	}
	if info.IsDir() {
		if err := os.MkdirAll(to, 0o755); err != nil {
			return err
		}
		entries, err := os.ReadDir(from)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if err := copyFollowing(filepath.Join(from, entry.Name()), filepath.Join(to, entry.Name())); err != nil {
				return err
			}
		}
		return nil
	}
	if !info.Mode().IsRegular() {
		return refuse(from, "not a file or a folder")
	}
	source, err := os.Open(from)
	if err != nil {
		return err
	}
	defer source.Close()
	mode := os.FileMode(0o644)
	if info.Mode()&0o111 != 0 {
		mode = 0o755
	}
	target, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(target, source); err != nil {
		target.Close()
		return err
	}
	return target.Close()
}

// isELF says whether a file starts as an ELF object.
func isELF(path string) bool {
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	magic := make([]byte, 4)
	_, err = io.ReadFull(file, magic)
	return err == nil && string(magic) == "\x7fELF"
}

// runpathOrigin rewrites an ELF object's RUNPATH (or RPATH) to $ORIGIN in
// place: the string only gets shorter, padded with NULs; an object without
// one is left as it is.
func runpathOrigin(path string) error {
	file, err := elf.Open(path)
	if err != nil {
		return err
	}
	dynamic := file.SectionByType(elf.SHT_DYNAMIC)
	if dynamic == nil {
		file.Close()
		return nil
	}
	if int(dynamic.Link) >= len(file.Sections) {
		file.Close()
		return errors.New("its dynamic section names no string table")
	}
	strtab := file.Sections[dynamic.Link]
	entries, err := dynamic.Data()
	if err != nil {
		file.Close()
		return err
	}
	order, class := file.ByteOrder, file.Class
	file.Close()
	size := 16
	if class == elf.ELFCLASS32 {
		size = 8
	}
	var offsets []uint64
	for at := 0; at+size <= len(entries); at += size {
		var tag, value uint64
		if class == elf.ELFCLASS32 {
			tag, value = uint64(order.Uint32(entries[at:])), uint64(order.Uint32(entries[at+4:]))
		} else {
			tag, value = order.Uint64(entries[at:]), order.Uint64(entries[at+8:])
		}
		if elf.DynTag(tag) == elf.DT_RUNPATH || elf.DynTag(tag) == elf.DT_RPATH {
			offsets = append(offsets, strtab.Offset+value)
		}
	}
	if len(offsets) == 0 {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	for _, start := range offsets {
		end := start
		for end < uint64(len(data)) && data[end] != 0 {
			end++
		}
		if end-start < uint64(len("$ORIGIN")) {
			return fmt.Errorf("its RUNPATH %q is shorter than $ORIGIN", data[start:end])
		}
		copy(data[start:end], make([]byte, end-start))
		copy(data[start:], "$ORIGIN")
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, info.Mode().Perm())
}
