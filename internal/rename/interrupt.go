package rename

import (
	"context"
	"fmt"
	"path/filepath"
)

// WithContext returns a manager for the same history whose operations roll back
// once ctx is done, unless every file has been renamed by then.
func (manager *Manager) WithContext(ctx context.Context) *Manager {
	bound := *manager
	bound.ctx = ctx
	return &bound
}

func (manager *Manager) cancelled() error {
	if manager.ctx == nil {
		return nil
	}
	return manager.ctx.Err()
}

// InterruptedFile is a file of an interrupted operation.
type InterruptedFile struct {
	// Original is where Recover puts the file, and Current where it is now. Current
	// is empty for a file that no longer exists, which Recover passes over.
	Original string
	Current  string
	// Problem says why Recover cannot put the file back now.
	Problem string
}

// Interrupted reports whether an operation was interrupted, and lists its files.
func (manager *Manager) Interrupted() (files []InterruptedFile, pending bool, err error) {
	stored, err := manager.loadIdle()
	if err != nil {
		return nil, false, fmt.Errorf("load rename history: %w", err)
	}
	if stored.Pending == nil {
		return nil, false, nil
	}
	leaving := make(map[string]bool)
	for _, operation := range stored.Pending.Ops {
		file := InterruptedFile{Original: operation.From}
		switch {
		case exists(operation.Temp):
			file.Current = operation.Temp
		case operation.Placed && exists(operation.To):
			file.Current = operation.To
			leaving[pathKey(operation.To)] = true
		case !operation.Placed && exists(operation.From):
			file.Current = operation.From
		case unreachable(operation):
			file.Problem = "its folder is not available; reconnect its drive: " + filepath.Dir(operation.From)
		}
		files = append(files, file)
	}
	for index, file := range files {
		// A name may be held by another of the files, which gives it back.
		if file.Current != "" && file.Current != file.Original &&
			!leaving[pathKey(file.Original)] && exists(file.Original) {
			files[index].Problem = "the original name is taken: " + filepath.Base(file.Original)
		}
	}
	return files, true, nil
}
