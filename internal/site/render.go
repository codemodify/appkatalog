package site

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"html/template"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"unicode"

	"github.com/codemodify/appkatalog/internal/format"
)

//go:embed files
var files embed.FS

// Marker is the file that says a folder is a site this package wrote, so
// Write may replace it.
const Marker = "store/site.txt"

// Installer is one of App Katalog's installers on the downloads site.
type Installer struct {
	OS, System, Kind, Arch, File string
}

// Installers are App Katalog's installers (self-release.sh's names,
// NAME-<os>-<arch>.<ext>), in the order the pages list them.
func Installers() []Installer {
	var list []Installer
	for _, each := range []struct{ goos, system, kind, os, ext string }{
		{"windows", "Windows", "Installer (.msi)", "windows", "msi"},
		{"darwin", "macOS", "Installer (.pkg)", "macos", "pkg"},
		{"linux", "Linux", "Debian, Ubuntu (.deb)", "linux", "deb"},
		{"linux", "Linux", "Fedora, openSUSE (.rpm)", "linux", "rpm"},
		{"linux", "Linux", "Arch (.pkg.tar.zst)", "linux", "pkg.tar.zst"},
		{"freebsd", "FreeBSD", "Package (.pkg)", "freebsd", "pkg"},
	} {
		for _, arch := range []string{"amd64", "arm64"} {
			list = append(list, Installer{OS: each.goos, System: each.system, Kind: each.kind, Arch: arches[arch], File: "appkatalog-" + each.os + "-" + arch + "." + each.ext})
		}
	}
	return list
}

// GetSystem is a system the Get App Katalog section offers: its one-liner
// and its installers.
type GetSystem struct {
	OS, Name, Shell, Line string
	Installers            []Installer
}

func getSystems(downloads string) []GetSystem {
	base := strings.TrimSuffix(downloads, "/") + "/"
	unix := "curl -fsSL " + base + "appkatalog.sh | sh"
	list := []GetSystem{
		{OS: "linux", Name: "Linux", Shell: "Terminal", Line: unix},
		{OS: "darwin", Name: "macOS", Shell: "Terminal", Line: unix},
		{OS: "windows", Name: "Windows", Shell: "PowerShell", Line: "irm " + base + "appkatalog.ps1 | iex"},
		{OS: "freebsd", Name: "FreeBSD", Shell: "Terminal", Line: unix},
	}
	for i := range list {
		for _, installer := range Installers() {
			if installer.OS == list[i].OS {
				list[i].Installers = append(list[i].Installers, installer)
			}
		}
	}
	return list
}

// page is what a template gets.
type page struct {
	Title, Subtitle string
	// Section is the nav entry the page belongs to.
	Section   string
	Catalog   *Catalog
	Publisher *Publisher
	App       *App
	Apps      []*App
	// Category is a category page's.
	Category *categoryRow
	// Chips are the categories of Apps, All first.
	Chips      []categoryRow
	Get        []GetSystem
	Recent     []*App
	Publishers []*Publisher
	// More are other apps of the app's publisher.
	More []*App
}

type categoryRow struct {
	Name, Slug string
	Count      int
	Apps       []*App
}

var levelRank = map[string]int{LevelPlatinum: 0, LevelGold: 1, LevelGreen: 2, "": 3}

// The levels as format names them.
const (
	LevelPlatinum = format.LevelPlatinum
	LevelGold     = format.LevelGold
	LevelGreen    = format.LevelGreen
)

var functions = template.FuncMap{
	"icon":    Icon,
	"catIcon": func(category string) template.HTML { return Icon("cat-" + CategorySlug(category)) },
	"osIcon":  func(goos string) template.HTML { return Icon("os-" + goos) },
	"size":    Size,
	"slug":    CategorySlug,
	"title": func(text string) string {
		if text == "" {
			return ""
		}
		return strings.ToUpper(text[:1]) + text[1:]
	},
	"plural": func(n int, one, many string) string {
		if n == 1 {
			return fmt.Sprintf("%d %s", n, one)
		}
		return fmt.Sprintf("%d %s", n, many)
	},
	"html": func(text string) template.HTML { return template.HTML(text) }, // only for describe's safe HTML
	"first": func(n int, apps []*App) []*App {
		if len(apps) > n {
			return apps[:n]
		}
		return apps
	},
	"download": func(base, file string) string { return strings.TrimSuffix(base, "/") + "/" + file },
	"systems":  systemsOf,
	"monogram": monogram,
	"hue":      hue,
	"blurb":    blurb,
	"levelWords": func(p *Publisher) string {
		if p.Level == "" {
			return "Not verified"
		}
		return fmt.Sprintf("%s · proven in %s", strings.ToUpper(p.Level[:1])+p.Level[1:], plural(p.Proven, "place", "places"))
	},
	"inc": func(i int) int { return i + 1 },
	"withIcons": func(n int, apps []*App) []*App {
		var list []*App
		for _, app := range apps {
			if app.Icon != nil && len(list) < n {
				list = append(list, app)
			}
		}
		return list
	},
	"firstPublishers": func(n int, list []*Publisher) []*Publisher {
		if len(list) > n {
			return list[:n]
		}
		return list
	},
	"getData": func(p page) struct {
		Downloads string
		Systems   []GetSystem
	} {
		return struct {
			Downloads string
			Systems   []GetSystem
		}{p.Catalog.Downloads, p.Get}
	},
	"sub":   func(a, b int) int { return a - b },
	"field": func(id, text string) struct{ ID, Text string } { return struct{ ID, Text string }{id, text} },
}

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

