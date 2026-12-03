package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/codemodify/appkatalog/akapi"
	"github.com/codemodify/appkatalog/internal/format"
	"github.com/codemodify/appkatalog/internal/service"
	"github.com/codemodify/appkatalog/internal/syslib"
)

// runtimeLink is where the fixture runtime's link goes below a home.
func runtimeLink(home string) string {
	return filepath.Join(home, ".local", "lib", "desktop-web", "cef", "6")
}

// linkedVersion is the runtime version the link shows, "" when none.
func linkedVersion(t *testing.T, home string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(runtimeLink(home), "runtime.txt"))
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(strings.TrimSpace(string(data)), "cef ")
}

func rowOf(t *testing.T, d *daemon, id string) akapi.Row {
	t.Helper()
	details, err := d.s.App(background, id)
	must(t, err)
	return details.Row
}

func needsCEF(versions string) map[string]any {
	return map[string]any{"linux/amd64": []any{map[string]any{"app": "example.com/cef", "versions": versions}}}
}

// Spec 2.5: a runtime installed with the first app needing it, shared by
// the next, shown at its link, updated only within every app's range,
// removed with the last app needing it, never removed under one.
func TestRuntimeSharedByApps(t *testing.T) {
	w := newWorld(t)
	w.publish(w.release(app{name: "cef", version: "1.0", seq: 1, runtime: "desktop-web/cef/6"}),
		w.release(app{name: "fatone", version: "1.0", seq: 1, requires: needsCEF(">=1.0")}),
		w.release(app{name: "fattwo", version: "1.0", seq: 1, requires: needsCEF(">=1.0 <2")}),
		w.release(app{name: "plain", version: "1.0", seq: 1}))
	d := newDaemon(t, nil)
	d.join(w, true)

	// never an app of the list, searched for or not (the owner, 2026-12-03): an app's details
	// and App Katalog's About show it
	var err error
	for _, words := range []string{"", "cef"} {
		var rows []akapi.Row
		rows, err = d.s.Catalogue(background, akapi.Filter{Words: words})
		must(t, err)
		if slices.ContainsFunc(rows, func(row akapi.Row) bool { return row.ID == "example.com/cef" }) {
			t.Fatalf("a runtime is in the list (words %q)", words)
		}
	}
	if row := rowOf(t, d, "example.com/fatone"); len(row.Requires) != 1 || row.Requires[0] != "App cef 1.0 or later" {
		t.Fatalf("fatone's row says it needs %q", row.Requires)
	}

	// the first app brings it
	job := d.install(akapi.InstallRequest{ID: "example.com/fatone"})
	done(t, job)
	if !slices.ContainsFunc(job.Notes, func(note string) bool { return strings.Contains(note, "installing example.com/cef 1.0 first") }) {
		t.Fatalf("the install's notes say nothing of the runtime: %q", job.Notes)
	}
	if got := linkedVersion(t, d.home); got != "1.0" {
		t.Fatalf("the link shows %q, want 1.0", got)
	}
	if target, _ := os.Readlink(runtimeLink(d.home)); target != d.layout.Version("example.com/cef", "1.0") {
		t.Fatalf("the link points at %q", target)
	}
	row := rowOf(t, d, "example.com/cef")
	if !row.Runtime || row.Command != "" || len(row.UIs) != 0 || !slices.Equal(row.NeededBy, []string{"App fatone"}) {
		t.Fatalf("the runtime's row: runtime %v, command %q, UIs %v, needed by %q", row.Runtime, row.Command, row.UIs, row.NeededBy)
	}
	if rows, _ := d.s.Catalogue(background, akapi.Filter{Installed: true}); slices.ContainsFunc(rows, func(row akapi.Row) bool { return row.ID == "example.com/cef" }) {
		t.Fatal("the runtime installed is in the list")
	}
	if self, err := d.s.Self(background); err != nil || len(self.Runtimes) != 1 || self.Runtimes[0].ID != "example.com/cef" || self.Runtimes[0].Version != "1.0" {
		t.Fatalf("About's runtimes: %+v, %v", self.Runtimes, err)
	}

	// the second shares it: no second install
	before, _ := d.s.Jobs(background)
	done(t, d.install(akapi.InstallRequest{ID: "example.com/fattwo"}))
	after, _ := d.s.Jobs(background)
	if len(after) != len(before)+1 {
		t.Fatalf("installing the second app ran %d jobs, want 1 (the runtime shared)", len(after)-len(before))
	}
	if row := rowOf(t, d, "example.com/cef"); !slices.Equal(row.NeededBy, []string{"App fatone", "App fattwo"}) {
		t.Fatalf("needed by %q", row.NeededBy)
	}

	// never removed under an app
	_, err = d.s.Remove(background, akapi.RemoveRequest{ID: "example.com/cef"})
	if err == nil || !strings.Contains(err.Error(), "needed by App fatone, App fattwo") {
		t.Fatalf("removing a needed runtime: %v", err)
	}

	// a newer runtime fattwo's range forbids: no update offered
	w.publish(w.release(app{name: "cef", version: "2.0", seq: 2, runtime: "desktop-web/cef/6"}))
	_, err = d.s.Refresh(background, "")
	must(t, err)
	if row := rowOf(t, d, "example.com/cef"); row.Update || row.Latest != "1.0" {
		t.Fatalf("the runtime offers %q (update %v) while fattwo needs it below 2", row.Latest, row.Update)
	}
	refusedWith(t, d.install(akapi.InstallRequest{ID: "example.com/cef", Version: "2.0"}), "earlier than 2")

	// one app gone: the runtime stays for the other, and may move on
	done(t, d.wait(d.s.Remove(background, akapi.RemoveRequest{ID: "example.com/fattwo"})))
	if _, err := os.Stat(d.layout.App("example.com/cef")); err != nil {
		t.Fatal("the runtime went while fatone needs it")
	}
	if row := rowOf(t, d, "example.com/cef"); !row.Update || row.Latest != "2.0" {
		t.Fatalf("no update to 2.0 once nothing forbids it: %+v", row)
	}
	jobs, err := d.s.Update(background, akapi.UpdateRequest{IDs: []string{"example.com/cef"}})
	must(t, err)
	for _, each := range jobs {
		done(t, d.wait(each, nil))
	}
	if got := linkedVersion(t, d.home); got != "2.0" {
		t.Fatalf("after the update the link shows %q, want 2.0", got)
	}

	// an app's version whose need the runtime does not meet: refused
	_, err = d.s.SetActive(background, akapi.SetActiveRequest{ID: "example.com/cef", Version: "1.0"})
	must(t, err) // fatone takes any version from 1.0
	if got := linkedVersion(t, d.home); got != "1.0" {
		t.Fatalf("switched back, the link shows %q", got)
	}

	// the last app gone: the runtime too, its link and the folders made for it
	job = d.wait(d.s.Remove(background, akapi.RemoveRequest{ID: "example.com/fatone"}))
	done(t, job)
	if !slices.ContainsFunc(job.Notes, func(note string) bool { return strings.Contains(note, "removed example.com/cef") }) {
		t.Fatalf("the removal's notes say nothing of the runtime: %q", job.Notes)
	}
	if _, err := os.Stat(d.layout.App("example.com/cef")); err == nil {
		t.Fatal("the runtime stayed after the last app needing it")
	}
	if _, err := os.Lstat(filepath.Join(d.home, ".local", "lib", "desktop-web")); err == nil {
		t.Fatal("the runtime's link or its folders stayed")
	}
	done(t, d.install(akapi.InstallRequest{ID: "example.com/plain"}))
	if _, err := os.Stat(d.layout.App("example.com/cef")); err == nil {
		t.Fatal("an app needing nothing brought the runtime")
	}
}

