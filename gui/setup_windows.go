package main

import (
	"os/exec"
	"syscall"
)

// quiet runs the CLI with no console window of its own (CREATE_NO_WINDOW):
// the GUI's first start shows only its window.
func quiet(command *exec.Cmd) {
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}
