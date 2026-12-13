package main

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"strings"

	"github.com/adrg/xdg"
)

func main() {
	code, err := launch()
	if err != nil {
		logger.Fatal("Launcher failed", logger.Args("error", err))
	}
	os.Exit(code)
}

// A child process can exit unsuccessfully without a launcher error.
// Return its status unchanged and let deferred cleanup finish before exiting.
func launch() (int, error) {
	logger.Trace("Loading binary configuration file")
	cfg, err := loadConfiguration()
	if err != nil {
		return 1, err
	}

	box := newBox(
		cfg.ComputeIdentifier(),
		cfg.PackageName(),
		cfg.UvEnviron(),
		xdg.DataHome,
		cfg.httpClients(),
	)

	box.VerifyUvChecksum = cfg.UvChecksumVerificationEnabled()
	box.SetUvVersion(cfg.UvVersion())
	box.SetUvInstallationReleasesMirror(cfg.UvMirror())
	box.SetCertificatesBundlePath(cfg.CertificatesBundlePath())

	// Commands such as "self path" must work before the first installation.
	if len(os.Args) > 1 && os.Args[1] == "self" {
		return runHiddenCLI(box, cfg)
	}

	// Check both components after waiting: another launcher may have installed
	// them already. Release the lock before running the application.
	err = box.withInstallationLock(func() error {
		if err := ensureBoxInstalled(box); err != nil {
			return err
		}

		return ensurePackageInstalled(box, cfg)
	})
	if err != nil {
		return 1, err
	}

	// Let the child handle Ctrl+C while it runs.
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt)
	defer signal.Stop(sigCh)

	script := cfg.PackageScript()
	logger.Trace("Running", logger.Args("package", box.PackageName, "script", script))
	code, err := box.Run(script, os.Args[1:])
	if err != nil {
		return 1, fmt.Errorf("run %s: %w", box.PackageName, err)
	}

	logger.Debug("Script executed", logger.Args("package", box.PackageName, "script", script, "returnCode", code))
	return code, nil
}

// ensureBoxInstalled prepares the isolated environment before we ask uv
// which Python packages are installed.
func ensureBoxInstalled(box *Box) error {
	needsInstall, err := box.NeedsInstall()
	if err != nil {
		return fmt.Errorf("check box installation: %w", err)
	}

	if !needsInstall {
		return nil
	}

	// First launches and incomplete setups follow the same path. The installer
	// skips components that are already present.
	logger.Trace("Installing box")
	if err := box.InstallWithSpinner(); err != nil {
		return fmt.Errorf("install box: %w", err)
	}
	return nil
}

func ensurePackageInstalled(box *Box, cfg Configuration) error {
	// One uv listing gives us both the installation state and the current version.
	current, installed, err := box.InstalledPackage()
	if err != nil {
		return err
	}

	// Check the listed installation before updating. An update failure alone
	// must never cause us to discard a working application.
	var missing bool
	if installed {
		missing, err = box.scriptMissing(cfg.PackageScript())
		if err != nil {
			// An ordinary update may fix the script. Leave the final diagnosis
			// to verification rather than resetting an uncertain installation.
			logger.Warn("Could not verify the application executable; continuing without reinstalling", logger.Args(
				"package", box.PackageName,
				"script", cfg.PackageScript(),
				"error", err,
			))
		}
	}

	// Only confirmed absence permits a clean reinstall.
	if err == nil && missing {
		reset, err := box.resetDamagedInstallation()
		if err != nil {
			return fmt.Errorf("recover installation for %s: %w", box.PackageName, err)
		}

		if reset {
			current, installed = InstalledPackage{}, false
		}
	}

	// Use normal version selection and constraints even after a reset.
	if err := installOrUpdatePackage(box, cfg, current.Version, installed); err != nil {
		return fmt.Errorf("prepare %s for launch: %w", box.PackageName, err)
	}

	return box.verifyInstallation(cfg.PackageScript())
}

// installOrUpdatePackage installs the configured version or updates an existing
// installation. If an automatic update fails, the launcher can still try the old app.
func installOrUpdatePackage(box *Box, cfg Configuration, current string, installed bool) error {
	version, install, err := cfg.versionForLaunch(box.clients.version, current, installed)
	if err != nil {
		return fmt.Errorf("check version for %s: %w", box.PackageName, err)
	}

	if !install {
		return nil
	}

	// A constraints URL can include the target version.
	constraints := cfg.PackageConstraintsFileURL(version)

	// A failed first install leaves no application to run.
	if !installed {
		return box.InstallPackageWithSpinner(version, constraints)
	}

	// If an automatic update fails, still try to launch the existing application.
	if err := box.UpdatePackageWithSpinner(current, version, constraints); err != nil {
		logger.Error("Failed to update", logger.Args(
			"package", box.PackageName,
			"currentVersion", current,
			"newVersion", version,
			"error", err,
		))
	}
	return nil
}

func trimReaderContent(reader io.Reader) (string, error) {
	content, err := io.ReadAll(reader)
	if err != nil {
		return "", err
	}
	return trimText(string(content)), nil
}

func trimText(text string) string {
	firstLine, _, _ := strings.Cut(text, "\n")
	return strings.Trim(firstLine, "\n\r\t\b ")
}

func readVersionFromRemote(client *http.Client, url string) (string, error) {
	body, err := fetch(client, "version", url)
	if err != nil {
		return "", err
	}
	defer body.Close()
	return trimReaderContent(body)
}
