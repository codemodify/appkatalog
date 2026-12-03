package e2e

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/codemodify/appkatalog/akapi"
	"github.com/codemodify/appkatalog/internal/format"
	"github.com/codemodify/appkatalog/internal/pack"
	"github.com/codemodify/appkatalog/internal/registry"
	"github.com/codemodify/appkatalog/internal/service"
	"github.com/codemodify/appkatalog/internal/store"
)

// suiteDirectory is a directory (appkatalog.net's) and a registry it may
// list (codemodify.net's, publishing hello), with the proof file of
// codemodify.net naming its registry (spec 2.4).
func suiteDirectory(t *testing.T) (directory, suite *world, proof []byte) {
	directory = newWorldWith(t, "codemodify.net", "appkatalog.net") // the directory lists and hosts; it publishes nothing
	directory.build()
	suite = newWorldWith(t, "codemodify.net", "codemodify.net")
	suite.publish(suite.release(app{name: "hello", version: "1.0", seq: 1}))
	file := filepath.Join(t.TempDir(), "appkatalog.json")
	must(t, os.WriteFile(file, suite.proof, 0o644))
	must(t, pack.ProofAddRegistry(suite.reg, file))
	proof, err := os.ReadFile(file)
	must(t, err)
	return directory, suite, proof
}

// TestDirectoryListing: a registry is listed only when its domain's proof
// file names it with the root key it is signed under (keys and domain).
func TestDirectoryListing(t *testing.T) {
	directory, suite, proof := suiteDirectory(t)
	if _, err := pack.ListRegistry(background, directory.reg, suite.url, pack.ListOptions{Proof: suite.proof}); err == nil || !strings.Contains(err.Error(), "names no registry") {
		t.Fatalf("a proof file naming no registry: %v", err)
	}
	other := newWorldWith(t, "codemodify.net", "codemodify.net") // another root, the same domain
	otherFile := filepath.Join(t.TempDir(), "appkatalog.json")
	must(t, os.WriteFile(otherFile, other.proof, 0o644))
	must(t, pack.ProofAddRegistry(other.reg, otherFile))
	otherProof, _ := os.ReadFile(otherFile)
	if _, err := pack.ListRegistry(background, directory.reg, suite.url, pack.ListOptions{Proof: otherProof}); err == nil || !strings.Contains(err.Error(), "root key") {
		t.Fatalf("a proof file naming another root: %v", err)
	}
	// read from a staged copy (From), it is listed at the URL the proof names, never another
	if _, err := pack.ListRegistry(background, directory.reg, "file:///elsewhere/", pack.ListOptions{From: suite.url, Proof: proof}); err == nil || !strings.Contains(err.Error(), "names it at") {
		t.Fatalf("listed at a URL its proof file does not name: %v", err)
	}
	entry, err := pack.ListRegistry(background, directory.reg, suite.url, pack.ListOptions{Proof: proof, From: suite.url})
	must(t, err)
	if entry.ID != "codemodify.net" || entry.Root != suite.rootKey() || entry.URL != suite.url {
		t.Fatalf("the entry: %+v", entry)
	}
	directory.build()
	data, err := os.ReadFile(filepath.Join(directory.reg, pack.IndexFile))
	must(t, err)
	verified, err := registry.VerifyIndex(data, registry.Expect{Root: directory.root.Public()})
	must(t, err)
	if len(verified.Body.Directory) != 1 || verified.Body.Directory[0].ID != "codemodify.net" {
		t.Fatalf("the signed index's directory: %+v", verified.Body.Directory)
	}
	must(t, pack.UnlistRegistry(directory.reg, "codemodify.net"))
	directory.build()
	data, _ = os.ReadFile(filepath.Join(directory.reg, pack.IndexFile))
	if verified, _ := registry.VerifyIndex(data, registry.Expect{Root: directory.root.Public()}); len(verified.Body.Directory) != 0 {
		t.Fatalf("unlisted, still in the index: %+v", verified.Body.Directory)
	}
}

