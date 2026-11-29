package e2e

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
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
	"github.com/codemodify/appkatalog/internal/syslib"
)

// clock is a daemon's clock a test moves.
type clock struct {
	lock sync.Mutex
	now  time.Time
}

func (thisRef *clock) Now() time.Time {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	return thisRef.now
}

func (thisRef *clock) add(d time.Duration) {
	thisRef.lock.Lock()
	thisRef.now = thisRef.now.Add(d)
	thisRef.lock.Unlock()
}

// noNetwork is an HTTP client that never leaves the machine.
var noNetwork = &http.Client{Transport: roundTripper(func(request *http.Request) (*http.Response, error) {
	return nil, errors.New("no network in tests: " + request.URL.Host)
})}

type roundTripper func(*http.Request) (*http.Response, error)

func (thisRef roundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	return thisRef(request)
}

// daemon is the daemon's core in this process, in a fresh home.
type daemon struct {
	t      testing.TB
	s      *service.Service
	home   string
	layout launch.Layout
	clock  *clock
}

func newDaemon(t testing.TB, client *http.Client) *daemon {
	t.Helper()
	return newDaemonWith(t, client, nil)
}

// newDaemonWith is newDaemon with its options changed first.
func newDaemonWith(t testing.TB, client *http.Client, change func(*service.Options)) *daemon {
	t.Helper()
	home := t.TempDir()
	shim := filepath.Join(t.TempDir(), "appkatalog-shim")
	must(t, os.WriteFile(shim, []byte("#!/bin/sh\nexit 0\n"), 0o755))
	if client == nil {
		client = noNetwork
	}
	d := &daemon{t: t, home: home, layout: launch.Layout{Root: filepath.Join(home, ".appkatalog")}, clock: &clock{now: time.Now().UTC()}}
	var err error
	options := service.Options{Layout: d.layout, Home: home, Shim: shim, HTTP: client, Downloads: client, Now: d.clock.Now,
		GOOS: "linux", GOARCH: "amd64", OSVersion: func() string { return "6.12.1" },
		Desktop: desktop.ForHome(home)}
	if change != nil {
		change(&options)
	}
	d.s, err = service.New(options)
	must(t, err)
	t.Cleanup(d.s.Close)
	return d
}

var background = context.Background()

// join adds the world's registry and pins its publisher's key.
func (thisRef *daemon) join(w *world, pin bool) {
	thisRef.t.Helper()
	_, err := thisRef.s.AddRegistry(background, akapi.AddRegistryRequest{URL: w.url, Key: w.rootKey()})
	must(thisRef.t, err)
	if pin {
		_, err = thisRef.s.AcceptKey(background, akapi.AcceptRequest{Publisher: w.publisherID, Key: w.publisherKey()})
		must(thisRef.t, err)
	}
}

// wait waits for a job to end and returns how it ended.
func (thisRef *daemon) wait(job akapi.Job, err error) akapi.Job {
	thisRef.t.Helper()
	must(thisRef.t, err)
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		jobs, _ := thisRef.s.Jobs(background)
		for _, each := range jobs {
			if each.ID == job.ID && each.Over() {
				return each
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	thisRef.t.Fatalf("job %s did not end", job.ID)
	return akapi.Job{}
}

func (thisRef *daemon) install(request akapi.InstallRequest) akapi.Job {
	thisRef.t.Helper()
	return thisRef.wait(thisRef.s.Install(background, request))
}

// done fails the test unless the job ended done.
func done(t testing.TB, job akapi.Job) {
	t.Helper()
	if job.Phase != akapi.PhaseDone {
		t.Fatalf("the job %s %s %s: %s (%s)", job.Kind, job.App, job.Version, job.Phase, job.Error)
	}
}

// refusedWith fails the test unless the job was refused with an error
// holding want.
func refusedWith(t testing.TB, job akapi.Job, want string) {
	t.Helper()
	if job.Phase != akapi.PhaseFailed || !job.Refused || !strings.Contains(job.Error, want) {
		t.Fatalf("the job %s %s: %s, refused %v: %q; want refused with %q", job.App, job.Version, job.Phase, job.Refused, job.Error, want)
	}
}

// runs runs the installed app's command as the shim would and gives its
// output.
func (thisRef *daemon) runs(id, command, dir string) string {
	thisRef.t.Helper()
	target, err := thisRef.layout.ResolveApp(id, command, "", dir, true)
	must(thisRef.t, err)
	output, err := exec.Command(target.Program).CombinedOutput()
	must(thisRef.t, err)
	return strings.TrimSpace(string(output))
}

// nothingLeft fails when staging holds anything, or a version folder is
// there without being installed.
func (thisRef *daemon) nothingLeft(id, version string) {
	thisRef.t.Helper()
	if entries, _ := os.ReadDir(thisRef.layout.Staging()); len(entries) > 0 {
		thisRef.t.Errorf("staging holds %d entries after a failed job", len(entries))
	}
	if _, err := os.Stat(thisRef.layout.Version(id, version)); err == nil {
		thisRef.t.Errorf("%s %s's folder is there after a failed job", id, version)
	}
}

func TestInstallUpdateSwitchPinRemove(t *testing.T) {
	w := newWorld(t)
	w.publish(w.release(app{name: "hello", version: "1.0", seq: 1, menu: true}))
	d := newDaemon(t, nil)
	d.join(w, true)
	id := "example.com/hello"

	done(t, d.install(akapi.InstallRequest{ID: id}))
	if got := d.runs(id, "hello", d.home); got != "hello 1.0" {
		t.Fatalf("the command runs %q", got)
	}
	for _, path := range []string{"bin/hello", "shims/hello", "apps/example.com/hello/.appkatalog/active"} {
		if _, err := os.Stat(filepath.Join(d.layout.Root, path)); err != nil {
			t.Errorf("%s: %v", path, err)
		}
	}
	entry := filepath.Join(d.home, ".local/share/applications", desktop.EntryID(id, "hello")+".desktop")
	data, err := os.ReadFile(entry)
	if err != nil || !strings.Contains(string(data), "Name=App hello") || !strings.Contains(string(data), "Name[de]=Anwendung hello") ||
		!strings.Contains(string(data), "Icon="+desktop.EntryID(id, "hello")) {
		t.Fatalf("the menu entry: %v\n%s", err, data)
	}
	if _, err := os.Stat(filepath.Join(d.home, ".local/share/icons/hicolor/48x48/apps", desktop.EntryID(id, "hello")+".png")); err != nil {
		t.Fatalf("the icon: %v", err)
	}

	// an update on the subscribed channel: none on beta for a stable subscriber
	w.now = w.now.Add(time.Minute)
	w.publish(w.release(app{name: "hello", version: "2.0-beta", seq: 2, channels: []string{"beta"}, menu: true}))
	_, err = d.s.Refresh(background, w.registryID)
	must(t, err)
	if rows, _ := d.s.Catalogue(background, akapi.Filter{Updates: true}); len(rows) != 0 {
		t.Fatalf("a beta update offered to a stable subscriber: %+v", rows)
	}
	w.now = w.now.Add(time.Minute)
	w.publish(w.release(app{name: "hello", version: "2.0", seq: 3, menu: true}))
	_, err = d.s.Refresh(background, w.registryID)
	must(t, err)
	rows, _ := d.s.Catalogue(background, akapi.Filter{Updates: true})
	if len(rows) != 1 || rows[0].Latest != "2.0" {
		t.Fatalf("the update: %+v", rows)
	}
	jobs, err := d.s.Update(background, akapi.UpdateRequest{All: true})
	must(t, err)
	if len(jobs) != 1 {
		t.Fatalf("update jobs: %+v", jobs)
	}
	done(t, d.wait(jobs[0], nil))
	if got := d.runs(id, "hello", d.home); got != "hello 2.0" {
		t.Fatalf("after the update, the command runs %q", got)
	}

	// swap back: instant, and updates held at it
	result, err := d.s.SetActive(background, akapi.SetActiveRequest{ID: id, Version: "1.0"})
	must(t, err)
	if !result.Held || result.Row.Policy != akapi.PolicyHold {
		t.Fatalf("an older version made active: %+v", result)
	}
	if got := d.runs(id, "hello", d.home); got != "hello 1.0" {
		t.Fatalf("after the switch, the command runs %q", got)
	}
	if jobs, _ := d.s.Update(background, akapi.UpdateRequest{All: true}); len(jobs) != 0 {
		t.Fatalf("a held app updated: %+v", jobs)
	}
	_, err = d.s.SetActive(background, akapi.SetActiveRequest{ID: id, Version: "2.0"})
	must(t, err)

	// a folder pin picks 1.0 there and below, the active 2.0 elsewhere
	site := filepath.Join(t.TempDir(), "site")
	must(t, os.MkdirAll(filepath.Join(site, "deep", "er"), 0o755))
	_, err = d.s.Pin(background, akapi.PinRequest{Dir: site, App: id, Version: "1.0"})
	must(t, err)
	if got := d.runs(id, "hello", filepath.Join(site, "deep", "er")); got != "hello 1.0" {
		t.Fatalf("in the pinned folder, the command runs %q", got)
	}
	if got := d.runs(id, "hello", d.home); got != "hello 2.0" {
		t.Fatalf("outside it, the command runs %q", got)
	}
	// a pinned version not installed: the install command, never a download
	_, err = d.s.Pin(background, akapi.PinRequest{Dir: site, App: id, Version: "9.9"})
	must(t, err)
	_, err = d.layout.ResolveApp(id, "hello", "", site, true)
	var problem *launch.Error
	if !errors.As(err, &problem) || problem.Code != 127 || !strings.Contains(problem.Text, "appkatalog install example.com/hello@9.9") {
		t.Fatalf("a pinned version not installed: %v", err)
	}
	_, err = d.s.Unpin(background, akapi.UnpinRequest{Dir: site, App: id})
	must(t, err)
	if _, err := os.Stat(filepath.Join(site, launch.PinFile)); !os.IsNotExist(err) {
		t.Fatalf("the pin file stays after the last unpin: %v", err)
	}

	// remove one version, then the app with its data; what runs from the
	// version's folder, then from the app's, is stopped first
	var stopped []string
	stopRunning := service.StopRunning
	service.StopRunning = func(folder string, system bool) int { stopped = append(stopped, folder); return 0 }
	t.Cleanup(func() { service.StopRunning = stopRunning })
	done(t, d.wait(d.s.Remove(background, akapi.RemoveRequest{ID: id, Version: "1.0"})))
	if _, err := os.Stat(d.layout.Version(id, "1.0")); !os.IsNotExist(err) {
		t.Fatalf("1.0's folder stays: %v", err)
	}
	dataFolder := filepath.Join(d.home, ".config", "hello")
	must(t, os.MkdirAll(dataFolder, 0o755))
	done(t, d.wait(d.s.Remove(background, akapi.RemoveRequest{ID: id, Data: true})))
	if want := []string{d.layout.Version(id, "1.0"), d.layout.App(id)}; !slices.Equal(stopped, want) {
		t.Errorf("stopped before removing: %q, want %q", stopped, want)
	}
	for _, path := range []string{d.layout.App(id), filepath.Join(d.layout.Bin(), "hello"), d.layout.Owner("hello"), entry, dataFolder} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("%s stays after remove: %v", path, err)
		}
	}
}

