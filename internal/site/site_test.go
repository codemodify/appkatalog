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
