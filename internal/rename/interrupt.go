package rename

import (
	"context"
	"fmt"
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

// Interrupted reports whether an operation was interrupted, and lists for each
// of its files where it is now and where Recover puts it.
func (manager *Manager) Interrupted() (operations []Operation, pending bool, err error) {
	stored, err := manager.loadIdle()
	if err != nil {
		return nil, false, fmt.Errorf("load rename history: %w", err)
	}
	if stored.Pending == nil {
		return nil, false, nil
	}
	for _, operation := range stored.Pending.Ops {
		current := operation.From
		switch {
		case exists(operation.Temp):
			current = operation.Temp
		case operation.Placed && exists(operation.To):
			current = operation.To
		}
		operations = append(operations, Operation{From: current, To: operation.From})
	}
	return operations, true, nil
}
