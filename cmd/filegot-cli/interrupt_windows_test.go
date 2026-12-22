package main

import (
	"os/exec"
	"syscall"
)

func prepareInterrupt(command *exec.Cmd) {
	command.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
}

// interrupt sends Ctrl+Break, the only one of the two that can be sent to a
// single process group. Go reports both as os.Interrupt.
func interrupt(command *exec.Cmd) error {
	generate := syscall.NewLazyDLL("kernel32.dll").NewProc("GenerateConsoleCtrlEvent")
	if sent, _, err := generate.Call(syscall.CTRL_BREAK_EVENT, uintptr(command.Process.Pid)); sent == 0 {
		return err
	}
	return nil
}
