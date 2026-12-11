package main

import (
	"embed"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/theckman/yacspin"
)

// INSTALL_WHEELS is a build flag that enables installing wheels instead of using pypi.
var INSTALL_WHEELS = "no"

//go:embed embedded_constraints.txt
var embeddedConstraints string

//go:embed wheels
var wheelFiles embed.FS // Contains a wheels folder with embedded wheel files

func (b *Box) InstallPackageWithSpinner(packageVersion, packageConstraintsUrl string) error {
	cfg := yacspin.Config{
		Frequency:       50 * time.Millisecond,
		CharSet:         yacspin.CharSets[14],
		Suffix:          " 📦 Setting up package...",
		SuffixAutoColon: true,
	}
	spinner, _ := yacspin.New(cfg)

	spinnerErr := spinner.Start()
	if spinnerErr != nil {
		fmt.Printf("Failed to start spinner: %v\n", spinnerErr)
	}
	err := b.InstallPackage(packageVersion, packageConstraintsUrl)
	if err != nil {
		spinner.StopFailMessage(fmt.Sprintf("Failed to install %s", b.PackageName))
		spinnerErr := spinner.StopFail()
		if spinnerErr != nil {
			fmt.Printf("Failed to stop spinner: %v\n", spinnerErr)
		}
		return fmt.Errorf("failed to install package %s: %v", b.PackageName, err)
	} else {
		if spinnerErr == nil {
			spinnerErr = spinner.Stop()
			if spinnerErr != nil {
				fmt.Printf("Failed to stop spinner: %v\n", err)
			}
		}
	}

	return nil
}

func (b *Box) UpdatePackageWithSpinner(packageCurrentVersion, packageNewVersion, packageConstraintsUrl string) error {
	cfg := yacspin.Config{
		Frequency:       50 * time.Millisecond,
		CharSet:         yacspin.CharSets[14],
		Suffix:          fmt.Sprintf(" 🚀 Updating from %s to %s...", packageCurrentVersion, packageNewVersion),
		SuffixAutoColon: true,
	}
	spinner, _ := yacspin.New(cfg)

	spinnerErr := spinner.Start()
	if spinnerErr != nil {
		fmt.Printf("Failed to start spinner: %v\n", spinnerErr)
	}

	err := b.InstallPackage(packageNewVersion, packageConstraintsUrl)
	if err != nil {
		spinner.StopFailMessage(fmt.Sprintf("Failed to install %s", b.PackageName))
		spinnerErr = spinner.StopFail()
		if spinnerErr != nil {
			fmt.Printf("Failed to stop spinner: %v\n", spinnerErr)
		}
		return fmt.Errorf("failed to update package %s: %v", b.PackageName, err)
	} else {
		if spinnerErr == nil {
			spinnerErr = spinner.Stop()
			if spinnerErr != nil {
				fmt.Printf("Failed to stop spinner: %v\n", err)
			}
		}
	}

	return nil
}

func (b *Box) InstallPackage(packageVersion, constraintsSource string) error {
	constraintsFile := ""
	if constraintsSource != "" {
		file, err := prepareConstraintsFile(constraintsSource)
		if err != nil {
			return fmt.Errorf("prepare package constraints: %w", err)
		}
		defer os.Remove(file)
		constraintsFile = file
	}

	if err := b.uvToolInstall(packageVersion, constraintsFile); err != nil {
		return fmt.Errorf("failed to install package %s: %w", b.PackageName, err)
	}
	return nil
}

func (b *Box) UninstallPackage() error {
	return b.uvToolUninstall()
}

func (b *Box) IsPackageInstalled() (bool, error) {
	uvInstalled, err := b.uvInstalled()
	if err != nil {
		return false, fmt.Errorf("failed to check if package %s is installed: %v", b.PackageName, err)
	} else if !uvInstalled {
		return false, nil
	}

	packagesVersion, err := b.uvToolList()
	if err != nil {
		return false, fmt.Errorf("failed to check if package %s is installed: %v", b.PackageName, err)
	}

	_, ok := packagesVersion[b.PackageName]
	return ok, nil
}

func (b *Box) InstalledPackageVersion() (string, error) {
	installedPackages, err := b.uvToolList()
	if err != nil {
		return "", fmt.Errorf("failed to get installed package version: %v", err)
	}

	installedPackage, ok := installedPackages[b.PackageName]
	if !ok {
		return "", fmt.Errorf("package %s is not installed", b.PackageName)
	}

	return installedPackage.Version, nil
}

func (b *Box) InstalledPackagePath() (string, error) {
	installedPackages, err := b.uvToolList()
	if err != nil {
		return "", fmt.Errorf("failed to get installed package path: %v", err)
	}

	installedPackage, ok := installedPackages[b.PackageName]
	if !ok {
		return "", fmt.Errorf("package %s is not installed", b.PackageName)
	}

	return installedPackage.Path, nil
}