// systemsOf are the systems (not the processors) a release is built for,
// in order: {OS, Name}.
func systemsOf(platforms []PlatformInfo) []struct{ OS, Name string } {
	var list []struct{ OS, Name string }
	for _, platform := range platforms {
		goos, _, _ := strings.Cut(platform.ID, "/")
		if len(list) == 0 || list[len(list)-1].OS != goos {
			list = append(list, struct{ OS, Name string }{goos, systemLabel(goos)})
		}
	}
	return list
}

// monogram is a publisher's initials for its tile: its name's first
// letter (and the second word's, if any).
func monogram(name string) string {
	var letters []rune
	for _, word := range strings.FieldsFunc(name, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		letters = append(letters, unicode.ToUpper([]rune(word)[0]))
		if len(letters) == 2 {
			break
		}
	}
	if len(letters) == 0 {
		return "?"
	}
	return string(letters)
}

// hue is a monogram tile's colour, from an ID: one of the stylesheet's
// twelve (.h0 to .h11).
func hue(id string) int {
	sum := fnv.New32a()
	sum.Write([]byte(id))
	return int(sum.Sum32() % 12)
}

// blurb is a publisher's line: what it publishes.
func blurb(p *Publisher) string {
	if len(p.Apps) == 0 {
		return "No apps listed yet."
	}
	var names []string
	for _, row := range categories(p.Apps) {
		names = append(names, strings.ToLower(row.Name))
	}
	what := names[0]
	switch {
	case len(names) == 2:
		what = names[0] + " and " + names[1]
	case len(names) == 3:
		what = names[0] + ", " + names[1] + " and " + names[2]
	case len(names) > 3:
		what = names[0] + ", " + names[1] + ", " + names[2] + " and more"
	}
	return fmt.Sprintf("Publishes %s: %s.", plural(len(p.Apps), "app", "apps"), what)
}

func templates() (*template.Template, error) {
	return template.New("").Funcs(functions).ParseFS(files, "files/*.html")
}

// categories are the categories apps fall in, in Categories' order, each
// with its apps.
func categories(apps []*App) []categoryRow {
	byName := map[string][]*App{}
	for _, app := range apps {
		byName[app.Category] = append(byName[app.Category], app)
	}
	var list []categoryRow
	for _, name := range Categories {
		if len(byName[name]) > 0 {
			list = append(list, categoryRow{Name: name, Slug: CategorySlug(name), Count: len(byName[name]), Apps: byName[name]})
		}
	}
	return list
}

func chips(apps []*App) []categoryRow {
	return append([]categoryRow{{Name: "All", Slug: "all", Count: len(apps)}}, categories(apps)...)
}

// recent are the newest apps, newest first (by title within a day).
func recent(apps []*App) []*App {
	list := slices.Clone(apps)
	sort.SliceStable(list, func(i, j int) bool { return list[i].Published > list[j].Published })
	return list
}

