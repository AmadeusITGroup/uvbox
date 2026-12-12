package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// setupNfpmConfigurationFiles stages the pre-removal script alongside a copy
// of the nfpm configuration and returns the copy's path.
func setupNfpmConfigurationFiles(temporaryDirectory, executableName, nfpmConfig string) (string, error) {
	file, err := copyFileToFolder(nfpmConfig, "nfpm.yaml", temporaryDirectory)
	if err != nil {
		return "", fmt.Errorf("failed to copy nfpm configuration file to temporary directory: %w", err)
	}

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

// packageWithNfpm builds one package format in its own temporary working directory.
func (b *builder) packageWithNfpm(packager, builtExecutablePath, executableName, platform, arch string) error {
	temporaryDirectory, err := os.MkdirTemp("", "uvbox-nfpm-")
	if err != nil {
		return fmt.Errorf("failed to create temporary directory for nfpm: %w", err)
	}
	defer removeTemporaryDirectory(temporaryDirectory)

	nfpmConfig, err := setupNfpmConfigurationFiles(temporaryDirectory, executableName, b.options.nfpmConfig)
	if err != nil {
		return fmt.Errorf("failed to setup nfpm configuration file: %w", err)
	}

	output, err := outputFolderAbsolutePath(b.options.output)
	if err != nil {
		return fmt.Errorf("failed to get output directory for nfpm: %w", err)
	}

	nfpmEnviron := nfpmEnvironmentVariables(builtExecutablePath, executableName, platform, arch, b.options.releaseVersion)

	if err := nfpmPkg(nfpmConfig, output, packager, temporaryDirectory, nfpmEnviron); err != nil {
		return fmt.Errorf("failed to run nfpm package command: %w", err)
	}

	return nil
}

// packageExecutableAsDeb uses nfpm's Debian packager for the built launcher.
func (b *builder) packageExecutableAsDeb(builtExecutablePath, executableName, platform, arch string) error {
	if err := b.packageWithNfpm("deb", builtExecutablePath, executableName, platform, arch); err != nil {
		return fmt.Errorf("failed to package executable as deb: %w", err)
	}

	return nil
}

// packageExecutableAsRpm uses nfpm's RPM packager for the built launcher.
func (b *builder) packageExecutableAsRpm(builtExecutablePath, executableName, platform, arch string) error {
	if err := b.packageWithNfpm("rpm", builtExecutablePath, executableName, platform, arch); err != nil {
		return fmt.Errorf("failed to package executable as rpm: %w", err)
	}

	return nil
}

// packageExecutable builds the Debian package first and only attempts the RPM if it succeeds.
func (b *builder) packageExecutable(builtExecutablePath, executableName, platform, arch string) error {
	if err := b.packageExecutableAsDeb(builtExecutablePath, executableName, platform, arch); err != nil {
		return fmt.Errorf("failed to package executable for debian: %w", err)
	}

	if err := b.packageExecutableAsRpm(builtExecutablePath, executableName, platform, arch); err != nil {
		return fmt.Errorf("failed to package executable for rpm: %w", err)
	}
	return nil
}
