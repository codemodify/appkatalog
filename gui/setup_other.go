//go:build !windows

package main

import "os/exec"

// quiet: nothing to hide outside Windows.
func quiet(*exec.Cmd) {}
