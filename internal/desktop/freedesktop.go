package desktop

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/codemodify/appkatalog/internal/format"
)

// Freedesktop is the integration of Linux and the BSDs: .desktop entries
// in $XDG_DATA_HOME/applications, icons in the hicolor theme, a
// shared-mime-info package for the file types, defaults in
// $XDG_CONFIG_HOME/mimeapps.list only when the user said yes, and
// $XDG_CONFIG_HOME/autostart. update-desktop-database and
// update-mime-database are run when present.
type Freedesktop struct {
	// Home is the home folder; "" is the user's.
	Home string
	// NoTools skips the update-*-database tools (tests).
	NoTools bool
}

// iconSizes are the hicolor sizes made from the release's icon.
var iconSizes = []int{48, 64, 128, 256}

// defaultMark marks a default set in mimeapps.list in Install's list.
const defaultMark = "mimeapps.list:"

func (thisRef *Freedesktop) folders() (data, config string, err error) {
	home := thisRef.Home
	if home == "" {
		if home, err = os.UserHomeDir(); err != nil {
			return "", "", err
		}
	}
	data, config = filepath.Join(home, ".local", "share"), filepath.Join(home, ".config")
	if thisRef.Home == "" {
		if value := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(value) {
			data = value
		}
		if value := os.Getenv("XDG_CONFIG_HOME"); filepath.IsAbs(value) {
			config = value
		}
	}
	return data, config, nil
}

// Install makes the app's entries.
func (thisRef *Freedesktop) Install(app App) ([]string, error) {
	data, config, err := thisRef.folders()
	if err != nil {
		return nil, err
	}
	var made []string
	write := func(path string, content []byte) error {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		temporary := path + ".appkatalog-new"
		if err := os.WriteFile(temporary, content, 0o644); err != nil {
			return err
		}
		if err := os.Rename(temporary, path); err != nil {
			os.Remove(temporary)
			return err
		}
		made = append(made, path)
		return nil
	}
	icon := ""
	if app.Icon != "" {
		if source, err := readPNG(app.Icon); err == nil {
			icon = IconName(app.ID)
			for _, size := range iconSizes {
				var encoded bytes.Buffer
				if err := png.Encode(&encoded, scale(source, size)); err != nil {
					return made, err
				}
				path := filepath.Join(data, "icons", "hicolor", fmt.Sprintf("%dx%d", size, size), "apps", icon+".png")
				if err := write(path, encoded.Bytes()); err != nil {
					return made, err
				}
			}
		}
	}
	var mimes, defaults []string
	for _, command := range app.Commands {
		id := EntryID(app.ID, command.Name)
		var types []string
		if command.Opens != nil {
			for _, kind := range command.Opens.FileTypes {
				types = append(types, kind.MIME)
			}
			for _, scheme := range command.Opens.URLSchemes {
				types = append(types, "x-scheme-handler/"+scheme.Scheme)
			}
			if len(command.Opens.FileTypes) > 0 {
				if err := write(filepath.Join(data, "mime", "packages", id+".xml"), mimePackage(command.Opens.FileTypes, app.Language)); err != nil {
					return made, err
				}
				mimes = append(mimes, id)
			}
		}
		if command.Menu != nil || len(types) > 0 {
			entry := desktopEntry(app, command, icon, types, nil)
			if err := write(filepath.Join(data, "applications", id+".desktop"), entry); err != nil {
				return made, err
			}
			if command.Opens != nil {
				for _, kind := range command.Opens.FileTypes {
					if app.Defaults && kind.Default == "ask" {
						defaults = append(defaults, kind.MIME+"="+id+".desktop")
					}
				}
				for _, scheme := range command.Opens.URLSchemes {
					if app.Handlers && scheme.Default == "ask" {
						defaults = append(defaults, "x-scheme-handler/"+scheme.Scheme+"="+id+".desktop")
					}
				}
			}
		}
		if app.Autostart && command.Autostart != nil {
			entry := desktopEntry(app, command, icon, nil, command.Autostart.Args)
			if err := write(filepath.Join(config, "autostart", id+".desktop"), entry); err != nil {
				return made, err
			}
		}
	}
	if len(defaults) > 0 {
		list := filepath.Join(config, "mimeapps.list")
		if err := editMimeapps(list, defaults, nil); err != nil {
			return made, err
		}
		for _, each := range defaults {
			made = append(made, defaultMark+list+"\x00"+each)
		}
	}
	thisRef.tools(data, len(mimes) > 0)
	return made, nil
}