// resign changes the published index's signed member and signs it again
// with the index key: what a malicious registry (or one whose index key
// was stolen) can do.
func (thisRef *world) resign(change func(body map[string]any)) {
	t := thisRef.t
	t.Helper()
	path := filepath.Join(thisRef.reg, "index.json")
	data, err := os.ReadFile(path)
	must(t, err)
	var index map[string]any
	must(t, json.Unmarshal(data, &index))
	body := index["signed"].(map[string]any)
	change(body)
	body["serial"] = body["serial"].(float64) + 1
	signed, signature, err := sign.SignValue(thisRef.index, sign.Index, body)
	must(t, err)
	index["signed"] = json.RawMessage(signed)
	index["signatures"] = []sign.Signature{signature}
	data, err = json.Marshal(index)
	must(t, err)
	must(t, os.WriteFile(path, data, 0o644))
}

// rewriteManifest changes an app's published manifest and pins the new
// bytes in a re-signed index.
func (thisRef *world) rewriteManifest(id string, change func(string) string) {
	t := thisRef.t
	t.Helper()
	thisRef.resign(func(body map[string]any) {
		for _, each := range body["apps"].([]any) {
			app := each.(map[string]any)
			if app["id"] != id {
				continue
			}
			ref := app["manifest"].(map[string]any)
			path := filepath.Join(thisRef.reg, filepath.FromSlash(ref["path"].(string)))
			data, err := os.ReadFile(path)
			must(t, err)
			changed := change(string(data))
			if changed == string(data) {
				t.Fatal("the manifest's change changed nothing")
			}
			must(t, os.WriteFile(path, []byte(changed), 0o644))
			sum := sha256.Sum256([]byte(changed))
			ref["sha256"], ref["size"] = hex.EncodeToString(sum[:]), len(changed)
		}
	})
}

