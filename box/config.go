package main

import (
	"crypto"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

type Configuration struct {
	Package PackageConfiguration
	Certs   CertificatesConfiguration
	Uv      UvConfiguration
}

type UpdateConfiguration struct {
	Url string
}

type PackageConfiguration struct {
	Name        string
	Script      string
	Version     PackageVersionConfiguration
	Constraints PackageConstraintsConfiguration
}

type PackageVersionConfiguration struct {
	AutoUpdate bool `toml:"auto-update"`
	Static     string
	Dynamic    string
	Timeout    timeout `toml:"timeout"`
}

type PackageConstraintsConfiguration struct {
	Static  string
	Dynamic string
	Timeout timeout `toml:"timeout"`
}

type CertificatesConfiguration struct {
	Path string
}

type UvConfiguration struct {
	Version         string
	Mirror          string
	Environment     []string
	DownloadTimeout timeout `toml:"download-timeout"`
}

func loadConfiguration() (Configuration, error) {
	config := Configuration{}

	err := toml.Unmarshal(embeddedConfigurationFile, &config)
	if err != nil {
		return config, fmt.Errorf("failed to unmarshal configuration: %v", err)
	}

	return config, nil
}

func (c Configuration) PanicIfInvalid() {
	if c.Package.Name == "" {
		logger.Fatal("configuration file is missing package.name")
	}
	if c.Package.Script == "" {
		logger.Fatal("configuration file is missing package.script")
	}
}

func (c Configuration) ComputeIdentifier() string {
	hasher := crypto.SHA1.New()
	textToHash := fmt.Sprintf("%s%s%s%t", c.Package.Name, c.Package.Script, c.Package.Version.Static, c.AutoUpdateEnabled())
	_, err := io.WriteString(hasher, textToHash)
	if err != nil {
		logger.Fatal("Failed to hash script value", logger.Args("error", err))
	}
	identifier := fmt.Sprintf("%s-%x", c.Package.Name, hasher.Sum(nil))
	return identifier
}

func (c Configuration) PackageName() string {
	return c.Package.Name
}

func (c Configuration) PackageScript() string {
	return c.Package.Script
}

func (c Configuration) AutoUpdateEnabled() bool {
	return c.Package.Version.AutoUpdate
}

func (c Configuration) PackageVersion(client *http.Client) (string, error) {
	logger.Trace("Checking package version")

	// A static pin takes precedence even when a dynamic URL is configured.
	source := c.Package.Version
	if source.Static != "" || source.Dynamic == "" {
		return source.Static, nil
	}

	version, err := readVersionFromRemote(client, source.Dynamic)
	if err != nil {
		return "", fmt.Errorf("failed to read dynamic version: %w", err)
	}

	// A blank response must never turn a dynamic pin into an unpinned install.
	if version == "" {
		return "", fmt.Errorf("dynamic version is empty")
	}

	return version, nil
}

// versionForLaunch decides whether a normal launch needs an install or upgrade.
// An empty target with install=true asks uv for the latest unpinned version.
func (c Configuration) versionForLaunch(client *http.Client, current string, installed bool) (version string, install bool, err error) {
	// Skip the network lookup on ordinary launches with updates disabled.
	if installed && !c.AutoUpdateEnabled() {
		return "", false, nil
	}

	version, err = c.PackageVersion(client)
	if err != nil {
		// Only an existing installation can run through a version service outage.
		if !installed {
			return "", false, err
		}

		logger.Warn("Could not check version", logger.Args("package", c.PackageName(), "error", err))
		return "", false, nil
	}

	return version, !installed || current != version, nil
}

func (c Configuration) PackageConstraintsFileUrl(version string) string {
	constraintsUrl := c.Package.Constraints.Static
	if constraintsUrl == "" {
		constraintsUrl = c.Package.Constraints.Dynamic
	}

	if constraintsUrl == "" {
		return ""
	}

	return strings.ReplaceAll(constraintsUrl, "<VERSION>", version)
}

func (c Configuration) CertificatesBundlePath() string {
	return c.Certs.Path
}

func (c Configuration) UvVersion() string {
	return c.Uv.Version
}

func (c Configuration) UvMirror() string {
	return c.Uv.Mirror
}

func (c Configuration) UvEnviron() []string {
	return c.Uv.Environment
}