// TestDirectoryFollowed: a daemon following appkatalog.net's directory
// adds codemodify.net's registry as it is listed, finds and installs its
// app, drops it when the directory does, and never adds back one the user
// removed.
func TestDirectoryFollowed(t *testing.T) {
	directory, suite, proof := suiteDirectory(t)
	_, err := pack.ListRegistry(background, directory.reg, suite.url, pack.ListOptions{Proof: proof})
	must(t, err)
	directory.build()

	d := newDaemon(t, nil)
	_, err = d.s.AddRegistry(background, akapi.AddRegistryRequest{URL: directory.url, Key: directory.rootKey(), Follow: true})
	must(t, err)
	listed := waitRegistry(t, d, "codemodify.net", func(r akapi.Registry) bool { return r.Apps == 1 })
	if listed.Via != "appkatalog.net" || listed.Root != suite.rootKey() {
		t.Fatalf("the listed registry: %+v", listed)
	}
	done(t, d.install(akapi.InstallRequest{ID: "codemodify.net/hello"}))

	// the directory drops it: so does the daemon (the app installed stays)
	must(t, pack.UnlistRegistry(directory.reg, "codemodify.net"))
	directory.now = directory.now.Add(time.Minute)
	directory.build()
	_, err = d.s.Refresh(background, "appkatalog.net")
	must(t, err)
	if registryOf(d, "codemodify.net") != nil {
		t.Fatal("unlisted by the directory, the registry stays")
	}

	// listed again: added again; removed by the user: not added back
	_, err = pack.ListRegistry(background, directory.reg, suite.url, pack.ListOptions{Proof: proof})
	must(t, err)
	directory.now = directory.now.Add(time.Minute)
	directory.build()
	_, err = d.s.Refresh(background, "appkatalog.net")
	must(t, err)
	waitRegistry(t, d, "codemodify.net", func(akapi.Registry) bool { return true })
	_, err = d.s.RemoveRegistry(background, "codemodify.net")
	must(t, err)
	_, err = d.s.Refresh(background, "appkatalog.net")
	must(t, err)
	if registryOf(d, "codemodify.net") != nil {
		t.Fatal("removed by the user, the directory added it back")
	}
}

// TestDirectoryDefault: the plain edition's own registry (baked in) is
// added at the first refresh with its directory followed, so a fresh
// App Katalog finds a listed registry's app with nothing added by hand.
func TestDirectoryDefault(t *testing.T) {
	directory, suite, proof := suiteDirectory(t)
	_, err := pack.ListRegistry(background, directory.reg, suite.url, pack.ListOptions{Proof: proof})
	must(t, err)
	directory.build()
	d := newDaemonWith(t, nil, func(options *service.Options) {
		options.Default = service.DefaultRegistry{URL: directory.url, Root: directory.rootKey()}
	})
	ctx, cancel := context.WithCancel(background)
	stopped := make(chan struct{})
	go func() { d.s.RefreshLoop(ctx); close(stopped) }()
	defer func() { cancel(); <-stopped }()
	waitRegistry(t, d, "codemodify.net", func(r akapi.Registry) bool { return r.Apps == 1 })
	if own := registryOf(d, "appkatalog.net"); own == nil || !own.Follow {
		t.Fatalf("the edition's registry: %+v", own)
	}
	rows, err := d.s.Catalogue(background, akapi.Filter{Words: "hello"})
	must(t, err)
	if len(rows) != 1 || rows[0].ID != "codemodify.net/hello" {
		t.Fatalf("the merged search for hello: %+v", rows)
	}
	// the built-in registry (the owner, 2026-12-03: the platform, not a publisher): marked, kept
	if own := registryOf(d, "appkatalog.net"); own == nil || !own.BuiltIn {
		t.Fatalf("the edition's registry is not marked built in: %+v", own)
	}
	if other := registryOf(d, "codemodify.net"); other == nil || other.BuiltIn {
		t.Fatalf("a listed registry marked built in: %+v", other)
	}
	if _, err := d.s.RemoveRegistry(background, "appkatalog.net"); err == nil {
		t.Fatal("the built-in registry was removed")
	}
	if _, err := d.s.EnableRegistry(background, akapi.EnableRequest{ID: "appkatalog.net", Enabled: false}); err == nil {
		t.Fatal("the built-in registry was turned off")
	}
	if _, err := d.s.MoveRegistry(background, akapi.MoveRequest{ID: "appkatalog.net", Position: 1}); err == nil {
		t.Fatal("the built-in registry was moved")
	}
}

// TestSelfNotListed: App Katalog's own app is never in its list (the owner,
// 2026-12-03), searched for, installed or not; Self says its version.
func TestSelfNotListed(t *testing.T) {
	w := newWorld(t)
	w.publish(w.release(app{name: "katalog", version: "2026.12.02", seq: 1}), w.release(app{name: "plain", version: "1.0", seq: 1}))
	d := newDaemonWith(t, nil, func(options *service.Options) {
		options.SelfApp = "example.com/katalog"
		options.Version = "2026.12.01"
	})
	d.join(w, true)
	for _, words := range []string{"", "katalog"} {
		rows, err := d.s.Catalogue(background, akapi.Filter{Words: words})
		must(t, err)
		if slices.ContainsFunc(rows, func(row akapi.Row) bool { return row.ID == "example.com/katalog" }) {
			t.Fatalf("App Katalog is in its own list (words %q): %+v", words, rows)
		}
	}
	self, err := d.s.Self(background)
	must(t, err)
	if self.Version != "2026.12.01" || self.Latest != "2026.12.02" || !self.Update {
		t.Fatalf("Self: %+v", self)
	}
	if state := d.s.CatalogueState(); state.Updates != 0 {
		t.Fatalf("App Katalog's update counted among the apps': %d", state.Updates)
	}
}

