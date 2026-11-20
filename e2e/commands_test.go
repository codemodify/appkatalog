package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/codemodify/appkatalog/internal/sign"
)

// TestServerCommands checks appkatalog-fleet's and appkatalog-registry's
// command lines (cliflags): --version, help, bad usage (exit 2), a
// missing required flag, policy sign offline and curator-token.
func TestServerCommands(t *testing.T) {
	bins := programs(t)
	run := func(want int, program string, args ...string) string {
		t.Helper()
		command := exec.Command(filepath.Join(bins, program), args...)
		command.Env = []string{"HOME=" + t.TempDir(), "PATH=" + os.Getenv("PATH")}
		output, err := command.CombinedOutput()
		code := 0
		if exit, ok := err.(*exec.ExitError); ok {
			code = exit.ExitCode()
		} else if err != nil {
			t.Fatal(err)
		}
		if code != want {
			t.Fatalf("%s %s: exit %d, not %d:\n%s", program, strings.Join(args, " "), code, want, output)
		}
		return string(output)
	}
	if out := run(0, "appkatalog-fleet", "--version"); !strings.HasPrefix(out, "appkatalog-fleet ") {
		t.Fatalf("--version: %s", out)
	}
	if out := run(0, "appkatalog-fleet", "policy", "sign", "help"); !strings.Contains(out, "--policy") {
		t.Fatalf("help: %s", out)
	}
	run(2, "appkatalog-fleet", "machine")
	if out := run(0, "appkatalog-fleet", "machine", "help"); !strings.Contains(out, "<id>") {
		t.Fatalf("machine help: %s", out)
	}
	run(2, "appkatalog-fleet", "nonsense")
	run(2, "appkatalog-fleet", "policy", "sign", "--key", "k")

	secret, err := sign.Generate()
	must(t, err)
	keyFile := filepath.Join(t.TempDir(), "fleet.key")
	must(t, sign.WriteSecretFile(keyFile, secret))
	policyFile := filepath.Join(t.TempDir(), "policy.json")
	must(t, os.WriteFile(policyFile, []byte(`{"fleet":"acme-it","serial":1,"issued":"2026-01-01T00:00:00Z","expires":"2099-01-01T00:00:00Z","groups":{"*":{}}}`), 0o644))
	if out := run(0, "appkatalog-fleet", "policy", "sign", "--key", keyFile, "--policy", policyFile); !strings.Contains(out, `"signatures"`) {
		t.Fatalf("policy sign: %s", out)
	}

	if out := run(0, "appkatalog-registry", "--version"); !strings.HasPrefix(out, "appkatalog-registry ") {
		t.Fatalf("--version: %s", out)
	}
	if out := run(0, "appkatalog-registry", "curator-token", "--name", "alice"); !strings.Contains(out, `"alice": "`) {
		t.Fatalf("curator-token: %s", out)
	}
	run(2, "appkatalog-registry", "curator-token")
	run(2, "appkatalog-registry", "--nonsense")
}

// TestSystemDaemonWithoutHome: a service manager starts appkatalogd
// --system with no HOME (systemd's system units): it serves.
func TestSystemDaemonWithoutHome(t *testing.T) {
	bins := programs(t)
	socket := filepath.Join(shortTemp(t), "s.sock")
	command := exec.Command(filepath.Join(bins, "appkatalogd"), "--system", "--root", filepath.Join(t.TempDir(), "root"), "--socket", socket)
	command.Env = []string{"PATH=/usr/bin:/bin"}
	var output strings.Builder
	command.Stdout, command.Stderr = &output, &output
	must(t, command.Start())
	t.Cleanup(func() { command.Process.Kill(); command.Wait() })
	waitFor(t, "the system daemon's socket", func() bool { _, err := os.Stat(socket); return err == nil })
}

// shortTemp is a folder with a short path (a socket's path has at most
// 107 bytes), removed after.
func shortTemp(t *testing.T) string {
	folder, err := os.MkdirTemp("", "akst")
	must(t, err)
	t.Cleanup(func() { os.RemoveAll(folder) })
	return folder
}