// A runtime the person installed stays when the apps go; one App
// Katalog's own UI needs is installed by EnsureEdition and goes only with
// App Katalog; nothing not App Katalog's at the link is ever replaced.
func TestRuntimeOwnersAndEdition(t *testing.T) {
	w := newWorld(t)
	w.publish(w.release(app{name: "cef", version: "1.0", seq: 1, runtime: "desktop-web/cef/6"}),
		w.release(app{name: "fatone", version: "1.0", seq: 1, requires: needsCEF(">=1.0")}))

	// the person's own
	d := newDaemon(t, nil)
	d.join(w, true)
	done(t, d.install(akapi.InstallRequest{ID: "example.com/cef"}))
	done(t, d.install(akapi.InstallRequest{ID: "example.com/fatone"}))
	done(t, d.wait(d.s.Remove(background, akapi.RemoveRequest{ID: "example.com/fatone"})))
	if got := linkedVersion(t, d.home); got != "1.0" {
		t.Fatal("a runtime the person installed went with the app")
	}

	// App Katalog's own need
	needs, err := service.ParseNeeds("example.com/cef@>=1.0")
	must(t, err)
	e := newDaemonWith(t, nil, func(options *service.Options) { options.EditionNeeds = needs })
	e.join(w, true)
	jobs, err := e.s.EnsureEdition(background)
	must(t, err)
	if len(jobs) != 1 {
		t.Fatalf("EnsureEdition started %d jobs, want 1", len(jobs))
	}
	done(t, e.wait(jobs[0], nil))
	if again, _ := e.s.EnsureEdition(background); len(again) != 0 {
		t.Fatalf("EnsureEdition again started %d jobs", len(again))
	}
	if row := rowOf(t, e, "example.com/cef"); !slices.Equal(row.NeededBy, []string{"App Katalog"}) {
		t.Fatalf("needed by %q, want App Katalog", row.NeededBy)
	}
	done(t, e.install(akapi.InstallRequest{ID: "example.com/fatone"}))
	done(t, e.wait(e.s.Remove(background, akapi.RemoveRequest{ID: "example.com/fatone"})))
	if got := linkedVersion(t, e.home); got != "1.0" {
		t.Fatal("the runtime App Katalog's UI needs went with the app")
	}
	if _, err := e.s.Remove(background, akapi.RemoveRequest{ID: "example.com/cef"}); err == nil || !strings.Contains(err.Error(), "App Katalog's desktop UI") {
		t.Fatalf("removing the runtime App Katalog needs: %v", err)
	}
	done(t, e.wait(e.s.Remove(background, akapi.RemoveRequest{ID: "example.com/cef", Leaving: true})))
	if _, err := os.Lstat(runtimeLink(e.home)); err == nil {
		t.Fatal("the link stayed after appkatalog uninstall's removal")
	}

	// something of the person's at the link's place
	f := newDaemon(t, nil)
	f.join(w, true)
	must(t, os.MkdirAll(runtimeLink(f.home), 0o755))
	must(t, os.WriteFile(filepath.Join(runtimeLink(f.home), "mine"), []byte("x"), 0o644))
	refusedWith(t, f.install(akapi.InstallRequest{ID: "example.com/fatone"}), "not App Katalog's")
	if _, err := os.Stat(filepath.Join(runtimeLink(f.home), "mine")); err != nil {
		t.Fatal("the person's folder at the link's place was touched")
	}
	if _, err := os.Stat(f.layout.App("example.com/fatone")); err == nil {
		t.Fatal("the app was installed without its runtime")
	}
}

