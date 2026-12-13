package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// scriptMissing reports confirmed absence separately from lookup failures.
// Only a missing local entry point is eligible for a destructive reset.
func (b *Box) scriptMissing(script string) (bool, error) {
	// Preserve working script paths, but never reset for an ambiguous path.
	_, lookupErr := b.resolveScript(script)
	if lookupErr == nil {
		return false, nil
	}
	if !filepath.IsLocal(script) || filepath.Base(script) != script {
		return false, lookupErr
	}

	// Unix preserves the underlying stat error. Windows may instead report
	// a generic lookup failure while trying executable extensions.
	windowsNotFound := runtime.GOOS == "windows" && errors.Is(lookupErr, exec.ErrNotFound)
	if !errors.Is(lookupErr, os.ErrNotExist) && !windowsNotFound {
		return false, lookupErr
	}
	if runtime.GOOS != "windows" {
		return true, nil
	}

	// Check for inaccessible Windows candidates before declaring absence.
	entries, err := os.ReadDir(b.uvToolBinDirPath())
	if errors.Is(err, os.ErrNotExist) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("inspect script directory: %w", err)
	}

	for _, entry := range entries {
		name := entry.Name()
		base := strings.TrimSuffix(name, filepath.Ext(name))
		if strings.EqualFold(name, script) || strings.EqualFold(base, script) {
			return false, fmt.Errorf("cannot resolve existing entry %q: %w", name, lookupErr)
		}
	}

	return true, nil
}

// resetDamagedInstallation runs under the installation lock. The identifier
// includes the script, so a typo can cost at most one reset across launches.
func (b *Box) resetDamagedInstallation() (bool, error) {
	// Only remove a single dedicated directory directly below the uvbox home.
	id := b.InstallationIdentifier
	if !filepath.IsLocal(id) || filepath.Base(id) != id || id == "." {
		return false, fmt.Errorf("unsafe installation identifier %q", id)
	}

	// Reserve the attempt beside the lock before touching the installation.
	// A later launch can still finish normal setup after a failed download.
	if err := os.Mkdir(b.dedicatedFolder()+".recovery", 0700); err != nil {
		if errors.Is(err, os.ErrExist) {
			return false, nil
		}
		return false, fmt.Errorf("record recovery attempt: %w", err)
	}

	// Recreate the environment from the same embedded configuration.
	logger.Warn("Missing application script; reinstalling", logger.Args("package", b.PackageName))
	if err := b.Uninstall(); err != nil {
		return false, fmt.Errorf("remove damaged environment: %w", err)
	}
	if err := ensureBoxInstalled(b); err != nil {
		return false, fmt.Errorf("recreate environment: %w", err)
	}

	return true, nil
}

// verifyInstallation clears the retry guard only after the script resolves.
func (b *Box) verifyInstallation(script string) error {
	if _, err := b.resolveScript(script); err != nil {
		return fmt.Errorf("verify installation: %w", err)
	}

	// A stale guard should not prevent a healthy application from running.
	err := os.Remove(b.dedicatedFolder() + ".recovery")
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		logger.Warn("Cannot clear recovery marker", logger.Args("error", err))
	}

	return nil
}
