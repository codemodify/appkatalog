package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/codemodify/appkatalog/internal/launch"
)

// programs are appkatalog's programs, built once for the tests.
var (
	buildOnce sync.Once
	binDir    string
	buildErr  error
)

func programs(t testing.TB) string {
	t.Helper()
	buildOnce.Do(func() {
		binDir, buildErr = os.MkdirTemp("", "appkatalog-bin-")
		if buildErr != nil {
			return
		}
		for name, pkg := range map[string]string{"appkatalogd": "./daemon", "appkatalog": "./cli", "appkatalog-shim": "./shim", "appkatalog-packager": "./packager", "appkatalog-wui": "./wui", "appkatalog-registry": "./registry", "appkatalog-fleet": "./fleet"} {
			command := exec.Command("go", "build", "-o", filepath.Join(binDir, name), pkg)
			command.Dir = ".."
			if output, err := command.CombinedOutput(); err != nil {
				buildErr = fmt.Errorf("go build %s: %v\n%s", pkg, err, output)
				return
			}
		}
		// appk: the same CLI under a second name
		buildErr = os.Link(filepath.Join(binDir, "appkatalog"), filepath.Join(binDir, "appk"))
	})
	if buildErr != nil {
		t.Fatal(buildErr)
	}
	return binDir
}

func TestMain(m *testing.M) {
	code := m.Run()
	if binDir != "" {
		os.RemoveAll(binDir)
	}
	os.Exit(code)
}

// user is a person on the machine: a fresh home, a runtime folder, the
// daemon running for them, and a transcript of what they ran.
type user struct {
	t          *testing.T
	bins, home string
	runtime    string
	daemon     *exec.Cmd
	transcript bytes.Buffer
}

func newUser(t *testing.T) *user {
	if runtime.GOOS == "windows" {
		t.Skip("the smoke's host part runs on POSIX hosts")
	}
	u := &user{t: t, bins: programs(t), home: t.TempDir()}
	var err error
	// a short runtime folder: a socket's path has at most 107 bytes
	u.runtime, err = os.MkdirTemp("", "akrt")
	must(t, err)
	os.Chmod(u.runtime, 0o700)
	t.Cleanup(func() {
		u.stop()
		os.RemoveAll(u.runtime)
		if out := os.Getenv("SMOKE_OUT"); out != "" {
			os.MkdirAll(out, 0o755)
			os.WriteFile(filepath.Join(out, strings.ReplaceAll(t.Name(), "/", "-")+".txt"), u.transcript.Bytes(), 0o644)
		}
	})
	return u
}

// env is the user's environment: nothing of the host's session.
func (thisRef *user) env() []string {
	return []string{"HOME=" + thisRef.home, "XDG_RUNTIME_DIR=" + thisRef.runtime, "XDG_DATA_HOME=" + filepath.Join(thisRef.home, ".local", "share"),
		"XDG_CONFIG_HOME=" + filepath.Join(thisRef.home, ".config"), "PATH=" + filepath.Join(thisRef.home, ".appkatalog", "bin") + ":" + thisRef.bins + ":/usr/bin:/bin",
		"DBUS_SESSION_BUS_ADDRESS=unix:path=/nonexistent", "LANG=C.UTF-8",
		// no network: every https request goes to a dead proxy
		"HTTPS_PROXY=http://127.0.0.1:9", "HTTP_PROXY=http://127.0.0.1:9", "NO_PROXY="}
}

func (thisRef *user) start() {
	thisRef.daemon = exec.Command(filepath.Join(thisRef.bins, "appkatalogd"))
	thisRef.daemon.Env = thisRef.env()
	log, err := os.Create(filepath.Join(thisRef.home, "appkatalogd.log"))
	must(thisRef.t, err)
	thisRef.daemon.Stdout, thisRef.daemon.Stderr = log, log
	must(thisRef.t, thisRef.daemon.Start())
	socket := filepath.Join(thisRef.runtime, "appkatalog", "appkatalogd.sock")
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if _, err := os.Stat(socket); err == nil {
			return
		}
	}
	data, _ := os.ReadFile(log.Name())
	thisRef.t.Fatalf("appkatalogd did not start:\n%s", data)
}

func (thisRef *user) stop() {
	if thisRef.daemon != nil && thisRef.daemon.Process != nil {
		thisRef.daemon.Process.Signal(os.Interrupt)
		done := make(chan struct{})
		go func() { thisRef.daemon.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			thisRef.daemon.Process.Kill()
		}
		thisRef.daemon = nil
	}
}