// Remove takes away what Install made.
func (thisRef *Freedesktop) Remove(made []string) {
	if len(made) == 0 {
		return
	}
	lists := map[string][]string{}
	mime := false
	for _, each := range made {
		if rest, ok := strings.CutPrefix(each, defaultMark); ok {
			list, line, _ := strings.Cut(rest, "\x00")
			lists[list] = append(lists[list], line)
			continue
		}
		if !strings.Contains(filepath.Base(each), "appkatalog-") {
			continue // only ever its own files
		}
		os.Remove(each)
		if strings.HasSuffix(each, ".xml") {
			mime = true
		}
	}
	for list, lines := range lists {
		editMimeapps(list, nil, lines)
	}
	if data, _, err := thisRef.folders(); err == nil {
		thisRef.tools(data, mime)
	}
}

// tools runs update-desktop-database (and update-mime-database) when
// present, each within ten seconds; their failures change nothing.
func (thisRef *Freedesktop) tools(data string, mime bool) {
	if thisRef.NoTools {
		return
	}
	run := func(name string, args ...string) {
		if path, err := exec.LookPath(name); err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			exec.CommandContext(ctx, path, args...).Run()
		}
	}
	run("update-desktop-database", filepath.Join(data, "applications"))
	if mime {
		run("update-mime-database", filepath.Join(data, "mime"))
	}
}

// desktopEntry is a .desktop file (the Desktop Entry Specification 1.5).
func desktopEntry(app App, command Command, icon string, types, autostartArgs []string) []byte {
	var out strings.Builder
	out.WriteString("[Desktop Entry]\nType=Application\nVersion=1.5\n")
	title, comment := app.Title, app.Comment
	if command.Menu != nil {
		title = command.Menu.Title
		if len(command.Menu.Comment) > 0 {
			comment = command.Menu.Comment
		}
	}
	localized(&out, "Name", title)
	localized(&out, "Comment", comment)
	exec := quoteArg(command.Shim)
	if autostartArgs != nil {
		for _, arg := range autostartArgs {
			exec += " " + quoteArg(arg)
		}
	} else if len(types) > 0 {
		exec += " %U"
	}
	out.WriteString("Exec=" + escapeValue(exec) + "\n")
	if icon != "" {
		out.WriteString("Icon=" + icon + "\n")
	}
	if command.Menu != nil {
		if len(command.Menu.Categories) > 0 {
			out.WriteString("Categories=" + strings.Join(command.Menu.Categories, ";") + ";\n")
		}
		if command.Menu.Terminal {
			out.WriteString("Terminal=true\n")
		} else {
			out.WriteString("Terminal=false\n")
		}
	} else if autostartArgs == nil {
		out.WriteString("NoDisplay=true\n")
	}
	if len(types) > 0 {
		out.WriteString("MimeType=" + strings.Join(types, ";") + ";\n")
	}
	out.WriteString("X-AppKatalog-App=" + app.ID + "\n")
	return []byte(out.String())
}

// localized writes key=English and key[lang]= for each other language.
func localized(out *strings.Builder, key string, text format.Text) {
	if len(text) == 0 {
		return
	}
	out.WriteString(key + "=" + escapeValue(text["en"]) + "\n")
	var langs []string
	for lang := range text {
		if lang != "en" {
			langs = append(langs, lang)
		}
	}
	sort.Strings(langs)
	for _, lang := range langs {
		out.WriteString(key + "[" + strings.ReplaceAll(lang, "-", "_") + "]=" + escapeValue(text[lang]) + "\n")
	}
}

