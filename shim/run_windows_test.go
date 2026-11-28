//go:build windows

package main

import (
	"os/exec"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// TestJobLetsADetachedChildLeave: the shim's job kills the program in it
// when it closes; what the program starts leaves it (silent breakaway): a
// WUI's server, a GUI's daemon, the browser a WUI opens.
func TestJobLetsADetachedChildLeave(t *testing.T) {
	job, err := killOnClose()
	if err != nil {
		t.Fatal(err)
	}
	var limit jobObjectExtendedLimit
	query := kernel32.NewProc("QueryInformationJobObject")
	if ok, _, err := query.Call(uintptr(job), jobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limit)), unsafe.Sizeof(limit), 0); ok == 0 {
		t.Fatal(err)
	}
	if limit.LimitFlags&jobObjectLimitKillOnJobClose == 0 || limit.LimitFlags&jobObjectLimitSilentBreakawayOK == 0 {
		t.Fatalf("job limits %#x: want kill on close and the program's own children out of it", limit.LimitFlags)
	}
	// a child put in the job, then the job closed: the child ends
	child := exec.Command("cmd.exe", "/c", "ping -n 30 127.0.0.1 >nul")
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	handle, err := syscall.OpenProcess(0x0001|0x0100, false, uint32(child.Process.Pid))
	if err != nil {
		t.Fatal(err)
	}
	procAssignProcessToJob.Call(uintptr(job), uintptr(handle))
	syscall.CloseHandle(handle)
	syscall.CloseHandle(job)
	done := make(chan error, 1)
	go func() { done <- child.Wait() }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		child.Process.Kill()
		t.Fatal("the child outlived the closed job")
	}
}
