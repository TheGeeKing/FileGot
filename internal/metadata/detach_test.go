package metadata

import (
	"os/exec"
	"testing"
)

// Ctrl+C in a terminal reaches the whole process group. A tool stopped while it
// edits a file in place would damage it.
func TestToolsDoNotReceiveTheTerminalsInterrupt(t *testing.T) {
	command := exec.Command("mkvpropedit")
	detach(command)
	if command.SysProcAttr == nil {
		t.Fatal("the tool stays in the process group of the terminal")
	}
}