func (b *Box) uvToolInstall(packageVersion, constraintsFile string) error {
	if INSTALL_WHEELS == "no" {
		return b.uvToolInstallPypi(packageVersion, constraintsFile)
	} else {
		return b.uvToolInstallWheels(constraintsFile)
	}
}

func (b *Box) uvToolInstallWheels(constraintsFile string) error {
	// List all embedded wheel files
	entries, err := wheelFiles.ReadDir("wheels")
	if err != nil {
		return fmt.Errorf("error while reading embedded wheel: %w", err)
	}

	// Create temporary folder
	tmpDir, err := os.MkdirTemp("", "uvbox-wheels-*")
	if err != nil {
		return fmt.Errorf("failed to create temporary directory: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	// Iterate on every wheel
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".whl") {
			debugArgsMap := map[string]any{
				"name":            entry.Name(),
				"version":         "",
				"constraintsFile": constraintsFile,
			}
			logger.Debug("Installing package", logger.ArgsFromMap(debugArgsMap))

			// Extract the wheel file
			destFilePath, err := extractWheelEntryInDirectory(tmpDir, entry.Name())
			if err != nil {
				return fmt.Errorf("failed to extract embedded wheel %s: %w", entry.Name(), err)
			}
			defer os.Remove(destFilePath)
			logger.Debug("Extracted wheel", logger.Args("file", destFilePath))

			// Install the wheel using uv
			if err := b.uvToolInstallLine("", constraintsFile, destFilePath); err != nil {
				return fmt.Errorf("failed to install wheel %s: %w", entry.Name(), err)
			}
		}
	}
	return nil
}

func (b *Box) uvToolInstallPypi(packageVersion, constraintsFile string) error {
	debugArgsMap := map[string]any{
		"name":            b.PackageName,
		"version":         packageVersion,
		"constraintsFile": constraintsFile,
	}
	logger.Debug("Installing package", logger.ArgsFromMap(debugArgsMap))

	packageInstallationLine := ""
	if packageVersion != "" {
		packageInstallationLine = fmt.Sprintf("%s==%s", b.PackageName, packageVersion)
	} else {
		packageInstallationLine = b.PackageName
	}

	return b.uvToolInstallLine(packageVersion, constraintsFile, packageInstallationLine)
}

func (b *Box) uvToolInstallLine(packageVersion, constraintsFile, packageInstallationLine string) error {
	uv, err := b.InstalledUvExecutablePath()
	if err != nil {
		return fmt.Errorf("could not find uv executable: %w", err)
	}

	commandArgs := []string{
		uv,
		"--quiet",
		"tool",
		"install",
		packageInstallationLine,
	}

	// If no specific version is requested, we allow upgrading the package
	// This allows to update existing installations to the latest version with this function
	if packageVersion == "" {
		commandArgs = append(commandArgs, "--upgrade")
	}

	if constraintsFile != "" {
		commandArgs = append(commandArgs, "--constraints", constraintsFile)
	}

	env, err := b.commandsEnvironment()
	if err != nil {
		return fmt.Errorf("could not get uv environment variables: %w", err)
	}

	cmd := exec.Command(commandArgs[0], commandArgs[1:]...)
	cmd.Env = env
	cmd.Stderr = os.Stderr
	// Enable Stdout if debug is enabled
	if debugEnabled() || traceEnabled() {
		cmd.Stdout = os.Stdout
	}
	logger.Trace("Running", logger.Args("command", commandArgs, "env", env))

	err = cmd.Run()
	if err != nil {
		return fmt.Errorf("failed to run command %v: %w", commandArgs, err)
	}

	logger.Debug("Installed", logger.Args("package", b.PackageName))
	return nil
}

func (b *Box) uvToolUninstall() error {
	logger.Debug("Uninstalling", logger.Args("package", b.PackageName))

	uv, err := b.InstalledUvExecutablePath()
	if err != nil {
		return fmt.Errorf("could not find uv executable: %w", err)
	}

	commandArgs := []string{
		uv,
		"--quiet",
		"tool",
		"uninstall",
		b.PackageName,
	}

	env, err := b.commandsEnvironment()
	if err != nil {
		return fmt.Errorf("could not get uv environment variables: %w", err)
	}

	cmd := exec.Command(commandArgs[0], commandArgs[1:]...)
	cmd.Env = env
	cmd.Stderr = os.Stderr
	if debugEnabled() {
		cmd.Stdout = os.Stdout
	}
	logger.Trace("Running", logger.Args("command", commandArgs))

	err = cmd.Run()
	if err != nil {
		return fmt.Errorf("failed to run command %v: %w", commandArgs, err)
	}

	logger.Debug("Uninstalled", logger.Args("package", b.PackageName))
	return nil
}

