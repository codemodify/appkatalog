package site

import (
	"strings"
	"testing"
)

// TestReserved: a publisher's page never lands on a name the site keeps
// or the release owns on appkatalog.net (its directory, App Katalog's
// downloads: /registry/, /appkatalog.sh, /appkatalog.ps1, /appkatalog-*).
func TestReserved(t *testing.T) {
	for _, id := range []string{"registry", "publishers", "apps", "store", "appkatalog.sh", "appkatalog.ps1", "APPKATALOG.SH", "appkatalog-linux", "index.html"} {
		if !Reserved(id) {
			t.Errorf("%s is not reserved", id)
		}
	}
	for _, id := range []string{"codemodify.net", "appkatalog.net", "example.com", "apps.example"} {
		if Reserved(id) {
			t.Errorf("%s is reserved", id)
		}
	}
}

// TestInstallers: App Katalog's installers by self-release.sh's names, on
// the downloads site's root, each OS on amd64 and arm64.
func TestInstallers(t *testing.T) {
	list := Installers()
	if len(list) != 12 {
		t.Fatalf("%d installers", len(list))
	}
	for _, each := range list {
		if !strings.HasPrefix(each.File, "appkatalog-") || strings.Contains(each.File, "/") {
			t.Errorf("%s", each.File)
		}
	}
	if list[0].File != "appkatalog-windows-amd64.msi" || list[9].File != "appkatalog-linux-arm64.pkg.tar.zst" {
		t.Errorf("%s, %s", list[0].File, list[9].File)
	}
}

func TestDescribe(t *testing.T) {
	got := describe("**a** <script>x</script> [l](javascript:y) ![p](https://t.example/p.png)")
	for _, bad := range []string{"<script", "javascript:", "t.example"} {
		if strings.Contains(got, bad) {
			t.Errorf("%q in %s", bad, got)
		}
	}
	if !strings.Contains(got, "<strong>a</strong>") {
		t.Error(got)
	}
}

// TestDisplayTitle: App Katalog's own app by its name, a lower-case title
// raised (known run-together names split), any other title as published.
func TestDisplayTitle(t *testing.T) {
	for _, c := range []struct{ id, title, want string }{
		{"appkatalog.net/appkatalog", "appkatalog", "App Katalog"},
		{"codemodify.net/secretvault", "secretvault", "Secret Vault"},
		{"x.example/notes", "quick notes", "Quick Notes"},
		{"x.example/iview", "iView", "iView"},
		{"x.example/chat", "Chat (LAN)", "Chat (LAN)"},
	} {
		if got := DisplayTitle(c.id, c.title, "appkatalog.net/appkatalog"); got != c.want {
			t.Errorf("%s %q: %q, not %q", c.id, c.title, got, c.want)
		}
	}
}

// TestSearchIndex: the search field's index is JSON whose text cannot be
// read as markup.
func TestSearchIndex(t *testing.T) {
	publisher := &Publisher{ID: "evil.example", Name: "<b>x</b>", Path: "/evil.example/"}
	app := &App{ID: "evil.example/a", Name: "a", Title: "<script>alert(1)</script>", Category: "Other", Publisher: publisher, Path: "/evil.example/a/"}
	publisher.Apps = []*App{app}
	data, err := SearchIndex(&Catalog{Publishers: []*Publisher{publisher}, Apps: []*App{app}})
	if err != nil || strings.ContainsAny(string(data), "<>") {
		t.Fatalf("%v: %s", err, data)
	}
}
