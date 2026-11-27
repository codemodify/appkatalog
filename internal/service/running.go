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
	prefix := sameCase(filepath.Clean(folder) + string(filepath.Separator))
	me, uid := os.Getpid(), fmt.Sprint(os.Getuid())
	count := 0
	for _, process := range list {
		if process.ID().PID == me {
			continue
		}
		info, err := process.Info()
		if err != nil || info.Executable == "" || !strings.HasPrefix(sameCase(info.Executable), prefix) {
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
