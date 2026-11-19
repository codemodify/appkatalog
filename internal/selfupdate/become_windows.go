//go:build windows

package selfupdate

import (
	"errors"
	"os"
	"os/exec"
	"os/signal"
)

// become runs the program as a child in the same console and returns its
// exit code; Ctrl+C is left to it.
func become(program string, args []string) int {
	signal.Ignore(os.Interrupt)
	child := exec.Command(program, args[1:]...)
	child.Stdin, child.Stdout, child.Stderr = os.Stdin, os.Stdout, os.Stderr
	err := child.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode()
	}
	if err != nil {
		os.Stderr.WriteString(program + ": " + err.Error() + "\n")
		return 126
	}
	return 0
}
