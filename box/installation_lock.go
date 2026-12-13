package main

import (
	"fmt"
	"os"
	"path/filepath"
)

// withInstallationLock serializes changes to one installation across processes.
// Without it, two first launches can both see uv as missing and try to extract
// and rename the same executable. Readiness checks belong inside action so a
// waiting launcher sees the previous launcher's completed work.
func (b *Box) withInstallationLock(action func() error) error {
	// Prepare the parent directory even on first launch. Keep the lock beside
	// the installation so self remove cannot delete it while others wait.
	path := b.dedicatedFolder() + ".lock"
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return fmt.Errorf("create installation lock directory: %w", err)
	}

	// Reuse the same file. Replacing it would let new arrivals lock a different
	// file from processes already waiting on the old one.
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return fmt.Errorf("open installation lock: %w", err)
	}
	defer file.Close()

	// Wait for exclusive ownership before inspecting or changing the installation.
	if err := lockFile(file); err != nil {
		return fmt.Errorf("lock installation %s: %w", path, err)
	}

	// Closing the handle releases the lock on success, error or process exit.
	return action()
}
