package e2e

import (
	"encoding/json"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/codemodify/appkatalog/akapi"
	"github.com/codemodify/appkatalog/internal/pack"
	"github.com/codemodify/appkatalog/internal/site"
)

// siteWorld is a directory listing three registries, the proof files
// served from a local web root (site.Options.From):
//   - codemodify.net: hello, a viewer with screenshots, system libraries
//     and a runtime it requires, the runtime; proven at its domain and at
//     github.com/codemodify (gold);
//   - evil.example: one app whose texts are hostile;
//   - other.example: its domain's proof file lists another key than the
//     one its apps are signed with (left out, as App Katalog refuses them).
type siteWorld struct {
	directory, suite, evil, other *world
	web                           string
	options                       site.Options
}

func newSiteWorld(t *testing.T) *siteWorld {
	directory, suite, _ := suiteDirectory(t)
	s := &siteWorld{directory: directory, suite: suite, web: t.TempDir()}
	suite.publish(
		suite.release(app{name: "engine", version: "1.2", seq: 1, runtime: "test/engine"}),
		suite.release(app{name: "viewer", version: "2.0", seq: 1, menu: true, shots: true,
			libraries: map[string]any{"linux": []any{map[string]any{"name": "libmpv", "file": "libmpv.so.2", "packages": map[string]string{"apt": "libmpv2", "pacman": "mpv"}}}},
			requires:  map[string]any{"linux": []any{map[string]any{"app": "codemodify.net/engine", "versions": ">=1.0"}}}}))

	s.evil = newWorldWith(t, "evil.example", "evil.example")
	s.evil.release(app{name: "trap", version: "1.0", seq: 1}) // the source made, then made hostile
	source := filepath.Join(s.evil.dir, "src", "trap", pack.SourceFile)
	var fields map[string]any
	data, _ := os.ReadFile(source)
	must(t, json.Unmarshal(data, &fields))
	fields["title"] = map[string]string{"en": `<script>alert("title")</script>`}
	fields["summary"] = map[string]string{"en": `"><img src=x onerror=alert(1)> & 'quotes'`}
	fields["description"] = map[string]string{"en": "<script>alert(2)</script>\n\n[click](javascript:alert(3)) ![x](https://tracker.example/p.png) <iframe src=https://bad.example/></iframe>"}
	fields["links"] = map[string]string{"home": "https://evil.example/\"onmouseover=alert(4)"}
	data, _ = json.MarshalIndent(fields, "", "\t")
	must(t, os.WriteFile(source, data, 0o644))
	s.evil.publish(s.evil.release(app{name: "trap", version: "1.1", seq: 2}))

	s.other = newWorldWith(t, "other.example", "other.example")
	s.other.publish(s.other.release(app{name: "lost", version: "1.0", seq: 1}))

	// each registry listed (its proof names it), each proof served
	for _, w := range []*world{suite, s.evil, s.other} {
		file := filepath.Join(t.TempDir(), "appkatalog.json")
		must(t, os.WriteFile(file, w.proof, 0o644))
		must(t, pack.ProofAddRegistry(w.reg, file))
		proof, err := os.ReadFile(file)
		must(t, err)
		_, err = pack.ListRegistry(background, directory.reg, w.url, pack.ListOptions{Proof: proof})
		must(t, err)
		served := proof
		switch w {
		case suite: // a further place, serving the same file: gold
			var fields map[string]any
			must(t, json.Unmarshal(proof, &fields))
			fields["also"] = []string{"github.com/codemodify"}
			served, _ = json.Marshal(fields)
			s.serve(t, "raw.githubusercontent.com/codemodify/wellknown/HEAD/appkatalog.json", served)
		case s.other: // the domain now lists another key
			stranger := newWorldWith(t, "other.example", "other.example")
			served = stranger.proof
		}
		s.serve(t, w.publisherID+"/.well-known/appkatalog.json", served)
	}
	directory.build()
	s.options = site.Options{Directory: directory.url, Root: directory.rootKey(), Downloads: "https://appkatalog.net/",
		From: map[string]string{
			"https://codemodify.net/":            filepath.Join(s.web, "codemodify.net"),
			"https://evil.example/":              filepath.Join(s.web, "evil.example"),
			"https://other.example/":             filepath.Join(s.web, "other.example"),
			"https://raw.githubusercontent.com/": filepath.Join(s.web, "raw.githubusercontent.com"),
		}}
	return s
}

func (thisRef *siteWorld) serve(t *testing.T, at string, data []byte) {
	file := filepath.Join(thisRef.web, filepath.FromSlash(at))
	must(t, os.MkdirAll(filepath.Dir(file), 0o755))
	must(t, os.WriteFile(file, data, 0o644))
}