func (b *Box) uvCacheClean() error {
	logger.Debug("Cleaning cache")

	uv, err := b.InstalledUvExecutablePath()
	if err != nil {
		return fmt.Errorf("could not find uv executable: %w", err)
	}

	commandArgs := []string{
		uv,
		"--quiet",
		"cache",
		"clean",
	}

	env, err := b.commandsEnvironment()
	if err != nil {
		return fmt.Errorf("could not get uv environment variables: %w", err)
	}

	cmd := exec.Command(commandArgs[0], commandArgs[1:]...)
	cmd.Env = env
	cmd.Stderr = os.Stderr
	logger.Trace("Running command", logger.Args("command", commandArgs))

	err = cmd.Run()
	if err != nil {
		return fmt.Errorf("failed to run command %v: %w", commandArgs, err)
	}

	logger.Debug("Cleaned cache")
	return nil
}

func (b *Box) uvToolList() (map[string]InstalledPackage, error) {
	uv, err := b.InstalledUvExecutablePath()
	if err != nil {
		return map[string]InstalledPackage{}, fmt.Errorf("could not find uv executable: %w", err)
	}

	commandArgs := []string{
		uv,
		"tool",
		"list",
		"--show-paths",
	}

	env, err := b.commandsEnvironment()
	if err != nil {
		return map[string]InstalledPackage{}, fmt.Errorf("could not get uv environment variables: %w", err)
	}

	cmd := exec.Command(commandArgs[0], commandArgs[1:]...)
	cmd.Env = env
	logger.Trace("Running", logger.Args("command", commandArgs))

	out, err := cmd.Output()
	if err != nil {
		return map[string]InstalledPackage{}, fmt.Errorf("failed to run command %v: %w", commandArgs, err)
	}

	logger.Trace("Command executed", logger.Args("output", string(out)))

	return parseInstalledPackages(out), nil
}

type InstalledPackage struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Path    string `json:"path"`
}

func parseInstalledPackages(out []byte) map[string]InstalledPackage {
	installedPackages := map[string]InstalledPackage{}

	for raw := range strings.SplitSeq(string(out), "\n") {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "-") {
			continue
		}

		// uv tool list --show-paths prints "name vVERSION (path)".
		// Split only the header on whitespace, as paths can contain spaces.
		header, path, ok := strings.Cut(line, " (")
		if !ok {
			continue
		}
		path, ok = strings.CutSuffix(path, ")")
		if !ok || path == "" {
			continue
		}
		fields := strings.Fields(header)
		if len(fields) != 2 {
			continue
		}
		version, ok := strings.CutPrefix(fields[1], "v")
		if !ok || version == "" {
			continue
		}

		installedPackages[fields[0]] = InstalledPackage{
			Name:    fields[0],
			Version: version,
			Path:    path,
		}
	}
	return installedPackages
}

var constraintsClient = &http.Client{Timeout: 30 * time.Second}

func prepareConstraintsFile(source string) (string, error) {
	var content io.Reader
	if source == "embedded_constraints.txt" {
		content = strings.NewReader(embeddedConstraints)
	} else {
		resp, err := constraintsClient.Get(source)
		if err != nil {
			return "", fmt.Errorf("fetch constraints: %w", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return "", fmt.Errorf("fetch constraints: %s", resp.Status)
		}
		content = resp.Body
	}

	file, err := os.CreateTemp("", "uvbox-constraints-*.txt")
	if err != nil {
		return "", fmt.Errorf("create temporary constraints file: %w", err)
	}

	_, copyErr := io.Copy(file, content)
	closeErr := file.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(file.Name())
		return "", fmt.Errorf("write constraints: %w", errors.Join(copyErr, closeErr))
	}
	return file.Name(), nil
}

func extractWheelEntryInDirectory(directory, entryName string) (string, error) {
	// Read the embedded wheel file
	wheelFile, err := wheelFiles.Open("wheels/" + entryName)
	if err != nil {
		return "", fmt.Errorf("failed to open embedded wheel %s: %w", entryName, err)
	}
	defer wheelFile.Close()

	// Create the destination file
	destFilePath := filepath.Join(directory, entryName)
	destFile, err := os.Create(destFilePath)
	if err != nil {
		return "", fmt.Errorf("failed to create temporary file %s: %w", entryName, err)
	}
	defer destFile.Close()

	// Copy the content of the wheel file to the destination file
	_, err = io.Copy(destFile, wheelFile)
	if err != nil {
		return "", fmt.Errorf("failed to copy embedded wheel %s: %w", entryName, err)
	}

	return destFilePath, nil
}
