package service

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	processes "goframework.io/system-process-all"
)

// StopRunning stops the processes running a program from folder (an app's
// folder, or one version's) before it is removed (the first-time-user
// gate, 2026-11-27: an app's daemon kept running from its deleted files
// after the app was removed, its data written again). This daemon's own
// user's only, unless it is the system daemon (an app installed for
// everyone); never this process. It returns how many it stopped; a test
// stands in for it.
var StopRunning = func(folder string, system bool) int {
	list, err := processes.List()
	if err != nil {
		return 0
	}
	// the folder as the system names a process's program: its links
	// resolved (macOS' /tmp is /private/tmp), and as given
	prefixes := []string{sameCase(filepath.Clean(folder) + string(filepath.Separator))}
	if resolved, err := filepath.EvalSymlinks(folder); err == nil {
		prefixes = append(prefixes, sameCase(filepath.Clean(resolved)+string(filepath.Separator)))
	}
	me, uid := os.Getpid(), fmt.Sprint(os.Getuid())
	count := 0
	for _, process := range list {
		if process.ID().PID == me {
			continue
		}
		info, err := process.Info()
		if err != nil {
			continue
		}
		program := programOf(info.Executable, info.Args)
		if program == "" || !underAny(sameCase(program), prefixes) {
			continue
		}
		if !system && runtime.GOOS != "windows" && info.UserID != "" && info.UserID != uid {
			continue
		}
		if process.Stop() == nil {
			count++
		}
	}
	return count
}

func sameCase(path string) string {
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.ToLower(path)
	}
	return path
}

// stopApp stops what runs from folder, said in the job.
func (thisRef *Service) stopApp(current *job, id, folder string) {
	if stopped := StopRunning(folder, thisRef.options.System); stopped > 0 {
		thisRef.jobs.note(current, fmt.Sprintf("stopped %d running program(s) of %s", stopped, id))
	}
}

func underAny(path string, prefixes []string) bool {
	for _, prefix := range prefixes {
		if strings.HasPrefix(path, prefix) {
			return true
		}
	}
	return false
}

// programOf is a process's program: its executable, else (a process that
// hides it, as secretvaultd does: not dumpable, so /proc/<pid>/exe does not
// read) its command line's first word when that is an absolute path.
func programOf(executable string, args []string) string {
	if executable != "" {
		return executable
	}
	if len(args) > 0 && filepath.IsAbs(args[0]) {
		return args[0]
	}
	return ""
}
