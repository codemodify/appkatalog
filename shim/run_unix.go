//go:build !windows

package main

import (
	"os"
	"syscall"
)

// run becomes the program: exec, the same arguments (argv[0] kept), the
// same environment and folder. It returns only when exec fails.
func run(program string, args []string) int {
	err := syscall.Exec(program, args, os.Environ())
	os.Stderr.WriteString(args[0] + ": " + program + ": " + err.Error() + "\n")
	return 126
}