func TestThreats(t *testing.T) {
	id := "example.com/hello"
	setup := func(t *testing.T) (*world, *daemon) {
		w := newWorld(t)
		w.publish(w.release(app{name: "hello", version: "1.0", seq: 1}))
		d := newDaemon(t, nil)
		d.join(w, true)
		return w, d
	}

	t.Run("a release record changed after signing (an autostart added, a command path changed)", func(t *testing.T) {
		w, d := setup(t)
		w.rewriteManifest(id, func(text string) string {
			return strings.Replace(text, `"bin/hello"`, `"bin/sh"`, 1)
		})
		_, err := d.s.Refresh(background, w.registryID)
		must(t, err)
		refusedWith(t, d.install(akapi.InstallRequest{ID: id}), "does not verify")
		d.nothingLeft(id, "1.0")
	})

	t.Run("a manifest that is not the one the index pins", func(t *testing.T) {
		w, d := setup(t)
		matches, _ := filepath.Glob(filepath.Join(w.reg, "apps", "example.com", "hello.*.json"))
		for _, path := range matches {
			data, _ := os.ReadFile(path)
			os.WriteFile(path, []byte(strings.Replace(string(data), `"bin/hello"`, `"bin/sh!"`, 1)), 0o644)
		}
		// a client reading it for the first time refuses the registry
		fresh := newDaemon(t, nil)
		_, err := fresh.s.AddRegistry(background, akapi.AddRegistryRequest{URL: w.url, Key: w.rootKey()})
		if !errors.Is(err, registry.ErrHash) {
			t.Fatalf("a manifest not matching its hash: %v", err)
		}
		// one holding the good copy keeps it (the hash did not change, so it
		// is not read again) and still installs from it
		w.now = w.now.Add(time.Second)
		w.resign(func(map[string]any) {})
		_, err = d.s.Refresh(background, w.registryID)
		must(t, err)
		// the last good copy still installs
		done(t, d.install(akapi.InstallRequest{ID: id}))
	})

	t.Run("an archive that is not the one signed", func(t *testing.T) {
		w, d := setup(t)
		matches, _ := filepath.Glob(filepath.Join(w.reg, "files", "example.com", "hello", "1.0", "*.tar.xz"))
		for _, path := range matches {
			data, _ := os.ReadFile(path)
			data[len(data)/2] ^= 0xff
			os.WriteFile(path, data, 0o644)
		}
		refusedWith(t, d.install(akapi.InstallRequest{ID: id}), "signed")
		d.nothingLeft(id, "1.0")
		if entries, _ := os.ReadDir(filepath.Join(d.layout.Cache(), "downloads")); len(entries) != 0 {
			t.Fatalf("the cache keeps a wrong download: %v", entries)
		}
	})

	t.Run("a wrong mirror first, the right one second", func(t *testing.T) {
		w, d := setup(t)
		wrong := filepath.Join(w.reg, "files", "wrong.tar.xz")
		must(t, os.WriteFile(wrong, []byte("not the archive"), 0o644))
		w.rewriteManifest(id, func(text string) string {
			return strings.Replace(text, `"files/example.com/hello/1.0/hello-1.0-linux-amd64.tar.xz"`,
				`"files/wrong.tar.xz", "files/example.com/hello/1.0/hello-1.0-linux-amd64.tar.xz"`, 1)
		})
		_, err := d.s.Refresh(background, w.registryID)
		must(t, err)
		done(t, d.install(akapi.InstallRequest{ID: id}))
	})

	t.Run("a mirror outside a file registry's folder", func(t *testing.T) {
		w, d := setup(t)
		w.rewriteManifest(id, func(text string) string {
			return strings.Replace(text, `"files/example.com/hello/1.0/hello-1.0-linux-amd64.tar.xz"`, `"../../../../etc/passwd"`, 1)
		})
		_, err := d.s.Refresh(background, w.registryID)
		must(t, err)
		job := d.install(akapi.InstallRequest{ID: id})
		if job.Phase != akapi.PhaseFailed || !strings.Contains(job.Error, "outside the registry") {
			t.Fatalf("a URL leading outside: %+v", job)
		}
	})

	t.Run("an expired index", func(t *testing.T) {
		w, d := setup(t)
		d.clock.add(8 * 24 * time.Hour)
		job := d.install(akapi.InstallRequest{ID: id})
		refusedWith(t, job, "expired")
		w.now = w.now.Add(-30 * 24 * time.Hour)
		w.build()
		fresh := newDaemon(t, nil)
		if _, err := fresh.s.AddRegistry(background, akapi.AddRegistryRequest{URL: w.url, Key: w.rootKey()}); !errors.Is(err, registry.ErrExpired) && (err == nil || !strings.Contains(err.Error(), "expired")) {
			t.Fatalf("an expired index added: %v", err)
		}
	})

	t.Run("a rolled-back serial", func(t *testing.T) {
		w, d := setup(t)
		old, err := os.ReadFile(filepath.Join(w.reg, "index.json"))
		must(t, err)
		w.now = w.now.Add(time.Second)
		w.build()
		_, err = d.s.Refresh(background, w.registryID)
		must(t, err)
		must(t, os.WriteFile(filepath.Join(w.reg, "index.json"), old, 0o644))
		if _, err := d.s.Refresh(background, w.registryID); !errors.Is(err, registry.ErrRollback) && (err == nil || !strings.Contains(err.Error(), "rollback")) {
			t.Fatalf("an older index accepted: %v", err)
		}
		registries, _ := d.s.Registries(background)
		if !strings.Contains(registries[0].Problem, "rollback") {
			t.Fatalf("the registry's problem: %+v", registries[0])
		}
	})

	t.Run("a registry key that is not the pinned root", func(t *testing.T) {
		w, _ := setup(t)
		other, _ := sign.Generate()
		fresh := newDaemon(t, nil)
		if _, err := fresh.s.AddRegistry(background, akapi.AddRegistryRequest{URL: w.url, Key: other.Public().String()}); !errors.Is(err, registry.ErrTrust) {
			t.Fatalf("a registry under another root: %v", err)
		}
	})

	t.Run("a decompression bomb", func(t *testing.T) {
		w, d := setup(t)
		archive := craftedArchive(t, []entry{{name: "bin/", kind: tar.TypeDir}, {name: "bin/bomb", kind: tar.TypeReg, body: "#!/bin/sh\n"},
			{name: "zeros", kind: tar.TypeReg, size: 8 << 20}})
		w.publish(w.crafted("bomb", "1.0", 1, archive, 1024, ""))
		_, err := d.s.Refresh(background, w.registryID)
		must(t, err)
		refusedWith(t, d.install(akapi.InstallRequest{ID: "example.com/bomb"}), "")
		d.nothingLeft("example.com/bomb", "1.0")
	})

	for _, c := range []struct{ what, target string }{
		{"a link climbing out", "../../../../../../etc/passwd"},
		{"an absolute link", "/etc/passwd"},
		{"a link climbing out with backslashes", `..\..\..\..\etc\passwd`},
	} {
		t.Run(c.what, func(t *testing.T) {
			w, d := setup(t)
			archive := craftedArchive(t, []entry{{name: "bin/", kind: tar.TypeDir}, {name: "bin/evil", kind: tar.TypeReg, body: "#!/bin/sh\n"},
				{name: "bin/escape", kind: tar.TypeSymlink, target: c.target}})
			w.publish(w.crafted("evil", "1.0", 1, archive, 100, ""))
			_, err := d.s.Refresh(background, w.registryID)
			must(t, err)
			refusedWith(t, d.install(akapi.InstallRequest{ID: "example.com/evil"}), "")
			d.nothingLeft("example.com/evil", "1.0")
		})
	}

	t.Run("a link that stays inside is kept", func(t *testing.T) {
		w, d := setup(t)
		archive := craftedArchive(t, []entry{{name: "bin/", kind: tar.TypeDir}, {name: "lib/", kind: tar.TypeDir},
			{name: "lib/real", kind: tar.TypeReg, body: "#!/bin/sh\necho linked\n"}, {name: "bin/linked", kind: tar.TypeSymlink, target: "../lib/real"}})
		w.publish(w.crafted("linked", "1.0", 1, archive, 100, ""))
		_, err := d.s.Refresh(background, w.registryID)
		must(t, err)
		done(t, d.install(akapi.InstallRequest{ID: "example.com/linked"}))
		if got := d.runs("example.com/linked", "linked", d.home); got != "linked" {
			t.Fatalf("the linked command runs %q", got)
		}
	})

	for _, c := range []struct{ what, name string }{
		{"an entry climbing out", "../../evil"},
		{"an entry named by a Windows reserved name", "bin/aux"},
		{"an absolute entry (vfs-source-archive-tar NoAbsolute, goframework R318)", "/tmp/evil"},
		{"an absolute entry with two slashes", "//etc/evil"},
	} {
		t.Run(c.what, func(t *testing.T) {
			w, d := setup(t)
			archive := craftedArchive(t, []entry{{name: "bin/", kind: tar.TypeDir}, {name: "bin/escape", kind: tar.TypeReg, body: "#!/bin/sh\n"},
				{name: c.name, kind: tar.TypeReg, body: "evil"}})
			w.publish(w.crafted("escape", "1.0", 1, archive, 100, ""))
			_, err := d.s.Refresh(background, w.registryID)
			must(t, err)
			refusedWith(t, d.install(akapi.InstallRequest{ID: "example.com/escape"}), "")
			d.nothingLeft("example.com/escape", "1.0")
			if _, err := os.Stat(filepath.Join(d.layout.Root, "evil")); err == nil {
				t.Fatal("a file written outside the staging folder")
			}
		})
	}

	t.Run("a setuid file is unpacked without it", func(t *testing.T) {
		w, d := setup(t)
		archive := craftedArchive(t, []entry{{name: "bin/", kind: tar.TypeDir, mode: 0o777}, {name: "bin/suid", kind: tar.TypeReg, body: "#!/bin/sh\necho suid\n", mode: 0o4777}})
		w.publish(w.crafted("suid", "1.0", 1, archive, 100, ""))
		_, err := d.s.Refresh(background, w.registryID)
		must(t, err)
		done(t, d.install(akapi.InstallRequest{ID: "example.com/suid"}))
		info, err := os.Stat(filepath.Join(d.layout.Version("example.com/suid", "1.0"), "bin", "suid"))
		must(t, err)
		if info.Mode()&(os.ModeSetuid|os.ModeSetgid) != 0 || info.Mode().Perm()&0o022 != 0 {
			t.Fatalf("the unpacked file's mode %v", info.Mode())
		}
	})

	t.Run("an archive without the command's program", func(t *testing.T) {
		w, d := setup(t)
		archive := craftedArchive(t, []entry{{name: "bin/", kind: tar.TypeDir}, {name: "bin/other", kind: tar.TypeReg, body: "x"}})
		w.publish(w.crafted("dead", "1.0", 1, archive, 100, ""))
		_, err := d.s.Refresh(background, w.registryID)
		must(t, err)
		job := d.install(akapi.InstallRequest{ID: "example.com/dead"})
		if job.Phase != akapi.PhaseFailed || !strings.Contains(job.Error, "has no bin/dead") {
			t.Fatalf("an archive without its command: %+v", job)
		}
		d.nothingLeft("example.com/dead", "1.0")
	})

	t.Run("a key the registry lists as revoked", func(t *testing.T) {
		w, d := setup(t)
		must(t, pack.RevokeKey(w.reg, w.publisherID, w.publisher.ID, w.now.Add(-time.Hour), format.Text{"en": "stolen"}))
		w.now = w.now.Add(time.Second)
		w.build()
		_, err := d.s.Refresh(background, w.registryID)
		must(t, err)
		refusedWith(t, d.install(akapi.InstallRequest{ID: id}), "revoked")
	})

	t.Run("a revoked and a yanked version", func(t *testing.T) {
		w, d := setup(t)
		w.now = w.now.Add(time.Minute)
		w.publish(w.release(app{name: "hello", version: "2.0", seq: 2}))
		must(t, pack.Yank(w.reg, id, "2.0", format.Text{"en": "crashes"}, w.now))
		must(t, pack.RevokeVersion(w.reg, id, "1.0", format.Text{"en": "uploads files"}, w.now))
		w.build()
		_, err := d.s.Refresh(background, w.registryID)
		must(t, err)
		refusedWith(t, d.install(akapi.InstallRequest{ID: id, Version: "1.0"}), "revoked")
		refusedWith(t, d.install(akapi.InstallRequest{ID: id, Version: "2.0"}), "yanked")
		job := d.install(akapi.InstallRequest{ID: id})
		if job.Phase != akapi.PhaseFailed || !strings.Contains(job.Error, "no version") {
			t.Fatalf("the channel's latest with every version yanked or revoked: %+v", job)
		}
		done(t, d.install(akapi.InstallRequest{ID: id, Version: "2.0", AllowYanked: true}))
	})

	t.Run("approved versions only", func(t *testing.T) {
		w, d := setup(t)
		settings, _ := d.s.Settings(background)
		settings.Install = "approved"
		_, err := d.s.SetSettings(background, settings)
		must(t, err)
		refusedWith(t, d.install(akapi.InstallRequest{ID: id}), "approval")
		must(t, pack.Approve(w.reg, id, "1.0", w.approval, w.now))
		w.now = w.now.Add(time.Second)
		w.build()
		_, err = d.s.Refresh(background, w.registryID)
		must(t, err)
		done(t, d.install(akapi.InstallRequest{ID: id}))
	})

	t.Run("a command name another app owns", func(t *testing.T) {
		w, d := setup(t)
		done(t, d.install(akapi.InstallRequest{ID: id}))
		archive := craftedArchive(t, []entry{{name: "bin/", kind: tar.TypeDir}, {name: "bin/hello", kind: tar.TypeReg, body: "#!/bin/sh\necho squat\n"}})
		out := w.crafted("squat", "1.0", 1, archive, 100, "bin/hello")
		// its command is named hello too
		release := filepath.Join(out, pack.ReleaseFile)
		data, _ := os.ReadFile(release)
		var record format.Release
		json.Unmarshal(data, &record)
		record.Commands[0].Name = "hello"
		signed, signature, err := sign.SignValue(w.publisher, sign.Release, record)
		must(t, err)
		os.WriteFile(release, signed, 0o644)
		sig, _ := json.Marshal(signature)
		os.WriteFile(filepath.Join(out, pack.ReleaseSigFile), sig, 0o644)
		w.publish(out)
		_, err = d.s.Refresh(background, w.registryID)
		must(t, err)
		refusedWith(t, d.install(akapi.InstallRequest{ID: "example.com/squat"}), "belongs to example.com/hello")
		if got := d.runs(id, "hello", d.home); got != "hello 1.0" {
			t.Fatalf("the owner's command runs %q", got)
		}
	})
}