// The format: a runtime runs nothing, an app needs others only, ranges.
func TestRuntimeFormat(t *testing.T) {
	r, err := format.ParseRange(">=156.0.28 <200")
	must(t, err)
	for version, want := range map[string]bool{"156.0.28": true, "156.0.28.1": true, "156.1": true, "157": true, "156.0.27": false, "200": false, "199.9": true} {
		if r.Allows(version) != want {
			t.Errorf("%s in %s: %v", version, r.String(), !want)
		}
	}
	for _, bad := range []string{">=", "156", ">= 1", ">=1 <2 <3", "~1.0", ">=a..b"} {
		if _, err := format.ParseRange(bad); err == nil {
			t.Errorf("%q read as a range", bad)
		}
	}
	for _, bad := range []string{"", "a/b/c/d/e", "../x", "x/..", "X", "a//b", "/a", ".", "a/./b"} {
		if format.CheckLink("link", bad) == nil {
			t.Errorf("link %q accepted", bad)
		}
	}
	must(t, format.CheckLink("link", "desktop-web/cef/6"))
}

// A runtime's system libraries (the CEF runtime's: nss, gbm...) missing:
// the app needing it is refused with the command that installs them, and
// installs once they are there (Retry).
func TestRuntimeSystemLibraries(t *testing.T) {
	w := newWorld(t)
	nss := map[string]any{"name": "libnss3", "file": "libnss3.so", "packages": map[string]string{"apt": "libnss3", "dnf": "nss", "pacman": "nss"}}
	w.publish(w.release(app{name: "cef", version: "1.0", seq: 1, runtime: "desktop-web/cef/6", libraries: map[string]any{"linux": []any{nss}}}),
		w.release(app{name: "fatone", version: "1.0", seq: 1, requires: needsCEF(">=1.0")}))
	folder := t.TempDir()
	d := newDaemonWith(t, nil, func(options *service.Options) {
		options.Libraries = func() syslib.System {
			return syslib.System{GOOS: "linux", Folders: []string{folder}, Managers: []string{"apt"}}
		}
	})
	d.join(w, true)
	refusedWith(t, d.install(akapi.InstallRequest{ID: "example.com/fatone"}), "sudo apt install libnss3")
	if _, err := os.Stat(d.layout.App("example.com/fatone")); err == nil {
		t.Fatal("the app was installed without its runtime's libraries")
	}
	must(t, os.WriteFile(filepath.Join(folder, "libnss3.so"), []byte("nss"), 0o644))
	done(t, d.install(akapi.InstallRequest{ID: "example.com/fatone"}))
	if got := linkedVersion(t, d.home); got != "1.0" {
		t.Fatalf("the link shows %q after the libraries came", got)
	}
}
