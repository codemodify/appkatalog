package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestUninstall is the first-time-user gate's last step (2026-11-27):
// App Katalog taken away for a person leaves nothing of it or of the apps
// in their home: `appkatalog uninstall` removes every app (its menu entry,
// shim, data), PATH's line in the shell profile, the folders, and stops the
// daemon; the app's data stays unless --data (a vault is never lost
// unasked); the OS package's removal is left to the system (its command said).
func TestUninstall(t *testing.T) {
	u := newUser(t)
	w := newWorld(t)
	w.publish(w.release(app{name: "hello", version: "1.0", seq: 1, menu: true}))
	u.start()
	u.ok(0, "", "appkatalog", "setup", "--no-service")
	u.ok(0, "", "appkatalog", "registry", "add", w.url, "--key", w.rootKey())
	u.ok(0, "", "appkatalog", "install", "hello")
	menu := filepath.Join(u.home, ".local", "share", "applications", "appkatalog-example-com-hello-hello.desktop")
	if _, err := os.Stat(menu); err != nil {
		t.Fatalf("no menu entry before: %v", err)
	}
	// the app's data (a vault, say) as its manifest names it: kept unless --data
	data := filepath.Join(u.home, ".config", "hello")
	must(t, os.MkdirAll(data, 0o700))
	must(t, os.WriteFile(filepath.Join(data, "vault"), []byte("mine"), 0o600))
	profile, _ := os.ReadFile(filepath.Join(u.home, ".profile"))
	if !strings.Contains(string(profile), ".appkatalog") {
		t.Fatalf("setup put no PATH line in ~/.profile:\n%s", profile)
	}

	output := u.ok(0, "", "appkatalog", "uninstall")
	if !strings.Contains(output, "removed example.com/hello") {
		t.Fatalf("uninstall did not remove the app:\n%s", output)
	}
	for _, left := range []string{".appkatalog", filepath.Join(".data", "appkatalog"), filepath.Join(".config", "appkatalog"), menu} {
		if !filepath.IsAbs(left) {
			left = filepath.Join(u.home, left)
		}
		if _, err := os.Lstat(left); err == nil {
			t.Errorf("left after uninstall: %s", left)
		}
	}
	if got, err := os.ReadFile(filepath.Join(data, "vault")); err != nil || string(got) != "mine" {
		t.Errorf("uninstall without --data took the app's data: %v", err)
	}
	if profile, _ := os.ReadFile(filepath.Join(u.home, ".profile")); strings.Contains(string(profile), ".appkatalog") {
		t.Errorf("PATH's line left in ~/.profile:\n%s", profile)
	}
	// the daemon was stopped (it ran from beside this CLI)
	ended := make(chan error, 1)
	go func() { ended <- u.daemon.Wait() }()
	select {
	case <-ended:
		u.daemon = nil
	case <-time.After(15 * time.Second):
		t.Errorf("appkatalogd still runs after uninstall")
	}
}

// TestUninstallData: with --data the apps' data goes too, as the person
// asked.
func TestUninstallData(t *testing.T) {
	u := newUser(t)
	w := newWorld(t)
	w.publish(w.release(app{name: "hello", version: "1.0", seq: 1}))
	u.start()
	u.ok(0, "", "appkatalog", "registry", "add", w.url, "--key", w.rootKey())
	u.ok(0, "", "appkatalog", "install", "hello")
	data := filepath.Join(u.home, ".config", "hello")
	must(t, os.MkdirAll(data, 0o700))
	u.ok(0, "", "appkatalog", "uninstall", "--data")
	if _, err := os.Lstat(data); err == nil {
		t.Errorf("uninstall --data left the app's data %s", data)
	}
	u.daemon.Wait()
	u.daemon = nil
}