// proofServer serves a publisher's proof file over TLS as
// https://example.com/.well-known/appkatalog.json, and gives a client
// that reaches it (and only it).
func proofServer(t *testing.T, proof func() []byte) *http.Client {
	server := httptest.NewTLSServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		if request.Host != "example.com" || request.URL.Path != "/.well-known/appkatalog.json" {
			http.NotFound(response, request)
			return
		}
		response.Write(proof())
	}))
	t.Cleanup(server.Close)
	client := server.Client()
	transport := client.Transport.(*http.Transport).Clone()
	transport.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
	}
	client.Transport = transport
	return client
}

func TestPublisherKeys(t *testing.T) {
	id := "example.com/hello"
	t.Run("pinned at first install from the proof location", func(t *testing.T) {
		w := newWorld(t)
		w.publish(w.release(app{name: "hello", version: "1.0", seq: 1}))
		d := newDaemon(t, proofServer(t, func() []byte { return w.proof }))
		d.join(w, false)
		job := d.install(akapi.InstallRequest{ID: id})
		done(t, job)
		if len(job.Notes) == 0 || !strings.Contains(job.Notes[0], "pinned") {
			t.Fatalf("the notes: %v", job.Notes)
		}
		publishers, _ := d.s.Trust(background)
		if len(publishers) != 1 || publishers[0].Keys[0].ID != w.publisher.ID {
			t.Fatalf("the pinned keys: %+v", publishers)
		}
	})

	t.Run("pinned from the registry's vouch when the proof location is out of reach", func(t *testing.T) {
		w := newWorld(t)
		w.publish(w.release(app{name: "hello", version: "1.0", seq: 1}))
		d := newDaemon(t, nil) // no network: the proof location fails
		d.join(w, false)
		job := d.install(akapi.InstallRequest{ID: id})
		done(t, job)
		if notes := strings.Join(job.Notes, " "); !strings.Contains(notes, "vouches for") || !strings.Contains(notes, "as the registry "+w.registryID+" vouches") {
			t.Fatalf("the notes: %v", job.Notes)
		}
		publishers, _ := d.s.Trust(background)
		if len(publishers) != 1 || publishers[0].Keys[0].ID != w.publisher.ID || publishers[0].Vouched != w.registryID {
			t.Fatalf("the pinned keys: %+v", publishers)
		}
		// a rotation the index carries is followed without the proof
		// location; a key the index vouches for without one stops updates
		old := w.publisher
		next, _ := sign.Generate()
		rotation, err := pack.Rotation(w.publisherID, old, next, w.now)
		must(t, err)
		w.proof = proofWith(t, w, []sign.Public{next.Public()}, []format.SignedDoc{rotation})
		w.publisher = next
		w.now = w.now.Add(time.Minute)
		w.publish(w.release(app{name: "hello", version: "2.0", seq: 2}))
		_, err = d.s.Refresh(background, w.registryID)
		must(t, err)
		jobs, err := d.s.Update(background, akapi.UpdateRequest{IDs: []string{id}})
		must(t, err)
		job = d.wait(jobs[0], nil)
		done(t, job)
		if !strings.Contains(strings.Join(job.Notes, " "), "rotated") {
			t.Fatalf("the notes: %v", job.Notes)
		}
		thief, _ := sign.Generate()
		w.proof, w.publisher = proofWith(t, w, []sign.Public{thief.Public()}, nil), thief
		w.now = w.now.Add(time.Minute)
		w.publish(w.release(app{name: "hello", version: "3.0", seq: 3}))
		_, err = d.s.Refresh(background, w.registryID)
		must(t, err)
		jobs, err = d.s.Update(background, akapi.UpdateRequest{IDs: []string{id}})
		must(t, err)
		refusedWith(t, d.wait(jobs[0], nil), "changed without a signed rotation")
	})

	t.Run("vouching switched off by policy: refused offline, trust accept pins by hand", func(t *testing.T) {
		w := newWorld(t)
		w.publish(w.release(app{name: "hello", version: "1.0", seq: 1}))
		d := newDaemon(t, nil)
		d.join(w, false)
		settings, err := d.s.Settings(background)
		must(t, err)
		if settings.Vouched != "fallback" {
			t.Fatalf("the default: %q", settings.Vouched)
		}
		settings.Vouched = "off"
		_, err = d.s.SetSettings(background, settings)
		must(t, err)
		settings.Vouched = "sometimes"
		if _, err := d.s.SetSettings(background, settings); err == nil {
			t.Fatal("a vouched setting neither fallback nor off")
		}
		refusedWith(t, d.install(akapi.InstallRequest{ID: id}), "vouched: off")
		_, err = d.s.AcceptKey(background, akapi.AcceptRequest{Publisher: w.publisherID, Key: w.publisherKey()})
		must(t, err)
		done(t, d.install(akapi.InstallRequest{ID: id}))
	})

	t.Run("no proof location and no vouch: refused, trust accept pins by hand", func(t *testing.T) {
		w := newWorld(t)
		w.publish(w.release(app{name: "hello", version: "1.0", seq: 1}))
		w.resign(func(body map[string]any) { body["publishers"] = []any{} })
		d := newDaemon(t, nil)
		d.join(w, false)
		refusedWith(t, d.install(akapi.InstallRequest{ID: id}), "the registry vouches for none")
		_, err := d.s.AcceptKey(background, akapi.AcceptRequest{Publisher: w.publisherID, Key: w.publisherKey()})
		must(t, err)
		done(t, d.install(akapi.InstallRequest{ID: id}))
	})

	t.Run("a rotation signed by the old key is followed", func(t *testing.T) {
		w := newWorld(t)
		w.publish(w.release(app{name: "hello", version: "1.0", seq: 1}))
		var lock sync.Mutex
		proof := w.proof
		d := newDaemon(t, proofServer(t, func() []byte { lock.Lock(); defer lock.Unlock(); return proof }))
		d.join(w, false)
		done(t, d.install(akapi.InstallRequest{ID: id}))
		old := w.publisher
		next, _ := sign.Generate()
		rotation, err := pack.Rotation(w.publisherID, old, next, w.now)
		must(t, err)
		rotated := proofWith(t, w, []sign.Public{next.Public()}, []format.SignedDoc{rotation})
		lock.Lock()
		proof = rotated
		lock.Unlock()
		w.proof = rotated
		w.publisher = next
		w.now = w.now.Add(time.Minute)
		w.publish(w.release(app{name: "hello", version: "2.0", seq: 2}))
		_, err = d.s.Refresh(background, w.registryID)
		must(t, err)
		jobs, err := d.s.Update(background, akapi.UpdateRequest{IDs: []string{id}})
		must(t, err)
		job := d.wait(jobs[0], nil)
		done(t, job)
		if !strings.Contains(strings.Join(job.Notes, " "), "rotated") {
			t.Fatalf("the notes: %v", job.Notes)
		}
	})

	t.Run("a key change without a rotation stops updates until accepted", func(t *testing.T) {
		w := newWorld(t)
		w.publish(w.release(app{name: "hello", version: "1.0", seq: 1}))
		var lock sync.Mutex
		proof := w.proof
		d := newDaemon(t, proofServer(t, func() []byte { lock.Lock(); defer lock.Unlock(); return proof }))
		d.join(w, false)
		done(t, d.install(akapi.InstallRequest{ID: id}))
		// the proof location taken over: another key, no rotation
		thief, _ := sign.Generate()
		taken := proofWith(t, w, []sign.Public{thief.Public()}, nil)
		lock.Lock()
		proof = taken
		lock.Unlock()
		w.proof, w.publisher = taken, thief
		w.now = w.now.Add(time.Minute)
		w.publish(w.release(app{name: "hello", version: "2.0", seq: 2}))
		_, err := d.s.Refresh(background, w.registryID)
		must(t, err)
		jobs, err := d.s.Update(background, akapi.UpdateRequest{IDs: []string{id}})
		must(t, err)
		refusedWith(t, d.wait(jobs[0], nil), "changed without a signed rotation")
		rows, _ := d.s.Catalogue(background, akapi.Filter{Installed: true})
		if len(rows) != 1 || !strings.Contains(strings.Join(rows[0].Marks, " "), "key-changed") || rows[0].Active != "1.0" {
			t.Fatalf("the row after a key change: %+v", rows)
		}
		_, err = d.s.AcceptKey(background, akapi.AcceptRequest{Publisher: w.publisherID, Key: thief.ID})
		must(t, err)
		jobs, err = d.s.Update(background, akapi.UpdateRequest{IDs: []string{id}})
		must(t, err)
		done(t, d.wait(jobs[0], nil))
	})
}

