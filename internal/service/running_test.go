package service

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"time"
)

// TestStopRunning: an app's program running from its folder is stopped,
// the folder named through a link as macOS' /tmp is (/private/tmp), and a
// program elsewhere is left alone.
func TestStopRunning(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX: a copy of sleep")
	}
	sleep, err := exec.LookPath("sleep")
	if err != nil {
		t.Skip("no sleep")
	}
	data, err := os.ReadFile(sleep)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	real, other := filepath.Join(root, "real", "app", "bin"), filepath.Join(root, "other", "bin")
	for _, folder := range []string{real, other} {
		if err := os.MkdirAll(folder, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(folder, "sleepy"), data, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(root, "real"), filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	start := func(program string) *exec.Cmd {
		command := exec.Command(program, "30")
		if err := command.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { command.Process.Kill(); command.Wait() })
		return command
	}
	inApp := start(filepath.Join(real, "sleepy"))
	elsewhere := start(filepath.Join(other, "sleepy"))
	ended := make(chan struct{})
	go func() { inApp.Wait(); close(ended) }()
	time.Sleep(200 * time.Millisecond)

	if stopped := StopRunning(filepath.Join(root, "link", "app"), false); stopped != 1 {
		t.Fatalf("stopped %d, want 1", stopped)
	}
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Fatal("the app's program still runs")
	}
	if err := elsewhere.Process.Signal(syscall.Signal(0)); err != nil {
		t.Fatalf("the program outside the app's folder was stopped: %v", err)
	}
}

// TestProgramOf: a process that hides its executable (not dumpable) is
// known by its command line's absolute first word, never a bare name.
func TestProgramOf(t *testing.T) {
	for _, each := range []struct {
		executable string
		args       []string
		want       string
	}{
		{"/a/b/x", []string{"/c/y"}, "/a/b/x"},
		{"", []string{"/home/p/.appkatalog/apps/x/1/bin/xd", "serve"}, "/home/p/.appkatalog/apps/x/1/bin/xd"},
		{"", []string{"xd"}, ""},
		{"", nil, ""},
	} {
		if got := programOf(each.executable, each.args); got != each.want {
			t.Errorf("programOf(%q, %q) = %q, want %q", each.executable, each.args, got, each.want)
		}
	}
}
