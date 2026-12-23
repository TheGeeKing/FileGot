//go:build !windows

package rename

import (
	"errors"
	"path/filepath"
	"syscall"
	"testing"
)

func TestRenameWithoutLockSupport(t *testing.T) {
	t.Cleanup(func() { flock = syscall.Flock })
	for _, unsupported := range []error{syscall.ENOLCK, syscall.ENOTSUP, syscall.ENOSYS} {
		flock = func(int, int) error { return unsupported }
		root := t.TempDir()
		manager := NewManager(filepath.Join(t.TempDir(), "history.json"))
		applyFiles(t, manager, root, "a.mkv")
		assertFiles(t, root, map[string]string{"new a.mkv": "a.mkv"})
	}
	flock = func(int, int) error { return syscall.EIO }
	manager := NewManager(filepath.Join(t.TempDir(), "history.json"))
	if err := manager.Recover(); !errors.Is(err, syscall.EIO) {
		t.Fatalf("another failure of the lock is hidden: %v", err)
	}
}