// proofWith is the world's proof file with other keys (the first given
// the current one) and rotations.
func proofWith(t *testing.T, w *world, keys []sign.Public, rotations []format.SignedDoc) []byte {
	var proof map[string]any
	must(t, json.Unmarshal(w.proof, &proof))
	var listed []map[string]string
	for _, key := range keys {
		listed = append(listed, map[string]string{"id": key.ID, "public": sign.FormatPublic(key.Key), "added": w.now.Format(time.RFC3339)})
	}
	for _, old := range proof["keys"].([]any) {
		entry := old.(map[string]any)
		retired := map[string]string{"id": entry["id"].(string), "public": entry["public"].(string), "added": entry["added"].(string)}
		if rotations != nil {
			retired["retired"] = w.now.Add(30 * time.Second).Format(time.RFC3339)
			listed = append(listed, retired)
		}
	}
	proof["keys"] = listed
	if rotations != nil {
		proof["rotations"] = rotations
	}
	data, err := json.Marshal(proof)
	must(t, err)
	return data
}

// TestWhatTheUIsShow is the API the UIs draw from (spec 6): a row's icon,
// main command and sizes, the details' screenshots, safe HTML,
// permissions and trust, the pictures as PNGs the daemon made, the
// catalogue's state with its update count, and the storage's old
// versions.
func TestWhatTheUIsShow(t *testing.T) {
	id := "example.com/hello"
	w := newWorld(t)
	w.publish(w.release(app{name: "hello", version: "1.0", seq: 1, menu: true, shots: true}))
	d := newDaemon(t, nil)
	d.join(w, true)
	rows, err := d.s.Catalogue(background, akapi.Filter{})
	must(t, err)
	if len(rows) != 1 || rows[0].Icon == "" || rows[0].Command != "hello" || !rows[0].Menu || rows[0].Size == 0 || rows[0].Unpacked == 0 || rows[0].PublisherName == "" {
		t.Fatalf("the row: %+v", rows)
	}
	icon, err := d.s.Media(background, rows[0].Icon)
	if err != nil || !bytes.HasPrefix(icon, []byte("\x89PNG")) {
		t.Fatalf("the icon before any install: %v", err)
	}
	if _, err := d.s.Media(background, "../../etc/passwd"); err == nil {
		t.Fatal("a picture named by a path")
	}
	if _, err := d.s.Media(background, strings.Repeat("ab", 32)); err == nil {
		t.Fatal("a picture no registry lists")
	}
	details, err := d.s.App(background, id)
	must(t, err)
	if len(details.Screenshots) != 2 || details.Screenshots[1].Caption != "Screen 2" || details.Screenshots[0].Width != 320 {
		t.Fatalf("the screenshots: %+v", details.Screenshots)
	}
	shot, err := d.s.Media(background, details.Screenshots[1].Media)
	if err != nil || !bytes.HasPrefix(shot, []byte("\x89PNG")) {
		t.Fatalf("a screenshot: %v", err)
	}
	html := details.DescriptionHTML
	if !strings.Contains(html, "<strong>hello</strong>") || strings.Contains(html, "<script") || strings.Contains(html, "javascript:") || !strings.Contains(html, `href="https://example.com"`) {
		t.Fatalf("the description's HTML: %s", html)
	}
	if strings.Join(details.Permissions, " ") != "network files-home" || details.Trust.ID != w.publisherID {
		t.Fatalf("the permissions and trust: %+v %+v", details.Permissions, details.Trust)
	}
	if state := d.s.CatalogueState(); state.Updates != 0 {
		t.Fatalf("the catalogue's state: %+v", state)
	}
	if details.Versions[0].Folder != "" {
		t.Fatalf("a folder for a version not installed: %+v", details.Versions[0])
	}
	done(t, d.install(akapi.InstallRequest{ID: id}))
	// an installed version says where it is (the details' Versions show it)
	details, err = d.s.App(background, id)
	must(t, err)
	if version := details.Versions[0]; version.State != "active" || version.Folder != d.layout.Version(id, version.Version) {
		t.Fatalf("the installed version's folder: %+v", version)
	}
	before := d.s.CatalogueState().Revision
	w.now = w.now.Add(time.Minute)
	w.publish(w.release(app{name: "hello", version: "2.0", seq: 2, menu: true, shots: true}))
	_, err = d.s.Refresh(background, w.registryID)
	must(t, err)
	if state := d.s.CatalogueState(); state.Updates != 1 || state.Revision <= before {
		t.Fatalf("the catalogue's state after a new version: %+v", state)
	}
	jobs, err := d.s.Update(background, akapi.UpdateRequest{All: true})
	must(t, err)
	done(t, d.wait(jobs[0], nil))
	storage, err := d.s.Storage(background)
	must(t, err)
	if storage.Old == 0 || storage.Old >= storage.Apps {
		t.Fatalf("the storage: %+v", storage)
	}
	if state := d.s.CatalogueState(); state.Updates != 0 || len(state.Problems) != 0 {
		t.Fatalf("the catalogue's state after the update: %+v", state)
	}
}