// run runs a program as the user in dir, and gives its output and exit
// code.
func (thisRef *user) run(dir, program string, args ...string) (string, int) {
	thisRef.t.Helper()
	path := program
	if !filepath.IsAbs(program) {
		// the user's PATH: the shims first, then the programs
		for _, folder := range []string{filepath.Join(thisRef.home, ".appkatalog", "bin"), thisRef.bins} {
			if _, err := os.Stat(filepath.Join(folder, program)); err == nil {
				path = filepath.Join(folder, program)
				break
			}
		}
	}
	command := exec.Command(path, args...)
	command.Env, command.Dir = thisRef.env(), dir
	if dir == "" {
		command.Dir = thisRef.home
	}
	var output bytes.Buffer
	command.Stdout, command.Stderr = &output, &output
	err := command.Run()
	code := 0
	if exit, ok := err.(*exec.ExitError); ok {
		code = exit.ExitCode()
	} else if err != nil {
		thisRef.t.Fatalf("%s: %v", program, err)
	}
	fmt.Fprintf(&thisRef.transcript, "$ %s %s\n%s(exit %d)\n\n", program, strings.Join(args, " "), output.String(), code)
	return output.String(), code
}

// ok runs a program and fails the test unless it exits with want.
func (thisRef *user) ok(want int, dir, program string, args ...string) string {
	thisRef.t.Helper()
	output, code := thisRef.run(dir, program, args...)
	if code != want {
		thisRef.t.Fatalf("%s %s: exit %d, want %d:\n%s", program, strings.Join(args, " "), code, want, output)
	}
	return output
}

