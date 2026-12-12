package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func setupNfpmConfigurationFiles(temporaryDirectory, executableName string) (string, error) {
	// Copy the nfpm configuration file
	file, err := copyFileToFolder(Nfpm, "nfpm.yaml", temporaryDirectory)
	if err != nil {
		return "", fmt.Errorf("failed to copy nfpm configuration file to temporary directory: %w", err)
	}

	// Insert pre-remove script
	preRemoveScript := filepath.Join(temporaryDirectory, "pre_remove.sh")
	preRemoveScriptContent := fmt.Sprintf("#!/bin/sh\n%s self remove\n", executableName)
	if err := os.WriteFile(preRemoveScript, []byte(preRemoveScriptContent), 0755); err != nil {
		return "", fmt.Errorf("failed to write pre-remove script: %w", err)
	}

	return file, nil
}

func nfpmPkg(nfpmConfig, output, packager, temporaryDirectory string, environ []string) error {
	var outbuf, errbuf strings.Builder
	nfpmCmd := exec.Command("nfpm", "pkg", "--config", nfpmConfig, "--target", output, "--packager", packager)
	nfpmCmd.Dir = temporaryDirectory
	nfpmCmd.Stdout = &outbuf
	nfpmCmd.Stderr = &errbuf
	nfpmCmd.Env = environ
	if err := nfpmCmd.Run(); err != nil {
		return fmt.Errorf("failed to run nfpm command: %w\nstdout: %s\nstderr: %s", err, outbuf.String(), errbuf.String())
	}

	return nil
}

func nfpmEnvironmentVariables(builtExecutablePath, executableName, platform, arch, version string) []string {
	return append(
		os.Environ(),
		fmt.Sprintf("UVBOX_BUILT_EXECUTABLE=%s", builtExecutablePath),
		fmt.Sprintf("UVBOX_NAME=%s", executableName),
		fmt.Sprintf("UVBOX_PLATFORM=%s", platform),
		fmt.Sprintf("UVBOX_ARCH=%s", arch),
		fmt.Sprintf("UVBOX_VERSION=%s", version),
	)
}

func packageWithNfpm(packager, builtExecutablePath, executableName, platform, arch string) error {
	// Create a temporary working directory
	temporaryDirectory, err := os.MkdirTemp("", "uvbox-nfpm-")
	if err != nil {
		return fmt.Errorf("failed to create temporary directory for nfpm: %w", err)
	}
	defer removeTemporaryDirectory(temporaryDirectory)

	// Generate nfpm configuration file properly set
	nfpmConfig, err := setupNfpmConfigurationFiles(temporaryDirectory, executableName)
	if err != nil {
		return fmt.Errorf("failed to setup nfpm configuration file: %w", err)
	}

	// Get the output directory
	output, err := outputFolderAbsolutePath()
	if err != nil {
		return fmt.Errorf("failed to get output directory for nfpm: %w", err)
	}

	nfpmEnviron := nfpmEnvironmentVariables(builtExecutablePath, executableName, platform, arch, ReleaseVersion)

	// Run nfpm
	if err := nfpmPkg(nfpmConfig, output, packager, temporaryDirectory, nfpmEnviron); err != nil {
		return fmt.Errorf("failed to run nfpm package command: %w", err)
	}

	return nil
}

func packageExecutableAsDeb(builtExecutablePath, executableName, platform, arch string) error {
	if err := packageWithNfpm("deb", builtExecutablePath, executableName, platform, arch); err != nil {
		return fmt.Errorf("failed to package executable as deb: %w", err)
	}

	return nil
}

func packageExecutableAsRpm(builtExecutablePath, executableName, platform, arch string) error {
	if err := packageWithNfpm("rpm", builtExecutablePath, executableName, platform, arch); err != nil {
		return fmt.Errorf("failed to package executable as rpm: %w", err)
	}

	return nil
}

func packageExecutable(builtExecutablePath, executableName, platform, arch string) error {
	if err := packageExecutableAsDeb(builtExecutablePath, executableName, platform, arch); err != nil {
		return fmt.Errorf("failed to package executable for debian: %w", err)
	}

	if err := packageExecutableAsRpm(builtExecutablePath, executableName, platform, arch); err != nil {
		return fmt.Errorf("failed to package executable for rpm: %w", err)
	}
	return nil
}