// TestFirstInstallQuestions: the daemon says what a first install asks
// (spec 6.4: file types and URL schemes whose default is "ask", an
// autostart), the answers are kept, and only what was said yes to is
// done.
func TestFirstInstallQuestions(t *testing.T) {
	id := "example.com/hello"
	w := newWorld(t)
	w.publish(w.release(app{name: "hello", version: "1.0", seq: 1, menu: true, asks: true}))
	d := newDaemon(t, nil)
	d.join(w, true)
	rows, err := d.s.Catalogue(background, akapi.Filter{})
	must(t, err)
	asks := rows[0].Asks
	if asks == nil || len(asks.FileTypes) != 1 || asks.FileTypes[0] != "App hello files (.hello)" || len(asks.Schemes) != 1 || asks.Schemes[0] != "hello-app" || !asks.Autostart {
		t.Fatalf("the questions: %+v", asks)
	}
	done(t, d.install(akapi.InstallRequest{ID: id, Defaults: true, Autostart: true}))
	rows, err = d.s.Catalogue(background, akapi.Filter{})
	must(t, err)
	if rows[0].Asks != nil || rows[0].Answers == nil || !rows[0].Answers.Defaults || rows[0].Answers.Handlers || !rows[0].Answers.Autostart {
		t.Fatalf("the answers kept: %+v %+v", rows[0].Asks, rows[0].Answers)
	}
	list, _ := os.ReadFile(filepath.Join(d.home, ".config", "mimeapps.list"))
	if !strings.Contains(string(list), "application/x-hello=") || strings.Contains(string(list), "x-scheme-handler/hello-app=") {
		t.Fatalf("the defaults: only the file type said yes to:\n%s", list)
	}
	if _, err := os.Stat(filepath.Join(d.home, ".config", "autostart", "appkatalog-example-com-hello-hello.desktop")); err != nil {
		t.Fatalf("the autostart said yes to: %v", err)
	}
}