// ranked are the publishers by level (platinum first), then by name.
func ranked(list []*Publisher) []*Publisher {
	out := slices.Clone(list)
	sort.SliceStable(out, func(i, j int) bool {
		if levelRank[out[i].Level] != levelRank[out[j].Level] {
			return levelRank[out[i].Level] < levelRank[out[j].Level]
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

// searchEntry is one row of /store/search.json, the search field's index.
type searchEntry struct {
	Kind     string `json:"k"`
	Title    string `json:"t"`
	Sub      string `json:"s"`
	URL      string `json:"u"`
	Icon     string `json:"i,omitempty"`
	Category string `json:"c,omitempty"`
	Text     string `json:"x"`
}

// SearchIndex is /store/search.json: every publisher and app, their words.
func SearchIndex(catalog *Catalog) ([]byte, error) {
	var rows []searchEntry
	for _, p := range ranked(catalog.Publishers) {
		rows = append(rows, searchEntry{Kind: "publisher", Title: p.Name, Sub: p.ID, URL: p.Path,
			Text: strings.ToLower(p.Name + " " + p.ID)})
	}
	for _, app := range catalog.Apps {
		row := searchEntry{Kind: "app", Title: app.Title, Sub: app.Publisher.Name + " · " + app.Category, URL: app.Path, Category: CategorySlug(app.Category),
			Text: strings.ToLower(strings.Join(append([]string{app.Title, app.ManifestTitle, app.Summary, app.Name, app.Category, app.Publisher.Name}, app.Tags...), " "))}
		if app.Icon != nil {
			row.Icon = app.Icon.Path
		}
		rows = append(rows, row)
	}
	return json.Marshal(rows) // escapes <, > and & as <...: no markup survives
}

// Pages are the site's pages by their path ("/", "/apps/"), as HTML.
func Pages(catalog *Catalog) (map[string][]byte, error) {
	t, err := templates()
	if err != nil {
		return nil, err
	}
	pages := map[string][]byte{}
	render := func(at, name string, data page) error {
		data.Catalog = catalog
		var out bytes.Buffer
		if err := t.ExecuteTemplate(&out, name, data); err != nil {
			return fmt.Errorf("%s: %w", at, err)
		}
		pages[at] = out.Bytes()
		return nil
	}
	get := getSystems(catalog.Downloads)
	publishers := ranked(catalog.Publishers)
	if err := render("/", "home", page{Title: "App Katalog", Section: "discover", Apps: catalog.Apps, Chips: categories(catalog.Apps),
		Get: get, Recent: recent(catalog.Apps), Publishers: publishers}); err != nil {
		return nil, err
	}
	if err := render("/publishers/", "publishers", page{Title: "Publishers", Section: "publishers", Publishers: publishers,
		Subtitle: "Every publisher hosts its own signed registry. Add one to App Katalog and its apps appear there, checked on your machine."}); err != nil {
		return nil, err
	}
	if err := render("/apps/", "apps", page{Title: "All apps", Section: "apps", Apps: catalog.Apps, Chips: chips(catalog.Apps),
		Subtitle: "Every app the publishers here publish, each installed through App Katalog from its publisher's own registry."}); err != nil {
		return nil, err
	}
	if err := render("/categories/", "categories", page{Title: "Categories", Section: "categories", Chips: categories(catalog.Apps),
		Subtitle: "Browse the apps by what they are for."}); err != nil {
		return nil, err
	}
	for _, row := range categories(catalog.Apps) {
		if err := render("/categories/"+row.Slug+"/", "category", page{Title: row.Name, Section: "categories", Category: &row, Apps: row.Apps,
			Chips: categories(catalog.Apps)}); err != nil {
			return nil, err
		}
	}
	for _, publisher := range catalog.Publishers {
		if err := render(publisher.Path, "publisher", page{Title: publisher.Name, Section: "publishers", Publisher: publisher,
			Apps: publisher.Apps, Chips: chips(publisher.Apps), Get: get}); err != nil {
			return nil, err
		}
		for _, app := range append(slices.Clone(publisher.Apps), publisher.Runtimes...) {
			var more []*App
			for _, other := range publisher.Apps {
				if other != app && len(more) < 4 {
					more = append(more, other)
				}
			}
			if err := render(app.Path, "app", page{Title: app.Title, Section: "apps", Publisher: publisher, App: app, More: more}); err != nil {
				return nil, err
			}
		}
	}
	return pages, nil
}

// Write writes the site into out: each page as <path>/index.html, the
// pictures and the stylesheets and script under store/. out must be new,
// empty, or a site Write made before (its Marker), which is replaced.
func Write(out string, catalog *Catalog) error {
	pages, err := Pages(catalog)
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(out)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return err
	case len(entries) > 0:
		if _, err := os.Stat(filepath.Join(out, filepath.FromSlash(Marker))); err != nil {
			return fmt.Errorf("%s holds other files: give a new or empty folder", out)
		}
		if err := os.RemoveAll(out); err != nil {
			return err
		}
	}
	write := func(at string, data []byte) error {
		relative := strings.Trim(at, "/")
		file := out
		if relative != "" {
			if err := format.CheckSafePath("path", relative); err != nil {
				return err
			}
			file = filepath.Join(out, filepath.FromSlash(relative))
		}
		if strings.HasSuffix(at, "/") {
			file = filepath.Join(file, "index.html")
		}
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return err
		}
		return os.WriteFile(file, data, 0o644)
	}
	for at, data := range pages {
		if err := write(at, data); err != nil {
			return err
		}
	}
	for at, data := range catalog.Pictures {
		if err := write(at, data); err != nil {
			return err
		}
	}
	index, err := SearchIndex(catalog)
	if err != nil {
		return err
	}
	if err := write("/store/search.json", index); err != nil {
		return err
	}
	for _, name := range []string{"site.css", "publishers.css", "site.js"} {
		data, err := files.ReadFile("files/" + name)
		if err != nil {
			return err
		}
		if err := write("/store/"+name, data); err != nil {
			return err
		}
	}
	return write("/"+Marker, []byte("appkatalog.net's store pages, made by appkatalog-registry site at "+catalog.Made.Format("2006-01-02T15:04:05Z")+"\n"))
}

// Paths are the top-level names a site holds (for an upload's filters):
// index.html, publishers, apps, categories, store and each publisher's
// folder.
func Paths(catalog *Catalog) []string {
	list := []string{"index.html", "publishers", "apps", "categories", "store"}
	for _, publisher := range catalog.Publishers {
		list = append(list, strings.Trim(publisher.Path, "/"))
	}
	return list
}
