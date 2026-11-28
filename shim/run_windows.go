//go:build windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"unsafe"
)

var (
	kernel32                 = syscall.NewLazyDLL("kernel32.dll")
	procCreateJobObject      = kernel32.NewProc("CreateJobObjectW")
	procSetInformationJob    = kernel32.NewProc("SetInformationJobObject")
	procAssignProcessToJob   = kernel32.NewProc("AssignProcessToJobObject")
	errJobObjectNotAvailable = errors.New("no job object")
)

const (
	jobObjectExtendedLimitInformation = 9
	jobObjectLimitKillOnJobClose      = 0x2000
	jobObjectLimitBreakawayOK         = 0x0800
	jobObjectLimitSilentBreakawayOK   = 0x1000
)

// jobObjectExtendedLimit is JOBOBJECT_EXTENDED_LIMIT_INFORMATION.
type jobObjectExtendedLimit struct {
	PerProcessUserTimeLimit int64
	PerJobUserTimeLimit     int64
	LimitFlags              uint32
	MinimumWorkingSetSize   uintptr
	MaximumWorkingSetSize   uintptr
	ActiveProcessLimit      uint32
	Affinity                uintptr
	PriorityClass           uint32
	SchedulingClass         uint32
	IoInfo                  [6]uint64
	ProcessMemoryLimit      uintptr
	JobMemoryLimit          uintptr
	PeakProcessMemoryUsed   uintptr
	PeakJobMemoryUsed       uintptr
}

// killOnClose is a job object whose processes end when its last handle
// closes: the shim's, when it ends, as exec on POSIX ends nothing but the
// program itself. Only the program is in it: what the program starts in
// its turn leaves it (silent breakaway), as on POSIX, so a WUI's server or
// a GUI's daemon outlives the command that started it, and so does the
// browser a WUI's "open" starts (the first-time-user gate, w11, 2026-11-27
// and 28: every WUI's server, then every browser, ended with the "open").
func killOnClose() (syscall.Handle, error) {
	if procCreateJobObject.Find() != nil {
		return 0, errJobObjectNotAvailable
	}
	job, _, err := procCreateJobObject.Call(0, 0)
	if job == 0 {
		return 0, err
	}
	limit := jobObjectExtendedLimit{LimitFlags: jobObjectLimitKillOnJobClose | jobObjectLimitBreakawayOK | jobObjectLimitSilentBreakawayOK}
	ok, _, err := procSetInformationJob.Call(job, jobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limit)), unsafe.Sizeof(limit))
	if ok == 0 {
		syscall.CloseHandle(syscall.Handle(job))
		return 0, err
	}
	return syscall.Handle(job), nil
}

// run starts the program as a child in the same console, waits for it,
// and returns its exit code; Ctrl+C reaches the child (the console sends
// it to both), and the shim ignores it.
func run(program string, args []string) int {
	signal.Ignore(os.Interrupt)
	child := exec.Command(program, args[1:]...)
	child.Args[0] = args[0]
	child.Stdin, child.Stdout, child.Stderr = os.Stdin, os.Stdout, os.Stderr
	job, jobErr := killOnClose()
	if err := child.Start(); err != nil {
		os.Stderr.WriteString(args[0] + ": " + program + ": " + err.Error() + "\n")
		return 126
	}
	if jobErr == nil {
		handle, err := syscall.OpenProcess(0x0001|0x0100, false, uint32(child.Process.Pid)) // PROCESS_TERMINATE | PROCESS_SET_QUOTA
		if err == nil {
			procAssignProcessToJob.Call(uintptr(job), uintptr(handle))
			syscall.CloseHandle(handle)
		}
	}
	err := child.Wait()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode()
	}
	if err != nil {
		os.Stderr.WriteString(args[0] + ": " + err.Error() + "\n")
		return 126
	}
	return 0
}
