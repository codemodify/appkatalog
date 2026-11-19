//go:build !windows

package selfupdate

import (
	"os"
	"syscall"
)

// become execs the program: the same process, environment and folder. It
// returns only when exec fails.
func become(program string, args []string) int {
	err := syscall.Exec(program, args, os.Environ())
	os.Stderr.WriteString(program + ": " + err.Error() + "\n")
	return 126
}
