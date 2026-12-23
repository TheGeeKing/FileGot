//go:build !windows

package main

import (
	"os"
	"os/exec"
)

func prepareInterrupt(*exec.Cmd) {}

func interrupt(command *exec.Cmd) error {
	return command.Process.Signal(os.Interrupt)
}