// TestSite: appkatalog.net's pages from a directory and the registries it
// lists, checked as App Katalog checks them: every page there, every link
// on them resolves in the site, a hostile publisher's text is only text,
// a registry whose apps its domain's keys do not sign shows no app, and
// the registry URL a publisher's page gives to copy is the one App
// Katalog adds, listing its apps.
func TestSite(t *testing.T) {
	s := newSiteWorld(t)
	catalog, err := site.Collect(background, s.options)
	must(t, err)
	out := filepath.Join(t.TempDir(), "site")
	must(t, site.Write(out, catalog))

	byID := map[string]*site.Publisher{}
	for _, publisher := range catalog.Publishers {
		byID[publisher.ID] = publisher
	}
	suite, evil, other := byID["codemodify.net"], byID["evil.example"], byID["other.example"]
	if len(catalog.Publishers) != 3 || suite == nil || evil == nil || other == nil {
		t.Fatalf("the publishers: %+v", catalog.Publishers)
	}
	if suite.Level != "gold" || suite.Proven != 2 || len(suite.Apps) != 2 || len(suite.Runtimes) != 1 || suite.RegistryURL != s.suite.url || suite.Root != s.suite.rootKey() {
		t.Fatalf("codemodify.net: level %q proven %d, %d apps, registry %s root %s; places %+v", suite.Level, suite.Proven, len(suite.Apps), suite.RegistryURL, suite.Root, suite.Places)
	}
	if evil.Level != "green" || len(evil.Apps) != 1 {
		t.Fatalf("evil.example: level %q, %d apps", evil.Level, len(evil.Apps))
	}
	if other.Level != "" || len(other.Apps) != 0 || !strings.Contains(strings.Join(catalog.Warnings, "\n"), "other.example/lost: left out") {
		t.Fatalf("other.example: level %q, %d apps; warnings %q", other.Level, len(other.Apps), catalog.Warnings)
	}

	// every page, read as a person would
	read := func(at string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(out, filepath.FromSlash(strings.Trim(at, "/")), "index.html"))
		must(t, err)
		return string(data)
	}
	viewer := read("/codemodify.net/viewer/")
	for _, want := range []string{"App viewer", "libmpv", "Linux: apt libmpv2, pacman mpv", `href="/codemodify.net/engine/"`, "Linux: App Katalog installs it with this app",
		"appkatalog install codemodify.net/viewer", "Screen 1", `<img src="/store/media/`, `href="#shot-1"`, `id="shot-1"`} {
		if !strings.Contains(viewer, want) {
			t.Errorf("the viewer's page has no %q", want)
		}
	}
	publisherPage := read("/codemodify.net/")
	reg := regexp.MustCompile(`<code id="reg">([^<]*)</code>`).FindStringSubmatch(publisherPage)
	root := regexp.MustCompile(`<code id="root">([^<]*)</code>`).FindStringSubmatch(publisherPage)
	if reg == nil || root == nil || !strings.Contains(publisherPage, "Gold") || !strings.Contains(publisherPage, "github.com/codemodify") {
		t.Fatalf("the publisher's page: no registry box, root or level:\n%s", publisherPage)
	}
	if !strings.Contains(read("/publishers/"), `href="/codemodify.net/"`) || !strings.Contains(read("/"), "curl -fsSL https://appkatalog.net/appkatalog.sh | sh") ||
		!strings.Contains(publisherPage, `id="add"`) || !strings.Contains(publisherPage, "Runtimes this publisher provides") {
		t.Error("the publishers' page, the home page or the publisher's page misses a publisher link, the install line, the Add dialog or the runtimes note")
	}
	// runtimes are in no grid: the engine has its page, linked from the apps needing it
	if strings.Contains(read("/apps/"), `href="/codemodify.net/engine/"`) {
		t.Error("a runtime in the apps' grid")
	}
	search, err := os.ReadFile(filepath.Join(out, "store", "search.json"))
	must(t, err)
	if strings.Contains(string(search), "<script") || !strings.Contains(string(search), `\u003cscript\u003e`) {
		t.Errorf("the search index: hostile text not escaped: %s", search)
	}

	// the hostile publisher's text: escaped, its markup and links gone
	trap := read("/evil.example/trap/")
	for _, page := range []string{trap, read("/evil.example/"), read("/apps/"), read("/")} {
		if n := strings.Count(page, "<script"); n != 1 {
			t.Errorf("%d script elements, only the site's own wanted", n)
		}
		for _, bad := range []string{"<img src=x", "onerror=alert(1)>", "javascript:", "<iframe", "tracker.example", `"onmouseover`} {
			if strings.Contains(page, bad) {
				t.Errorf("a page carries %q", bad)
			}
		}
	}
	if !strings.Contains(trap, "&lt;script&gt;alert(&#34;title&#34;)&lt;/script&gt;") {
		t.Error("the hostile title is not shown as text")
	}

	// every link and picture on every page is in the site
	link := regexp.MustCompile(`(?:href|src)="(/[^"#]*)`)
	pages := 0
	must(t, filepath.Walk(out, func(file string, info os.FileInfo, err error) error {
		if err != nil || !strings.HasSuffix(file, ".html") {
			return err
		}
		pages++
		data, _ := os.ReadFile(file)
		for _, match := range link.FindAllStringSubmatch(string(data), -1) {
			target := filepath.Join(out, filepath.FromSlash(html.UnescapeString(match[1])))
			if strings.HasSuffix(match[1], "/") {
				target = filepath.Join(target, "index.html")
			}
			if _, err := os.Stat(target); err != nil {
				t.Errorf("%s links %s: not in the site", strings.TrimPrefix(file, out), match[1])
			}
		}
		return nil
	}))
	if pages != 4+2+3+4 { // home, publishers, apps, categories; Utilities, Other; three publishers; four apps' pages (the runtime's too)
		t.Errorf("%d pages", pages)
	}

	// the copy flow: what the page gives is what App Katalog adds, and its apps show
	d := newDaemon(t, nil)
	added, err := d.s.AddRegistry(background, akapi.AddRegistryRequest{URL: html.UnescapeString(reg[1]), Key: html.UnescapeString(root[1])})
	must(t, err)
	if added.ID != "codemodify.net" {
		t.Fatalf("added %+v", added)
	}
	waitRegistry(t, d, "codemodify.net", func(r akapi.Registry) bool { return r.Apps == 3 }) // hello, viewer, engine

	// a folder of other files is never written over; a site made before is replaced
	foreign := t.TempDir()
	must(t, os.WriteFile(filepath.Join(foreign, "keep.txt"), []byte("x"), 0o644))
	if err := site.Write(foreign, catalog); err == nil {
		t.Fatal("wrote over a folder of other files")
	}
	must(t, site.Write(out, catalog))
}
