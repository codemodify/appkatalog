package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/codemodify/appkatalog/akapi"
	"github.com/codemodify/appkatalog/internal/desktop"
	"github.com/codemodify/appkatalog/internal/format"
	"github.com/codemodify/appkatalog/internal/launch"
	"github.com/codemodify/appkatalog/internal/pack"
	"github.com/codemodify/appkatalog/internal/registry"
	"github.com/codemodify/appkatalog/internal/service"
	"github.com/codemodify/appkatalog/internal/sign"
	icns "goframework.io/codecs-image-icns"
	ico "goframework.io/codecs-image-ico"
)

// brandFolder makes a brand folder for the world's registry, locked,
// users adding none, approved installs only; serial and the config signed.
func brandFolder(t *testing.T, w *world, key sign.Secret, serial int64, configURL string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "brand")
	must(t, pack.BrandInit(dir, "acme-apps", format.Text{"en": "ACME Apps"}, key.Public()))
	var brand map[string]any
	data, _ := os.ReadFile(filepath.Join(dir, pack.BrandFile))
	must(t, json.Unmarshal(data, &brand))
	brand["powered_by"], brand["config_url"], brand["logo"] = false, configURL, "logo.svg"
	brand["colours"] = map[string]string{"accent": "#1d5fbf", "accent_dark": "#6aa1f0"}
	data, _ = json.Marshal(brand)
	must(t, os.WriteFile(filepath.Join(dir, pack.BrandFile), data, 0o644))
	must(t, os.WriteFile(filepath.Join(dir, "logo.svg"), []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"><rect width="10" height="10" fill="#1d5fbf"/></svg>`), 0o644))
	root := w.root.Public()
	config := map[string]any{"serial": serial, "issued": w.now.Format(time.RFC3339), "user_registries": false,
		"registries": []any{map[string]any{"id": w.registryID, "url": w.url, "root": map[string]string{"id": root.ID, "public": sign.FormatPublic(root.Key)}, "locked": true}},
		"policy":     map[string]any{"install": "approved", "key_change": "refuse", "max_unpacked": "1GB"}}
	data, _ = json.Marshal(config)
	must(t, os.WriteFile(filepath.Join(dir, pack.BrandConfigFile), data, 0o644))
	_, err := pack.BrandSignConfig(dir, key)
	must(t, err)
	return dir
}

// TestBrand is a branded edition (spec 8.5): its registry added and
// locked, users adding none, its policy a floor under the user's
// settings, what the UIs show; a newer config fetched from its
// config_url; and the edition built
// with the brand baked in.
func TestBrand(t *testing.T) {
	w := newWorld(t)
	w.publish(w.release(app{name: "hello", version: "1.0", seq: 1}))
	key, _ := sign.Generate()
	configFile := filepath.Join(t.TempDir(), "brand-config.json")
	configURL, err := registry.FileURL(configFile)
	must(t, err)
	configURL = strings.TrimSuffix(configURL, "/")
	dir := brandFolder(t, w, key, 1, configURL)
	var brand format.Brand
	data, _ := os.ReadFile(filepath.Join(dir, pack.BrandFile))
	must(t, json.Unmarshal(data, &brand))
	var doc format.SignedDoc
	data, _ = os.ReadFile(filepath.Join(dir, pack.BrandSignedFile))
	must(t, json.Unmarshal(data, &doc))
	brand.Config = &doc

	home := t.TempDir()
	s, err := service.New(service.Options{Layout: launch.Layout{Root: filepath.Join(home, ".appkatalog")}, Home: home, Shim: writeShim(t),
		HTTP: noNetwork, Downloads: noNetwork, GOOS: "linux", GOARCH: "amd64", OSVersion: func() string { return "6.12.1" },
		Desktop: desktop.ForHome(home), Brand: &brand, BrandLogo: true})
	must(t, err)
	t.Cleanup(s.Close)
	ctx, cancel := context.WithCancel(background)
	t.Cleanup(cancel)
	go s.RefreshLoop(ctx)
	waitFor(t, "the brand's registry added", func() bool {
		registries, _ := s.Registries(background)
		return len(registries) == 1 && registries[0].ID == w.registryID
	})
	info, err := s.Brand(background)
	if err != nil || info.Name != "ACME Apps" || info.PoweredBy || info.Accent != "#1d5fbf" || !info.Logo || info.UserRegistries || strings.Join(info.Locked, ",") != w.registryID {
		t.Fatalf("the brand: %+v %v", info, err)
	}
	if _, err := s.RemoveRegistry(background, w.registryID); err == nil {
		t.Fatal("a locked registry removed")
	}
	if _, err := s.EnableRegistry(background, akapi.EnableRequest{ID: w.registryID, Enabled: false}); err == nil {
		t.Fatal("a locked registry turned off")
	}
	if _, err := s.AddRegistry(background, akapi.AddRegistryRequest{URL: "https://other.example/registry/"}); err == nil || !strings.Contains(err.Error(), "only its own registries") {
		t.Fatalf("a user's registry added: %v", err)
	}
	settings, _ := s.Settings(background)
	settings.Install, settings.KeyChange, settings.MaxUnpackedMB = "signed", "ask", 50000
	settings, err = s.SetSettings(background, settings)
	if err != nil || settings.Install != "approved" || settings.KeyChange != "refuse" || settings.MaxUnpackedMB != 1000 {
		t.Fatalf("the brand's policy as a floor: %+v %v", settings, err)
	}

	// a newer config at config_url: users may add registries now
	brand2 := brandFolder(t, w, key, 2, configURL)
	config2, _ := os.ReadFile(filepath.Join(brand2, pack.BrandConfigFile))
	config2 = bytes.Replace(config2, []byte(`"user_registries":false`), []byte(`"user_registries":true`), 1)
	must(t, os.WriteFile(filepath.Join(brand2, pack.BrandConfigFile), config2, 0o644))
	signed2, err := pack.BrandSignConfig(brand2, key)
	must(t, err)
	data, _ = json.Marshal(signed2)
	must(t, os.WriteFile(configFile, data, 0o644))
	cancel()
	ctx2, cancel2 := context.WithCancel(background)
	t.Cleanup(cancel2)
	go s.RefreshLoop(ctx2)
	waitFor(t, "config 2", func() bool { info, _ := s.Brand(background); return info.Serial == 2 && info.UserRegistries })

	// the edition, built with the brand baked in (the daemon alone here)
	if testing.Short() {
		return
	}
	out := t.TempDir()
	source, _ := filepath.Abs("..")
	must(t, pack.BrandBuild(background, pack.BrandBuildOptions{Brand: dir, Source: source, Out: out,
		Programs: []pack.BrandProgram{{Name: "appkatalogd", Package: "./daemon"}}}))
	built, err := os.ReadFile(filepath.Join(out, "appkatalogd"))
	if err != nil || !bytes.Contains(built, []byte("ACME Apps")) || !bytes.Contains(built, []byte(key.ID)) {
		t.Fatalf("the brand baked into the edition's daemon: %v", err)
	}
	for _, icon := range []string{"icons/appkatalog.ico", "icons/appkatalog.icns", "icons/hicolor/256x256/apps/appkatalog.png", "icons/hicolor/16x16/apps/appkatalog.png"} {
		if info, err := os.Stat(filepath.Join(out, icon)); err != nil || info.Size() < 50 {
			t.Fatalf("the edition's icon %s: %v", icon, err)
		}
	}
	icoData, _ := os.ReadFile(filepath.Join(out, "icons/appkatalog.ico"))
	if all, err := ico.DecodeAll(bytes.NewReader(icoData)); err != nil || len(all.Entries) != 7 {
		t.Fatalf("the .ico: %v", err)
	}
	icnsData, _ := os.ReadFile(filepath.Join(out, "icons/appkatalog.icns"))
	if picture, err := icns.Decode(bytes.NewReader(icnsData)); err != nil || picture.Bounds().Dx() < 512 {
		t.Fatalf("the .icns: %v", err)
	}
	if baked, _ := os.ReadFile("../internal/brand/edition/brand.json"); strings.TrimSpace(string(baked)) != "{}" {
		t.Fatal("the build changed the source's own edition")
	}
}
