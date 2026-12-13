package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// Run forwards args to the installed application script.
func (b *Box) Run(script string, args []string) (int, error) {
	executable, err := b.resolveScript(script)
	if err != nil {
		return 1, err
	}

	// Forward the application's exit status separately from launcher errors.
	code, err := b.runCommand(executable, args)
	if err != nil {
		return code, fmt.Errorf("failed to run command %s: %w", script, err)
	}

	return code, nil
}

// resolveScript lets Windows add .exe without searching PATH.
func (b *Box) resolveScript(script string) (string, error) {
	path := filepath.Join(b.uvToolBinDirPath(), script)
	executable, err := exec.LookPath(path)
	if err != nil {
		// A missing entry point can mean a wrong script name or a damaged installation.
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, exec.ErrNotFound) {
			return "", fmt.Errorf(
				"cannot find %q for package %q; check the configured script or the package installation: %w",
				script, b.PackageName, err,
			)
		}

		return "", fmt.Errorf("check script %q: %w", script, err)
	}

	return executable, nil
}

// RunUv forwards args to the box's own uv executable.
func (b *Box) RunUv(args []string) (int, error) {
	executable := b.InstalledUvExecutablePath()
	code, err := b.runCommand(executable, args)
	if err != nil {
		return code, fmt.Errorf("failed to run uv command %s: %w", executable, err)
	}
	return code, nil
}

// runCommand forwards the child's exit status, including nonzero codes.
// Only failures to start or wait for the process are launcher errors.
func (b *Box) runCommand(executable string, args []string) (int, error) {
	cmd := exec.Command(executable, args...)
	cmd.Env = b.commandsEnvironment()
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin

	err := cmd.Run()
	if err == nil {
		return 0, nil
	}

	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		return exitErr.ExitCode(), nil
	}
	return 1, err
}
