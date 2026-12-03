package site

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/codemodify/appkatalog/internal/format"
)

//go:embed files
var files embed.FS

// Marker is the file that says a folder is a site this package wrote, so
// Write may replace it.
const Marker = "store/site.txt"

// Installer is one of App Katalog's installers on the downloads site.
type Installer struct {
	System, Kind, Arch, File string
}

// Installers are App Katalog's installers (self-release.sh's names,
// NAME-<os>-<arch>.<ext>), in the order the home page lists them.
func Installers() []Installer {
	var list []Installer
	for _, each := range []struct{ system, kind, os, ext string }{
		{"Windows", "installer", "windows", "msi"},
		{"macOS", "installer", "macos", "pkg"},
		{"Linux", "Debian, Ubuntu", "linux", "deb"},
		{"Linux", "Fedora, openSUSE", "linux", "rpm"},
		{"Linux", "Arch", "linux", "pkg.tar.zst"},
		{"FreeBSD", "package", "freebsd", "pkg"},
	} {
		for _, arch := range []string{"amd64", "arm64"} {
			list = append(list, Installer{System: each.system, Kind: each.kind, Arch: arches[arch], File: "appkatalog-" + each.os + "-" + arch + "." + each.ext})
		}
	}
	return list
}

// page is what a template gets.
type page struct {
	Title, Subtitle string
	// Styles are extra stylesheets (the publishers' own, kept apart so its
	// layout can be swapped alone).
	Styles    []string
	Catalog   *Catalog
	Publisher *Publisher
	App       *App
	Apps      []*App
	// Tabs are the categories of Apps, All first.
	Tabs       []tab
	Installers []Installer
	Recent     []*App
	// Section is the nav entry the page belongs to.
	Section string
}

type tab struct {
	Name, Slug string
	Count      int
}

var functions = template.FuncMap{
	"num":  func(i int) string { return fmt.Sprintf("%02d", i+1) },
	"size": Size,
	"slug": CategorySlug,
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
	"firstPublishers": func(n int, list []*Publisher) []*Publisher {
		if len(list) > n {
			return list[:n]
		}
		return list
	},
	"download": func(base, file string) string { return strings.TrimSuffix(base, "/") + "/" + file },
	"platforms": func(list []PlatformInfo) string {
		var seen []string
		for _, each := range list {
			goos, _, _ := strings.Cut(each.ID, "/")
			label := systemLabel(goos)
			if len(seen) == 0 || seen[len(seen)-1] != label {
				seen = append(seen, label)
			}
		}
		return strings.Join(seen, ", ")
	},
	"inc": func(i int) int { return i + 1 },
}

func templates() (*template.Template, error) {
	return template.New("").Funcs(functions).ParseFS(files, "files/*.html")
}

// tabs are the categories apps fall in, All first.
func tabs(apps []*App) []tab {
	counts := map[string]int{}
	for _, app := range apps {
		counts[app.Category]++
	}
	list := []tab{{Name: "All", Slug: "all", Count: len(apps)}}
	for _, name := range Categories {
		if counts[name] > 0 {
			list = append(list, tab{Name: name, Slug: CategorySlug(name), Count: counts[name]})
		}
	}
	return list
}

// recent are the newest apps (no runtimes), newest first.
func recent(apps []*App) []*App {
	var list []*App
	for _, app := range apps {
		if !app.Runtime {
			list = append(list, app)
		}
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].Published > list[j].Published })
	return list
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
	pubStyle := []string{"/store/publishers.css"}
	if err := render("/", "home", page{Title: "App Katalog", Styles: pubStyle, Apps: catalog.Apps, Tabs: tabs(catalog.Apps),
		Installers: Installers(), Recent: recent(catalog.Apps), Section: "home"}); err != nil {
		return nil, err
	}
	if err := render("/publishers/", "publishers", page{Title: "Publishers", Styles: pubStyle, Section: "publishers",
		Subtitle: "Who publishes apps for App Katalog. Add a publisher's registry to App Katalog and its apps appear there."}); err != nil {
		return nil, err
	}
	if err := render("/apps/", "apps", page{Title: "Apps", Apps: catalog.Apps, Tabs: tabs(catalog.Apps), Section: "apps",
		Subtitle: "Every app the publishers here publish. Each installs through App Katalog, from its publisher's own registry."}); err != nil {
		return nil, err
	}
	for _, publisher := range catalog.Publishers {
		if err := render(publisher.Path, "publisher", page{Title: publisher.Name, Publisher: publisher, Apps: publisher.Apps,
			Tabs: tabs(publisher.Apps), Section: "publishers"}); err != nil {
			return nil, err
		}
		for _, app := range publisher.Apps {
			if err := render(app.Path, "app", page{Title: app.Title, Publisher: publisher, App: app, Section: "apps"}); err != nil {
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
// index.html, publishers, apps, store and each publisher's folder.
func Paths(catalog *Catalog) []string {
	list := []string{"index.html", "publishers", "apps", "store"}
	for _, publisher := range catalog.Publishers {
		list = append(list, strings.Trim(publisher.Path, "/"))
	}
	return list
}
