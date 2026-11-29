//go:build unix

package e2e

import (
	"bytes"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestInstallOutlivesItsConnection: the CLI follows an install whose
// connection to the daemon ends under it. Before, the CLI polled the closed
// connection for ever: a w11 gate run (2026-11-29) waited 3 hours on one
// install, the job's end never heard. Now it connects again and follows the
// job to its end (the daemon stalled past its pings: the machine stopped
// under load), or says the job is gone (the daemon restarted), in seconds.
// The job is held in its download by a FIFO in place of the archive: the
// file:// copy waits for its bytes.
func TestInstallOutlivesItsConnection(t *testing.T) {
	if testing.Short() {
		t.Skip("stalls the daemon for 12 s")
	}
	for _, restart := range []bool{false, true} {
		name := "stalled"
		if restart {
			name = "restarted"
		}
		t.Run(name, func(t *testing.T) {
			u := newUser(t)
			w := newWorld(t)
			w.publish(w.release(app{name: "hello", version: "1.0", seq: 1}))
			u.start()
			socket := "unix://" + filepath.Join(u.runtime, "appkatalog", "appkatalogd.sock")
			u.ok(0, "", "appkatalog", "--daemon", socket, "registry", "add", w.url, "--key", w.rootKey())

			// the archive becomes a FIFO; its bytes are written when the test says
			var archive string
			filepath.WalkDir(w.reg, func(path string, entry fs.DirEntry, err error) error {
				if err == nil && strings.HasSuffix(path, "linux-amd64.tar.xz") {
					archive = path
				}
				return err
			})
			if archive == "" {
				t.Fatal("no linux-amd64 archive in the registry")
			}
			data, err := os.ReadFile(archive)
			must(t, err)
			must(t, os.Remove(archive))
			must(t, syscall.Mkfifo(archive, 0o644))

			var output bytes.Buffer
			cli := exec.Command(filepath.Join(u.bins, "appkatalog"), "--daemon", socket, "install", "example.com/hello")
			cli.Env, cli.Dir, cli.Stdout, cli.Stderr = u.env(), u.home, &output, &output
			must(t, cli.Start())
			ended := make(chan error, 1)
			go func() { ended <- cli.Wait() }()
			t.Cleanup(func() { cli.Process.Kill() })
			// the job in its download, waiting on the FIFO
			for deadline := time.Now().Add(15 * time.Second); ; time.Sleep(100 * time.Millisecond) {
				jobs, _ := u.run("", "appkatalog", "--daemon", socket, "jobs")
				if strings.Contains(jobs, "download") {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("the install never reached its download:\n%s\n%s", jobs, output.String())
				}
			}

			if restart {
				// the daemon gone and another started: the job went with it
				u.daemon.Process.Kill()
				u.daemon.Wait()
				u.daemon = nil
				u.start()
				select {
				case err := <-ended:
					code := 0
					if exit, ok := err.(*exec.ExitError); ok {
						code = exit.ExitCode()
					}
					if code != 1 || !strings.Contains(output.String(), "it restarted, and the job ended with it") {
						t.Fatalf("after the daemon's restart: exit %d, want 1 and why:\n%s", code, output.String())
					}
				case <-time.After(60 * time.Second):
					t.Fatalf("the CLI still waits a minute after the daemon restarted:\n%s", output.String())
				}
				return
			}

			// the daemon stopped past its pings (5 s apart, 5 s to answer):
			// the CLI's connection ends; then it runs on and the bytes come
			must(t, u.daemon.Process.Signal(syscall.SIGSTOP))
			time.Sleep(12 * time.Second)
			must(t, u.daemon.Process.Signal(syscall.SIGCONT))
			fifo, err := os.OpenFile(archive, os.O_WRONLY, 0)
			must(t, err)
			fifo.Write(data)
			fifo.Close()
			select {
			case err := <-ended:
				if err != nil || !strings.Contains(output.String(), "Installed example.com/hello 1.0.") {
					t.Fatalf("after the stall: %v, want the install done:\n%s", err, output.String())
				}
			case <-time.After(60 * time.Second):
				t.Fatalf("the CLI still waits a minute after the job ended (it polls a closed connection):\n%s", output.String())
			}
			if got := u.ok(0, "", "hello", "world"); strings.TrimSpace(got) != "hello 1.0 world" {
				t.Fatalf("the shim runs %q", got)
			}
		})
	}
}