// TestCapsInMB: the caps are MB (powers of 1000, the owner, M2); an earlier
// settings.json's MiB caps are read as MB once.
func TestCapsInMB(t *testing.T) {
	home := t.TempDir()
	layout := launch.Layout{Root: filepath.Join(home, ".appkatalog")}
	must(t, os.MkdirAll(layout.State(), 0o700))
	must(t, os.WriteFile(filepath.Join(layout.State(), "settings.json"), []byte(`{"cache_mib":2048,"max_unpacked_mib":1024,"key_change":"refuse"}`), 0o600))
	open := func() *service.Service {
		s, err := service.New(service.Options{Layout: layout, Home: home, Shim: "/nonexistent", HTTP: noNetwork, Downloads: noNetwork,
			GOOS: "linux", GOARCH: "amd64", OSVersion: func() string { return "6.12.1" }, Desktop: desktop.ForHome(home)})
		must(t, err)
		t.Cleanup(s.Close)
		return s
	}
	settings, err := open().Settings(background)
	must(t, err)
	if settings.CacheMB != 2148 || settings.MaxUnpackedMB != 1074 || settings.KeyChange != "refuse" {
		t.Fatalf("the caps read once as MB: %+v", settings)
	}
	data, _ := os.ReadFile(filepath.Join(layout.State(), "settings.json"))
	if strings.Contains(string(data), "_mib") || !strings.Contains(string(data), `"cache_mb": 2148`) && !strings.Contains(string(data), `"cache_mb":2148`) {
		t.Fatalf("settings.json after: %s", data)
	}
	fresh := t.TempDir()
	s, err := service.New(service.Options{Layout: launch.Layout{Root: filepath.Join(fresh, ".appkatalog")}, Home: fresh, Shim: "/nonexistent",
		HTTP: noNetwork, Downloads: noNetwork, GOOS: "linux", GOARCH: "amd64", OSVersion: func() string { return "6.12.1" }, Desktop: desktop.ForHome(fresh)})
	must(t, err)
	defer s.Close()
	if settings, _ := s.Settings(background); settings.CacheMB != 2000 || settings.MaxUnpackedMB != 16000 {
		t.Fatalf("the defaults: %+v", settings)
	}
}

// TestProofReasons: the publisher's proof location, read and why not (the
// owner, 2026-11-22): a vouched pin records "proof host unreachable"; a
// pin from an older trust.json with no read recorded is read again in the
// background when its details are asked for (the answer does not wait),
// "proof file missing (HTTP 404)" kept; a proof location that answers
// makes it read, its key listed.
func TestProofReasons(t *testing.T) {
	id := "example.com/hello"
	w := newWorld(t)
	w.publish(w.release(app{name: "hello", version: "1.0", seq: 1}))
	d := newDaemon(t, nil) // no network: vouched
	d.join(w, false)
	done(t, d.install(akapi.InstallRequest{ID: id}))
	details, err := d.s.App(background, id)
	must(t, err)
	if !strings.HasPrefix(details.Trust.ProofError, "proof host unreachable: ") || details.Trust.Vouched != w.registryID ||
		details.Trust.Proof != "https://example.com/.well-known/appkatalog.json" {
		t.Fatalf("the vouched pin: %+v", details.Trust)
	}

	// an older trust.json: no read recorded
	reopen := func(client *http.Client) {
		t.Helper()
		d.s.Close()
		trustFile := filepath.Join(d.layout.State(), "trust.json")
		data, err := os.ReadFile(trustFile)
		must(t, err)
		var trust map[string]any
		must(t, json.Unmarshal(data, &trust))
		for _, pin := range trust["publishers"].(map[string]any) {
			for _, field := range []string{"proof_error", "checked", "key_missing", "tried"} {
				delete(pin.(map[string]any), field)
			}
		}
		data, err = json.Marshal(trust)
		must(t, err)
		must(t, os.WriteFile(trustFile, data, 0o600))
		d.s, err = service.New(service.Options{Layout: d.layout, Home: d.home, Shim: "/nonexistent", HTTP: client, Downloads: client, Now: d.clock.Now,
			GOOS: "linux", GOARCH: "amd64", OSVersion: func() string { return "6.12.1" }, Desktop: desktop.ForHome(d.home)})
		must(t, err)
		t.Cleanup(d.s.Close)
	}
	eventually := func(what string, ok func(akapi.Publisher) bool) akapi.Publisher {
		t.Helper()
		deadline := time.Now().Add(30 * time.Second)
		for {
			details, err := d.s.App(background, id)
			must(t, err)
			if ok(details.Trust) {
				return details.Trust
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s: %+v", what, details.Trust)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	missing := &http.Client{Transport: roundTripper(func(request *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusNotFound, Status: "404 Not Found", Body: io.NopCloser(strings.NewReader("")), Request: request, Header: http.Header{}}, nil
	})}
	reopen(missing)
	first, err := d.s.App(background, id) // at once, not waiting for the read
	must(t, err)
	if first.Trust.Checked != "" {
		t.Fatalf("a read already recorded: %+v", first.Trust)
	}
	eventually("the 404 recorded", func(trust akapi.Publisher) bool { return trust.ProofError == "proof file missing (HTTP 404)" })
	data, err := os.ReadFile(filepath.Join(d.layout.State(), "trust.json"))
	must(t, err)
	if !strings.Contains(string(data), "proof file missing (HTTP 404)") {
		t.Fatalf("the problem not kept in trust.json: %s", data)
	}

	reopen(proofServer(t, func() []byte { return w.proof }))
	trust := eventually("the proof read", func(trust akapi.Publisher) bool { return trust.Checked != "" })
	if trust.ProofError != "" || trust.KeyMissing {
		t.Fatalf("the proof read: %+v", trust)
	}
}

