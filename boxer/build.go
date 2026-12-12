package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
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

type builder struct {
	options buildOptions
	wheels  []string
}

// platforms returns the selected operating systems in build order, defaulting to all.
func (o buildOptions) platforms() []string {
	var platforms []string
	if o.darwin {
		platforms = append(platforms, platformDarwin)
	}
	if o.linux {
		platforms = append(platforms, platformLinux)
	}
	if o.windows {
		platforms = append(platforms, platformWindows)
	}
	if len(platforms) == 0 {
		return []string{platformDarwin, platformLinux, platformWindows}
	}
	return platforms
}

// architectures returns the selected architectures or both if neither flag is set.
func (o buildOptions) architectures() []string {
	var archs []string
	if o.amd64 {
		archs = append(archs, archAMD64)
	}
	if o.arm64 {
		archs = append(archs, archARM64)
	}
	if len(archs) == 0 {
		return []string{archAMD64, archARM64}
	}
	return archs
}

// validateBuildInputs checks the prerequisites for the selected targets
// before the build extracts the launcher source.
func (b *builder) validateBuildInputs() error {
	// An empty --output would resolve to the current directory.
	if b.options.output == "" {
		return errors.New("output directory is required")
	}

	if _, err := exec.LookPath("go"); err != nil {
		return fmt.Errorf("go is required to build boxes: %w", err)
	}

	// Only Linux packages need nfpm. Check the resolved targets because
	// omitting all OS flags includes Linux.
	if b.options.nfpmConfig != "" && slices.Contains(b.options.platforms(), platformLinux) {
		if _, err := exec.LookPath("nfpm"); err != nil {
			return fmt.Errorf("nfpm is required to build Linux packages: %w", err)
		}
	}

	// Follow symlinks, but reject special files such as pipes that could
	// block when the builder reads the wheel for embedding.
	for _, wheel := range b.wheels {
		info, err := os.Stat(wheel)
		if err != nil {
			return fmt.Errorf("check wheel %q: %w", wheel, err)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("wheel %q must be a regular file", wheel)
		}
	}
	return nil
}

func removeTemporaryDirectory(dir string) {
	if err := os.RemoveAll(dir); err != nil {
		logger.Warn("Failed to remove temporary directory", logger.Args("path", dir, "error", err))
	}
}

// run resolves one configuration for all targets and stages the launcher in a temporary directory.
func (b *builder) run() error {
	if err := b.validateBuildInputs(); err != nil {
		return err
	}

	// Display banner
	if !b.options.noBanner {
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

	config, err := loadConfigurationFromCLIOrCurrentDirectory(b.options.configPath)
	if err != nil {
		err = fmt.Errorf("failed to load configuration: %w", err)
		return fmt.Errorf("prepare box repository: %w", err)
	}

	if err := b.insertFilesIntoBoxRepository(boxRepository, config); err != nil {
		return fmt.Errorf("prepare box repository: %w", err)
	}

	if err := b.buildExecutableForEveryTarget(boxRepository, config); err != nil {
		return err
	}

	// Display success message
	pterm.Success.Println(pterm.Green("Available at: ") + pterm.Magenta(b.options.output))

	return nil
}

// buildExecutableForEveryTarget validates the package after staging and uses
// the same script name for every OS and architecture pair.
func (b *builder) buildExecutableForEveryTarget(boxRepository string, config Configuration) error {
	pkg, err := config.ParsedPackageConfiguration()
	if err != nil {
		err = fmt.Errorf("could not load configuration package script name: %w", err)
		return fmt.Errorf("could not get executable script name from configuration: %w", err)
	}

	archs := b.options.architectures()
	for _, platform := range b.options.platforms() {
		for _, arch := range archs {
			if err := b.buildWithSpinner(boxRepository, platform, arch, pkg.Script); err != nil {
				return fmt.Errorf("build %s/%s: %w", platform, arch, err)
			}
		}
	}

	return nil
}

// compileAndArchiveAndPackageExecutable returns the target's archive path
// and reports whether it also produced Linux packages.
func (b *builder) compileAndArchiveAndPackageExecutable(repository, executableName, platform, arch string) (string, bool, error) {
	buildName := determineBuildName(executableName, platform)
	executable, err := compileExecutable(repository, buildName, platform, arch, len(b.wheels) > 0)
	if err != nil {
		return "", false, fmt.Errorf("failed to compile executable: %w", err)
	}

	archive, err := archiveExecutable(executable, executableName, platform, arch, b.options.output)
	if err != nil {
		return "", false, err
	}

	hasPackaged := false
	if b.options.nfpmConfig != "" && platform == platformLinux {
		if err = b.packageExecutable(executable, executableName, platform, arch); err != nil {
			return "", false, fmt.Errorf("failed to package executable: %w", err)
		} else {
			hasPackaged = true
		}
	}

	return archive, hasPackaged, nil
}

// buildWithSpinner builds one target and reports the result even if the spinner cannot start.
func (b *builder) buildWithSpinner(repository, platform, arch, executableName string) error {
	spinnerMessage := " 📦 Building for " + platform + "/" + arch
	spinner, spinnerErr := pterm.DefaultSpinner.Start(spinnerMessage)
	if spinnerErr != nil {
		logger.Warn("Failed to start spinner", logger.Args("error", spinnerErr))
	}

	archive, hasPackaged, err := b.compileAndArchiveAndPackageExecutable(repository, executableName, platform, arch)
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
