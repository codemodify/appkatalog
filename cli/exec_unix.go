//go:build !windows

package main

import (
	"fmt"
	"os"
	"syscall"
)

// execute becomes the program; it returns only when exec fails.
func execute(program string, args []string) int {
	err := syscall.Exec(program, args, os.Environ())
	fmt.Fprintf(os.Stderr, "%s: %v\n", program, err)
	return 126
}
