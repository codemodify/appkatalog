package e2e

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/codemodify/appkatalog/internal/pack"
)

// TestSelfUpdate is appkatalog updating itself (spec 1.1): appkatalog.net/
// appkatalog 0.2.0 in a registry, its commands appkatalog's programs (its
// appkatalogd a real daemon built at 0.2.0); the running 0.1.0 daemon
// installs it at its first refresh, stops and becomes the copy's
// appkatalogd (the same process), which serves; the 0.1.0 CLI hands off
// to the copy's appkatalog.
func TestSelfUpdate(t *testing.T) {
	if testing.Short() || runtime.GOOS != "linux" || (runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64") {
		t.Skip("builds a daemon for the fixture's linux platforms; reads /proc")
	}
	u := newUser(t)
	w := newWorldAs(t, "appkatalog.net") // App Katalog is appkatalog.net's (2026-12-03)
	w.release(app{name: "appkatalog", version: "0.1.5", seq: 1}) // the source made
	src := filepath.Join(w.dir, "src", "appkatalog")
	var source map[string]any
	data, _ := os.ReadFile(filepath.Join(src, pack.SourceFile))
	must(t, json.Unmarshal(data, &source))
	paths := map[string]string{"linux": "bin/appkatalogd", "freebsd": "bin/appkatalogd", "darwin": "bin/appkatalogd"}
	source["commands"] = append(source["commands"].([]any), map[string]any{"name": "appkatalogd", "path": paths})
	data, _ = json.MarshalIndent(source, "", "\t")
	must(t, os.WriteFile(filepath.Join(src, pack.SourceFile), data, 0o644))
	for _, platform := range []string{"linux-amd64", "linux-arm64", "freebsd-amd64", "darwin-arm64"} {
		program := filepath.Join(src, "dist", platform, "bin", "appkatalogd")
		if platform == "linux-"+runtime.GOARCH {
			build := exec.Command("go", "build", "-ldflags", "-X main.Version=0.2.0", "-o", program, "./daemon")
			build.Dir = ".."
			if output, err := build.CombinedOutput(); err != nil {
				t.Fatalf("the 0.2.0 daemon: %v\n%s", err, output)
			}
			continue
		}
		must(t, os.WriteFile(program, []byte("#!/bin/sh\nexit 1\n"), 0o755))
	}
	w.publish(w.release(app{name: "appkatalog", version: "0.2.0", seq: 2}))

	u.start()
	t.Cleanup(u.stop)
	u.ok(0, "", "appkatalog", "registry", "add", w.url, "--key", w.rootKey())
	u.ok(0, "", "appkatalog", "trust", "accept", w.publisherID, w.publisherKey())
	u.stop()
	u.start() // its first refresh: the update, then the restart
	pid := u.daemon.Process.Pid
	copyFolder := filepath.Join(u.home, ".appkatalog", "apps", "appkatalog.net", "appkatalog", "0.2.0")
	waitFor(t, "the daemon became the 0.2.0 copy's", func() bool {
		exe, _ := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid))
		return strings.HasPrefix(exe, copyFolder+string(filepath.Separator))
	})
	waitFor(t, "the 0.2.0 daemon serves", func() bool {
		connection, err := net.Dial("unix", filepath.Join(u.runtime, "appkatalog", "appkatalogd.sock"))
		if err == nil {
			connection.Close()
		}
		return err == nil
	})
	log, _ := os.ReadFile(filepath.Join(u.home, "appkatalogd.log"))
	if !strings.Contains(string(log), "restarting as the new version") {
		t.Fatalf("the daemon's log:\n%s", log)
	}
	// the 0.1.0 CLI (the programs' folder) becomes the copy's appkatalog: the fixture's script
	if output := u.ok(0, "", filepath.Join(u.bins, "appkatalog"), "list"); !strings.HasPrefix(output, "appkatalog 0.2.0 list") {
		t.Fatalf("the CLI did not hand off:\n%s", output)
	}
}