// TestDirectorySubmit: appkatalog-packager registry submit's request to a
// store lists the registry once its keys and domain check out, and the
// store signs it into its index.
func TestDirectorySubmit(t *testing.T) {
	directory, suite, proof := suiteDirectory(t)
	service, err := store.New(background, store.Config{Folder: directory.reg, State: filepath.Join(directory.dir, "store"),
		IndexKey: directory.index, ApprovalKey: directory.approval, Proofs: map[string][]byte{"codemodify.net": proof}})
	must(t, err)
	t.Cleanup(func() { service.Close(background) })
	handler, err := service.Handler(store.ServerConfig{Listen: "127.0.0.1:443", Hosts: []string{"appkatalog.net"}, TLS: true})
	must(t, err)
	submit := func(url string) *httptest.ResponseRecorder {
		body, _ := json.Marshal(pack.StoreDirectoryRequest{URL: url})
		request := httptest.NewRequest(http.MethodPost, "https://appkatalog.net"+pack.StoreDirectory, strings.NewReader(string(body)))
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		return response
	}
	if response := submit(directory.url); response.Code == http.StatusOK {
		t.Fatalf("the directory listed itself: %s", response.Body)
	}
	response := submit(suite.url)
	if response.Code != http.StatusOK {
		t.Fatalf("submit: %d %s", response.Code, response.Body)
	}
	var entry format.DirectoryEntry
	must(t, json.Unmarshal(response.Body.Bytes(), &entry))
	data, err := os.ReadFile(filepath.Join(directory.reg, pack.IndexFile))
	must(t, err)
	verified, err := registry.VerifyIndex(data, registry.Expect{Root: directory.root.Public()})
	must(t, err)
	if len(verified.Body.Directory) != 1 || verified.Body.Directory[0].Root != suite.rootKey() || entry.ID != "codemodify.net" {
		t.Fatalf("the store's index after the submission: %+v (answered %+v)", verified.Body.Directory, entry)
	}
}

func registryOf(d *daemon, id string) *akapi.Registry {
	rows, _ := d.s.Registries(background)
	for _, row := range rows {
		if row.ID == id {
			return &row
		}
	}
	return nil
}

func waitRegistry(t *testing.T, d *daemon, id string, ready func(akapi.Registry) bool) akapi.Registry {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		if row := registryOf(d, id); row != nil && ready(*row) {
			return *row
		}
		time.Sleep(50 * time.Millisecond)
	}
	rows, _ := d.s.Registries(background)
	t.Fatalf("no registry %s ready in 30 s: %+v", id, rows)
	return akapi.Registry{}
}

// TestAddRegistryTwice: the same registry under the same root added again
// (the edition's default and an install script at once) is no error; under
// another root it is refused.
func TestAddRegistryTwice(t *testing.T) {
	w := newWorld(t)
	w.build()
	d := newDaemon(t, nil)
	_, err := d.s.AddRegistry(background, akapi.AddRegistryRequest{URL: w.url, Key: w.rootKey()})
	must(t, err)
	again, err := d.s.AddRegistry(background, akapi.AddRegistryRequest{URL: w.url, Key: w.rootKey(), Follow: true})
	must(t, err)
	if !again.Follow {
		t.Fatalf("added again with follow: %+v", again)
	}
	other := newWorld(t)
	if _, err := d.s.AddRegistry(background, akapi.AddRegistryRequest{URL: w.url, Key: other.rootKey()}); err == nil {
		t.Fatal("the same URL under another root key was accepted")
	}
}

// TestDirectoryFollowedOnAddAgain: an install script adds the edition's
// registry without following it, then the daemon's default adds it again,
// followed: its directory is followed at once, and a search and an install
// right after (the listed registry's first read still on its way) find the
// listed registry's app.
func TestDirectoryFollowedOnAddAgain(t *testing.T) {
	directory, suite, proof := suiteDirectory(t)
	_, err := pack.ListRegistry(background, directory.reg, suite.url, pack.ListOptions{Proof: proof})
	must(t, err)
	directory.build()
	d := newDaemon(t, nil)
	_, err = d.s.AddRegistry(background, akapi.AddRegistryRequest{URL: directory.url, Key: directory.rootKey()})
	must(t, err)
	if registryOf(d, "codemodify.net") != nil {
		t.Fatal("a directory not followed added its registry")
	}
	_, err = d.s.AddRegistry(background, akapi.AddRegistryRequest{URL: directory.url, Key: directory.rootKey(), Follow: true})
	must(t, err)
	if listed := registryOf(d, "codemodify.net"); listed == nil || listed.Via != "appkatalog.net" {
		t.Fatalf("followed on adding again, the directory's registry: %+v", listed)
	}
	rows, err := d.s.Catalogue(background, akapi.Filter{Words: "hello"})
	must(t, err)
	if len(rows) != 1 || rows[0].ID != "codemodify.net/hello" {
		t.Fatalf("the search right after: %+v", rows)
	}
	done(t, d.install(akapi.InstallRequest{ID: "codemodify.net/hello"}))
}