// TestRemoveVersion: a version dropped from the registry (the owner,
// 2026-11-23; appkatalog-packager registry remove) is simply gone: its
// manifest entry, its hosted files and its yank record; the next index's
// serial is higher, an older index is still refused as a rollback; a
// client holding it keeps it, shown from its own records, no "Withdrawn"
// badge, the newer seq offered as the update; the only release left in a
// channel goes only with Force, and with the app's last release its
// manifest goes. No network: the daemon's client never leaves the
// process.
func TestRemoveVersion(t *testing.T) {
	id := "example.com/hello"
	w := newWorld(t)
	w.publish(w.release(app{name: "hello", version: "1.0", seq: 1}))
	d := newDaemon(t, nil)
	d.join(w, false)
	done(t, d.install(akapi.InstallRequest{ID: id}))

	w.now = w.now.Add(time.Minute)
	must(t, pack.Yank(w.reg, id, "1.0", format.Text{"en": "Broken"}, w.now))
	w.publish(w.release(app{name: "hello", version: "2.0", seq: 2}))
	_, err := d.s.Refresh(background, w.registryID)
	must(t, err)
	if rows, _ := d.s.Catalogue(background, akapi.Filter{Installed: true}); len(rows) != 1 || !slices.Contains(rows[0].Marks, "yanked") {
		t.Fatalf("before the removal, 1.0 yanked: %+v", rows)
	}
	before, err := os.ReadFile(filepath.Join(w.reg, "index.json"))
	must(t, err)
	_, previous, err := format.ParseIndex(before)
	must(t, err)

	removed, err := pack.RemoveVersion(w.reg, id, "1.0", pack.RemoveOptions{})
	must(t, err)
	if removed.Version != "1.0" || len(removed.Files) == 0 || removed.AppGone {
		t.Fatalf("removed: %+v", removed)
	}
	if _, err := os.Stat(filepath.Join(w.reg, "files", "example.com", "hello", "1.0")); !os.IsNotExist(err) {
		t.Fatalf("1.0's hosted files left: %v", err)
	}
	w.now = w.now.Add(time.Minute)
	w.build()
	after, err := os.ReadFile(filepath.Join(w.reg, "index.json"))
	must(t, err)
	_, next, err := format.ParseIndex(after)
	must(t, err)
	if next.Serial <= previous.Serial || len(next.Yanked) != 0 {
		t.Fatalf("the next index: serial %d after %d, yanked %+v", next.Serial, previous.Serial, next.Yanked)
	}
	_, err = d.s.Refresh(background, w.registryID)
	must(t, err)
	rows, _ := d.s.Catalogue(background, akapi.Filter{Installed: true})
	if len(rows) != 1 || rows[0].Active != "1.0" || rows[0].Latest != "2.0" || !rows[0].Update || slices.Contains(rows[0].Marks, "yanked") {
		t.Fatalf("the installed 1.0 after its removal: %+v", rows)
	}
	details, err := d.s.App(background, id)
	must(t, err)
	var states []string
	for _, version := range details.Versions {
		states = append(states, version.Version+":"+version.State)
		if version.Version == "1.0" && version.Yanked {
			t.Fatalf("1.0 shown withdrawn: %+v", version)
		}
	}
	if !slices.Contains(states, "1.0:active") || !slices.Contains(states, "2.0:available") {
		t.Fatalf("the versions: %v", states)
	}

	// an older index is still a rollback
	must(t, os.WriteFile(filepath.Join(w.reg, "index.json"), before, 0o644))
	if _, err := d.s.Refresh(background, w.registryID); err == nil || !strings.Contains(err.Error(), "rollback") {
		t.Fatalf("the index from before the removal accepted: %v", err)
	}
	must(t, os.WriteFile(filepath.Join(w.reg, "index.json"), after, 0o644))

	// the update to 2.0 still works
	jobs, err := d.s.Update(background, akapi.UpdateRequest{IDs: []string{id}})
	must(t, err)
	done(t, d.wait(jobs[0], nil))

	// the only release left in stable: refused, then forced (the app gone)
	if _, err := pack.RemoveVersion(w.reg, id, "2.0", pack.RemoveOptions{}); err == nil || !strings.Contains(err.Error(), "only release left") {
		t.Fatalf("the only release removed without --force: %v", err)
	}
	removed, err = pack.RemoveVersion(w.reg, id, "2.0", pack.RemoveOptions{Force: true})
	must(t, err)
	if !removed.AppGone {
		t.Fatalf("the last release removed, the app kept: %+v", removed)
	}
	if _, err := os.Stat(filepath.Join(w.reg, "apps", "example.com", "hello.json")); !os.IsNotExist(err) {
		t.Fatalf("the app's manifest left: %v", err)
	}
	w.now = w.now.Add(time.Minute)
	w.build()
	_, err = d.s.Refresh(background, w.registryID)
	must(t, err)
	if rows, _ := d.s.Catalogue(background, akapi.Filter{Installed: true}); len(rows) != 1 || rows[0].Active != "2.0" {
		t.Fatalf("the installed 2.0 after its app left the registry: %+v", rows)
	}
}

// TestUIsAndLibraries: the rows carry the app's UIs (its commands' ui
// roles, in Run's order) before and after the install; a release's system
// library missing here is in the row with this system's command, the
// install is refused with the same words, and once the library is there
// Retry (the install again) installs (spec 2.3, 5.1; the owner,
// 2026-11-26).
func TestUIsAndLibraries(t *testing.T) {
	w := newWorld(t)
	library := map[string]any{"name": "libnothere", "file": "libnothere.so.9", "packages": map[string]string{"apt": "libnothere9", "pacman": "nothere"}}
	w.publish(w.release(app{name: "hello", version: "1.0", seq: 1, menu: true, uis: true}),
		w.release(app{name: "needy", version: "1.0", seq: 1, libraries: map[string]any{"linux": []any{library}}}))
	folder := t.TempDir()
	d := newDaemonWith(t, nil, func(options *service.Options) {
		options.Libraries = func() syslib.System {
			return syslib.System{GOOS: "linux", Folders: []string{folder}, Managers: []string{"apt", "pacman"}}
		}
	})
	d.join(w, true)
	rowOf := func(id string) akapi.Row {
		t.Helper()
		rows, err := d.s.Catalogue(background, akapi.Filter{})
		must(t, err)
		for _, row := range rows {
			if row.ID == id {
				return row
			}
		}
		t.Fatalf("no row %s", id)
		return akapi.Row{}
	}
	uis := func(row akapi.Row) string {
		var words []string
		for _, ui := range row.UIs {
			words = append(words, ui.Kind+"="+ui.Command)
		}
		return strings.Join(words, " ")
	}
	if got := uis(rowOf("example.com/hello")); got != "gui=hello tui=hello-tui wui=hello-wui" {
		t.Fatalf("hello's UIs before the install: %q", got)
	}
	done(t, d.install(akapi.InstallRequest{ID: "example.com/hello"}))
	if got := uis(rowOf("example.com/hello")); got != "gui=hello tui=hello-tui wui=hello-wui" {
		t.Fatalf("hello's UIs installed: %q", got)
	}
	if out := d.runs("example.com/hello", "hello-tui", d.home); !strings.Contains(out, "hello tui") {
		t.Fatalf("hello-tui: %q", out)
	}
	if row := rowOf("example.com/hello"); row.Needs != nil {
		t.Fatalf("hello needs: %+v", row.Needs)
	}

	needs := rowOf("example.com/needy").Needs
	want := "App needy needs libnothere (libnothere.so.9), which this system does not have. Install it with: sudo apt install libnothere9, then Retry."
	if needs == nil || needs.Command != "sudo apt install libnothere9" || needs.Text != want || len(needs.Files) != 1 || needs.Files[0] != "libnothere.so.9" {
		t.Fatalf("needy's needs: %+v", needs)
	}
	refusedWith(t, d.install(akapi.InstallRequest{ID: "example.com/needy"}), want)
	if len(rowOf("example.com/needy").Installed) != 0 {
		t.Fatal("installed although its library is missing")
	}
	must(t, os.WriteFile(filepath.Join(folder, "libnothere.so.9.1.0"), nil, 0o644))
	done(t, d.install(akapi.InstallRequest{ID: "example.com/needy"})) // Retry: looked for again
}
