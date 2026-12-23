package media

import (
	"os/exec"
	"testing"
)

func init() {
	// Unlike symbolic links, junctions need no privilege, so they never skip.
	linkMakers["junction"] = func(t *testing.T, target, link string) {
		if output, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
			t.Fatalf("create junction: %v: %s", err, output)
		}
	}
}
