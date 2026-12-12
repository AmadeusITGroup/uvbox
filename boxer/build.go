package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/pterm/pterm"
	"github.com/pterm/pterm/putils"
)

const (
	platformLinux   = "linux"
	platformDarwin  = "darwin"
	platformWindows = "windows"

	archAMD64 = "amd64"
	archARM64 = "arm64"
)

type CompilationConfiguration struct {
	OS              string
	ARCH            string
	OutputDirectory string
}

func determineBuildsTargets() ([]string, []string) {
	// Build platform list
	platforms := []string{}
	if !Darwin && !Linux && !Windows {
		platforms = append(platforms, platformDarwin, platformLinux, platformWindows)
	} else {
		if Darwin {
			platforms = append(platforms, platformDarwin)
		}
		if Linux {
			platforms = append(platforms, platformLinux)
		}
		if Windows {
			platforms = append(platforms, platformWindows)
		}
	}

	// Build architecture list
	archs := []string{}
	if !Amd && !Arm {
		archs = append(archs, archAMD64, archARM64)
	} else {
		if Amd {
			archs = append(archs, archAMD64)
		}
		if Arm {
			archs = append(archs, archARM64)
		}
	}

	return platforms, archs
}

func removeTemporaryDirectory(dir string) {
	if err := os.RemoveAll(dir); err != nil {
		logger.Warn("Failed to remove temporary directory", logger.Args("path", dir, "error", err))
	}
}

func run() error {
	// Display banner
	if !NoBanner {
		renderer := pterm.DefaultBigText.WithLetters(
			putils.LettersFromStringWithStyle("UV", pterm.FgCyan.ToStyle()),
			putils.LettersFromStringWithStyle("BOX", pterm.FgLightMagenta.ToStyle()))

		if err := renderer.Render(); err != nil {
			logger.Warn("Failed to display banner", logger.Args("error", err))
		}
	}

	// Create a temporary directory
	temporaryDirectory, err := os.MkdirTemp("", "uvbox-")
	if err != nil {
		return fmt.Errorf("failed to create temporary directory: %w", err)
	}
	defer removeTemporaryDirectory(temporaryDirectory)

	// Setup the repository that will be compiled
	boxRepository, err := extractBoxRepository(temporaryDirectory)
	if err != nil {
		return fmt.Errorf("failed to extract box repository: %w", err)
	}

	if err := insertFilesIntoBoxRepository(boxRepository); err != nil {
		return fmt.Errorf("prepare box repository: %w", err)
	}

	// Compile for every target
	platforms, archs := determineBuildsTargets()
	if err := buildExecutableForEveryTarget(platforms, archs, boxRepository); err != nil {
		return err
	}

	// Display success message
	pterm.Success.Println(pterm.Green("Available at: ") + pterm.Magenta(Output))

	return nil
}

func buildExecutableForEveryTarget(platforms, archs []string, boxRepository string) error {
	executableName, err := configurationScriptName()
	if err != nil {
		return fmt.Errorf("could not get executable script name from configuration: %w", err)
	}

	for _, platform := range platforms {
		for _, arch := range archs {
			if err := buildWithSpinner(boxRepository, platform, arch, executableName); err != nil {
				return fmt.Errorf("build %s/%s: %w", platform, arch, err)
			}
		}
	}

	return nil
}

func compileAndArchiveAndPackageExecutable(repository, executableName, platform, arch string) (string, bool, error) {
	// Add .exe suffix to built executable name if windows
	buildName := determineBuildName(executableName, platform)

	// Let's compile the executable
	executable, err := compileExecutable(repository, buildName, platform, arch)
	if err != nil {
		return "", false, fmt.Errorf("failed to compile executable: %w", err)
	}

	// And then archive the built executable
	archive, err := archiveExecutable(executable, executableName, platform, arch)
	if err != nil {
		return "", false, err
	}

	// Package the executable
	hasPackaged := false
	if Nfpm != "" && platform == platformLinux {
		if err = packageExecutable(executable, executableName, platform, arch); err != nil {
			return "", false, fmt.Errorf("failed to package executable: %w", err)
		} else {
			hasPackaged = true
		}
	}

	return archive, hasPackaged, nil
}

func buildWithSpinner(repository, platform, arch, executableName string) error {
	spinnerMessage := " 📦 Building for " + platform + "/" + arch
	spinner, spinnerErr := pterm.DefaultSpinner.Start(spinnerMessage)
	if spinnerErr != nil {
		logger.Warn("Failed to start spinner", logger.Args("error", spinnerErr))
	}

	// Compile the executable
	archive, hasPackaged, err := compileAndArchiveAndPackageExecutable(repository, executableName, platform, arch)
	if err != nil {
		if spinnerErr == nil {
			spinner.Fail()
		}
		return err
	}

	target := strings.ToUpper(platform + "/" + arch)
	message := fmt.Sprintf("%s 👉 %s", target, archive)
	if spinnerErr == nil {
		spinner.Success(message)
	} else {
		pterm.Success.Println(message)
	}
	if hasPackaged {
		pterm.Success.Println(target + " 👉 Package(s) generated!")
	}

	return nil
}
