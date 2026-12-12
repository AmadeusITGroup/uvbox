package main

import (
	"io"
	"net/http"
	"os"
	"os/signal"
	"strings"

	"github.com/adrg/xdg"
)

func main() {
	logger.Trace("Loading binary configuration file")
	cfg, err := loadConfiguration()
	if err != nil {
		logger.Fatal("Failed to load configuration", logger.Args("error", err))
	}
	cfg.PanicIfInvalid()

	box := newBox(
		cfg.ComputeIdentifier(),
		cfg.PackageName(),
		cfg.UvEnviron(),
		xdg.DataHome,
		cfg.httpClients(),
	)

	box.SetUvVersion(cfg.UvVersion())
	box.SetUvInstallationReleasesMirror(cfg.UvMirror())
	box.SetCertificatesBundlePath(cfg.CertificatesBundlePath())

	// Commands such as "self path" must work before the first installation.
	runHiddenCliAndExitIfCalled(box, cfg)

	ensureBoxInstalled(box)
	ensurePackageInstalled(box, cfg)

	runPackageAndExit(cfg.PackageName(), cfg.PackageScript(), box)
}

func runPackageAndExit(packageName string, packageScript string, box *Box) {
	logger.Trace("Running", logger.Args("package", packageName, "script", packageScript))
	// Ignore SIGINT signal to prevent exiting when the package is running, only the package should handle it
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt)
	defer signal.Stop(sigCh)

	// Run the package
	returnCode, err := box.Run(packageName, packageScript)
	if err != nil {
		logger.Fatal("Failed to run script", logger.Args("package", packageName, "script", packageScript, "error", err))
	} else {
		logger.Debug("Script executed", logger.Args("package", packageName, "script", packageScript, "returnCode", returnCode))
		os.Exit(returnCode)
	}
}

// ensureBoxInstalled prepares the isolated environment before we ask uv
// which Python packages are installed.
func ensureBoxInstalled(box *Box) {
	// Reuse the box when both uv and the saved uvbox configuration exist.
	needsInstall, err := box.NeedsInstall()
	if err != nil {
		logger.Fatal("Failed to check if box needs install", logger.Args("error", err))
	}

	if !needsInstall {
		return
	}

	// First launches and incomplete setups follow the same path. The installer
	// skips components that are already present.
	logger.Trace("Installing box")
	if err := box.InstallWithSpinner(); err != nil {
		logger.Fatal("Failed to install box", logger.Args("error", err))
	}
}

func ensurePackageInstalled(box *Box, cfg Configuration) {
	// One uv listing gives us both the installation state and the current version.
	current, installed, err := box.InstalledPackage()
	if err != nil {
		logger.Fatal("Failed to check if already installed", logger.Args("package", box.PackageName, "error", err))
	}

	version, install, err := cfg.versionForLaunch(box.clients.version, current.Version, installed)
	if err != nil {
		logger.Fatal("Could not check version", logger.Args("package", box.PackageName, "error", err))
	}

	if !install {
		return
	}

	// A constraints URL can include the target version.
	constraints := cfg.PackageConstraintsFileUrl(version)

	// A failed first install leaves no application to run.
	if !installed {
		if err := box.InstallPackageWithSpinner(version, constraints); err != nil {
			logger.Fatal("Failed to install", logger.Args(
				"package", box.PackageName,
				"version", version,
				"error", err,
			))
		}

		return
	}

	// If an automatic update fails, still try to launch the existing application.
	if err := box.UpdatePackageWithSpinner(current.Version, version, constraints); err != nil {
		logger.Error("Failed to update", logger.Args(
			"package", box.PackageName,
			"currentVersion", current.Version,
			"newVersion", version,
			"error", err,
		))
	}
}

func trimReaderContent(reader io.Reader) (string, error) {
	content, err := io.ReadAll(reader)
	if err != nil {
		return "", err
	}
	return trimText(string(content)), nil
}

func trimText(text string) string {
	firstLine := strings.Split(text, "\n")[0]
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