// TestSmoke is the smoke's host part (the pre-try gate): a local static
// registry made with appkatalog-packager, the daemon, the CLI (and appk)
// installing, updating, switching, pinning and removing a fixture app
// that runs through its shim; then the attacks the CLI must refuse.
func TestSmoke(t *testing.T) {
	u := newUser(t)
	w := newWorld(t)
	w.publish(w.release(app{name: "hello", version: "1.0", seq: 1, menu: true}))
	u.start()
	id := "example.com/hello"

	u.ok(0, "", "appkatalog", "registry", "add", w.url, "--key", w.rootKey())
	list := u.ok(0, "", "appkatalog", "list")
	if !strings.Contains(list, id) || !strings.Contains(list, "not installed") {
		t.Fatalf("the list:\n%s", list)
	}
	// offline (the proxy is dead): the proof location is out of reach, so
	// the keys the registry vouches for are pinned; trust accept by hand
	// stays an extra
	u.ok(0, "", "appkatalog", "install", "hello")
	if trust := u.ok(0, "", "appk", "trust", "list"); !strings.Contains(trust, "vouched by "+w.registryID) {
		t.Fatalf("the trust list:\n%s", trust)
	}
	u.ok(0, "", "appk", "trust", "accept", w.publisherID, w.publisherKey())
	u.ok(3, "", "appkatalog", "install", id)
	if output := u.ok(0, "", "hello", "world"); strings.TrimSpace(output) != "hello 1.0 world" {
		t.Fatalf("the shim runs %q", output)
	}
	desktopFile := filepath.Join(u.home, ".local", "share", "applications", "appkatalog-example-com-hello-hello.desktop")
	if data, err := os.ReadFile(desktopFile); err != nil || !strings.Contains(string(data), "Exec=\""+filepath.Join(u.home, ".appkatalog", "bin", "hello")+"\"") {
		t.Fatalf("the menu entry: %v\n%s", err, data)
	}

	// an update, then the swap back
	w.now = w.now.Add(time.Minute)
	w.publish(w.release(app{name: "hello", version: "2.0", seq: 2, menu: true}))
	u.ok(0, "", "appkatalog", "registry", "refresh")
	if updates := u.ok(0, "", "appkatalog", "list", "--updates", "--json"); !strings.Contains(updates, `"latest": "2.0"`) {
		t.Fatalf("the updates:\n%s", updates)
	}
	u.ok(0, "", "appkatalog", "update", "--all")
	if output := u.ok(0, "", "hello"); strings.TrimSpace(output) != "hello 2.0" {
		t.Fatalf("after the update the shim runs %q", output)
	}
	if output := u.ok(0, "", "appkatalog", "use", "hello", "1.0"); !strings.Contains(output, "held") {
		t.Fatalf("use of an older version: %s", output)
	}
	if output := u.ok(0, "", "hello"); strings.TrimSpace(output) != "hello 1.0" {
		t.Fatalf("after the swap the shim runs %q", output)
	}
	u.ok(0, "", "appkatalog", "use", "hello", "2.0")
	u.ok(0, "", "appkatalog", "policy", "hello", "notify")

	// a folder pin
	site := filepath.Join(u.home, "site", "inner")
	must(t, os.MkdirAll(site, 0o755))
	u.ok(0, "", "appkatalog", "pin", "hello", "1.0", "--dir", filepath.Dir(site))
	if output := u.ok(0, site, "hello"); strings.TrimSpace(output) != "hello 1.0" {
		t.Fatalf("in the pinned folder the shim runs %q", output)
	}
	if output := u.ok(0, "", "hello"); strings.TrimSpace(output) != "hello 2.0" {
		t.Fatalf("outside it the shim runs %q", output)
	}
	if output := u.ok(0, site, "appkatalog", "run", id); strings.TrimSpace(output) != "hello 1.0" {
		t.Fatalf("run in the pinned folder: %q", output)
	}
	command := exec.Command(filepath.Join(u.home, ".appkatalog", "bin", "hello"))
	command.Env, command.Dir = append(u.env(), "APPKATALOG_PINS=off"), site
	if output, err := command.CombinedOutput(); err != nil || strings.TrimSpace(string(output)) != "hello 2.0" {
		t.Fatalf("APPKATALOG_PINS=off: %q %v", output, err)
	}
	pinFile := filepath.Join(filepath.Dir(site), launch.PinFile)
	must(t, os.WriteFile(pinFile, []byte("# pinned by hand\nexample.com/hello 0.9\n"), 0o644))
	output, code := u.run(site, "hello")
	if code != 127 || !strings.Contains(output, "appkatalog install example.com/hello@0.9") {
		t.Fatalf("a pinned version not installed: exit %d: %s", code, output)
	}
	u.ok(0, "", "appkatalog", "unpin", "hello", "--dir", filepath.Dir(site))
	if data, _ := os.ReadFile(pinFile); string(data) != "# pinned by hand\n" {
		t.Fatalf("the pin file after unpin: %q", data)
	}

	// remove a version, then the app and its data
	u.ok(0, "", "appkatalog", "remove", "hello@1.0")
	data := filepath.Join(u.home, ".config", "hello")
	must(t, os.MkdirAll(data, 0o755))
	u.ok(0, "", "appkatalog", "remove", id, "--data")
	for _, path := range []string{data, desktopFile, filepath.Join(u.home, ".appkatalog", "bin", "hello"), filepath.Join(u.home, ".appkatalog", "apps", "example.com")} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("%s stays after remove: %v", path, err)
		}
	}

	// the attacks the CLI refuses (exit 4), each leaving nothing behind
	w.rewriteManifest(id, func(text string) string { return strings.ReplaceAll(text, `"bin/hello"`, `"bin/sh"`) })
	u.ok(0, "", "appkatalog", "registry", "refresh")
	if output := u.ok(4, "", "appkatalog", "install", id); !strings.Contains(output, "does not verify") {
		t.Fatalf("a changed release record: %s", output)
	}
	old, err := os.ReadFile(filepath.Join(w.reg, "index.json"))
	must(t, err)
	w.now = w.now.Add(time.Minute)
	w.build()
	u.ok(0, "", "appkatalog", "registry", "refresh")
	must(t, os.WriteFile(filepath.Join(w.reg, "index.json"), old, 0o644))
	if output := u.ok(1, "", "appkatalog", "registry", "refresh"); !strings.Contains(output, "rollback") {
		t.Fatalf("a rolled-back index: %s", output)
	}
	w.now = w.now.Add(time.Minute)
	w.build()
	u.ok(0, "", "appkatalog", "registry", "refresh")
	archives, _ := filepath.Glob(filepath.Join(w.reg, "files", "example.com", "hello", "2.0", "*linux-amd64*"))
	for _, path := range archives {
		bytes, _ := os.ReadFile(path)
		bytes[len(bytes)/2] ^= 0xff
		os.WriteFile(path, bytes, 0o644)
	}
	u.ok(0, "", "appkatalog", "cache", "clear") // the good archive is cached from the update
	if runtime.GOARCH == "amd64" {
		if output := u.ok(4, "", "appkatalog", "install", id+"@2.0"); !strings.Contains(output, "signed") {
			t.Fatalf("a changed archive: %s", output)
		}
	}
	archive := craftedArchive(t, []entry{{name: "bin/", kind: '5'}, {name: "bin/evil", kind: '0', body: "#!/bin/sh\n"}, {name: "bin/escape", kind: '2', target: "../../../../../../etc/passwd"}})
	w.publish(w.crafted("evil", "1.0", 1, archive, 100, ""))
	u.ok(0, "", "appkatalog", "registry", "refresh")
	if runtime.GOARCH == "amd64" {
		u.ok(4, "", "appkatalog", "install", "example.com/evil")
	}
	jobs := u.ok(0, "", "appkatalog", "jobs", "--json")
	var listed struct{ Jobs []struct{ Phase string } }
	must(t, json.Unmarshal([]byte(jobs), &listed))
	if entries, _ := os.ReadDir(filepath.Join(u.home, ".appkatalog", "staging")); len(entries) > 0 {
		t.Fatalf("staging holds %d entries", len(entries))
	}
	// doctor: PATH is not set for new sessions in a test's home (setup was
	// not run), so it says so and exits 1
	if output, _ := u.run("", "appkatalog", "doctor"); !strings.Contains(output, "PATH (new sessions)") || !strings.Contains(output, "registry test.example") {
		t.Fatalf("doctor: %s", output)
	}
}