// escapeValue escapes a desktop entry's string value.
func escapeValue(value string) string {
	return strings.NewReplacer("\\", "\\\\", "\n", "\\n", "\t", "\\t", "\r", "\\r").Replace(value)
}

// quoteArg quotes an Exec argument (the specification's rules: double
// quotes, with ", `, $ and \ escaped; % doubled).
func quoteArg(arg string) string {
	arg = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "`", "\\`", `$`, `\$`, `%`, `%%`).Replace(arg)
	return `"` + arg + `"`
}

// mimePackage is a shared-mime-info package of file types.
func mimePackage(kinds []format.FileType, lang string) []byte {
	var out strings.Builder
	out.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	out.WriteString(`<mime-info xmlns="http://www.freedesktop.org/standards/shared-mime-info">` + "\n")
	for _, kind := range kinds {
		out.WriteString(`  <mime-type type="` + xmlEscape(kind.MIME) + `">` + "\n")
		if comment := kind.Description.In(lang); comment != "" {
			out.WriteString("    <comment>" + xmlEscape(comment) + "</comment>\n")
		}
		for _, extension := range kind.Extensions {
			out.WriteString(`    <glob pattern="*.` + xmlEscape(extension) + `"/>` + "\n")
		}
		out.WriteString("  </mime-type>\n")
	}
	out.WriteString("</mime-info>\n")
	return []byte(out.String())
}

func xmlEscape(text string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&apos;").Replace(text)
}

// editMimeapps adds and removes "<type>=<entry>" lines in mimeapps.list's
// [Default Applications], keeping every other line.
func editMimeapps(path string, add, remove []string) error {
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	if len(data) == 0 {
		lines = nil
	}
	section := -1
	for i, line := range lines {
		if strings.TrimSpace(line) == "[Default Applications]" {
			section = i
		}
	}
	if section < 0 && len(add) > 0 {
		lines = append(lines, "[Default Applications]")
		section = len(lines) - 1
	}
	removing := map[string]bool{}
	for _, line := range remove {
		removing[line] = true
	}
	adding := map[string]string{}
	for _, line := range add {
		key, _, _ := strings.Cut(line, "=")
		adding[key] = line
	}
	var out []string
	inSection := false
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") {
			inSection = i == section
		}
		if inSection {
			if removing[trimmed] {
				continue
			}
			key, _, _ := strings.Cut(trimmed, "=")
			if _, replaced := adding[key]; replaced {
				continue
			}
		}
		out = append(out, line)
		if i == section {
			var keys []string
			for key := range adding {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			for _, key := range keys {
				out = append(out, adding[key])
			}
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(strings.Join(out, "\n")+"\n"), 0o644)
}

func readPNG(path string) (image.Image, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return png.Decode(file)
}

// scale is the picture at size x size: an area average when smaller, the
// nearest pixel when larger.
func scale(source image.Image, size int) image.Image {
	bounds := source.Bounds()
	out := image.NewNRGBA(image.Rect(0, 0, size, size))
	width, height := bounds.Dx(), bounds.Dy()
	for y := 0; y < size; y++ {
		y0, y1 := bounds.Min.Y+y*height/size, bounds.Min.Y+max((y+1)*height/size, y*height/size+1)
		for x := 0; x < size; x++ {
			x0, x1 := bounds.Min.X+x*width/size, bounds.Min.X+max((x+1)*width/size, x*width/size+1)
			var r, g, b, a, n uint64
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					cr, cg, cb, ca := source.At(sx, sy).RGBA()
					r, g, b, a, n = r+uint64(cr), g+uint64(cg), b+uint64(cb), a+uint64(ca), n+1
				}
			}
			if a == 0 {
				continue
			}
			// premultiplied sums back to straight colour
			out.SetNRGBA(x, y, color.NRGBA{R: uint8(r * 255 / a), G: uint8(g * 255 / a), B: uint8(b * 255 / a), A: uint8(a / n >> 8)})
		}
	}
	return out
}
