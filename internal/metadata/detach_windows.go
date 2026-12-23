package metadata

import (
	"os/exec"
	"syscall"
)

// detach keeps Ctrl+C in the terminal from stopping command, which may be
// editing a file in place.
func detach(command *exec.Cmd) {
	command.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
}
