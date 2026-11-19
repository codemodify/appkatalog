package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestRemote is remote access end to end with the built programs (spec
// 4.4): off by default; turned on with a certificate the daemon makes;
// a token per client and role; another user's CLI (another home) reaching
// it with --daemon wss://, --token-file and --fingerprint; a view token
// reads and is refused installs, a manage token installs; a wrong
// fingerprint, a wrong token and a revoked one are refused; remote clients
// change neither remote access nor the fleet.
func TestRemote(t *testing.T) {
	u := newUser(t)
	w := newWorld(t)
	w.publish(w.release(app{name: "hello", version: "1.0", seq: 1}))
	u.start()
	u.ok(0, "", "appkatalog", "registry", "add", w.url, "--key", w.rootKey())
	u.ok(0, "", "appkatalog", "trust", "accept", w.publisherID, w.publisherKey())
	if status := u.ok(0, "", "appkatalog", "remote", "status"); !strings.Contains(status, "off") {
		t.Fatalf("remote access on by default:\n%s", status)
	}
	port := freePort(t)
	u.ok(0, "", "appkatalog", "remote", "enable", "--listen", fmt.Sprintf("127.0.0.1:%d", port))
	var status struct {
		On          bool   `json:"on"`
		Fingerprint string `json:"fingerprint"`
	}
	must(t, json.Unmarshal([]byte(u.ok(0, "", "appkatalog", "remote", "status", "--json")), &status))
	if !status.On || !strings.HasPrefix(status.Fingerprint, "sha256:") {
		t.Fatalf("the status: %+v", status)
	}
	token := func(name, role string) string {
		var made struct {
			Token string `json:"token"`
		}
		must(t, json.Unmarshal([]byte(u.ok(0, "", "appkatalog", "remote", "token", name, "--role", role, "--json")), &made))
		file := filepath.Join(t.TempDir(), name+".token")
		must(t, os.WriteFile(file, []byte(made.Token+"\n"), 0o600))
		return file
	}
	view, manage := token("viewer", "view"), token("admin", "manage")

	// another machine: a home of its own, the daemon reached over wss://
	other := newUser(t)
	address := fmt.Sprintf("wss://127.0.0.1:%d/clients", port)
	remote := func(want int, file, fingerprint string, args ...string) string {
		return other.ok(want, "", "appkatalog", append([]string{"--daemon", address, "--token-file", file, "--fingerprint", fingerprint}, args...)...)
	}
	waitFor(t, "the remote listener", func() bool {
		_, code := other.run("", "appkatalog", "--daemon", address, "--token-file", view, "--fingerprint", status.Fingerprint, "list")
		return code == 0
	})
	if list := remote(0, view, status.Fingerprint, "list"); !strings.Contains(list, "example.com/hello") {
		t.Fatalf("the remote list:\n%s", list)
	}
	if output := remote(1, view, status.Fingerprint, "install", "example.com/hello"); !strings.Contains(output, "view") {
		t.Fatalf("a view token installed:\n%s", output)
	}
	remote(0, manage, status.Fingerprint, "install", "example.com/hello")
	if list := u.ok(0, "", "appkatalog", "list", "--installed"); !strings.Contains(list, "1.0") {
		t.Fatalf("installed remotely:\n%s", list)
	}
	if output := remote(1, manage, status.Fingerprint, "remote", "token", "more", "--role", "manage"); !strings.Contains(output, "on the machine itself") {
		t.Fatalf("a remote client made a token:\n%s", output)
	}
	wrong := "sha256:" + strings.Repeat("0", 64)
	other.ok(5, "", "appkatalog", "--daemon", address, "--token-file", view, "--fingerprint", wrong, "list")
	bad := filepath.Join(t.TempDir(), "bad.token")
	must(t, os.WriteFile(bad, []byte("not-a-token"), 0o600))
	other.ok(5, "", "appkatalog", "--daemon", address, "--token-file", bad, "--fingerprint", status.Fingerprint, "list")
	u.ok(0, "", "appkatalog", "remote", "revoke", "viewer")
	other.ok(5, "", "appkatalog", "--daemon", address, "--token-file", view, "--fingerprint", status.Fingerprint, "list")
	u.ok(0, "", "appkatalog", "remote", "disable")
}
