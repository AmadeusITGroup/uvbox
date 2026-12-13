package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/mholt/archives"
)

const configurationFilename = "uvbox.toml"
const certificatesBundleFilename = "ca-bundle.crt"

// NeedsInstall returns true if the box needs to be installed
func (b *Box) NeedsInstall() (bool, error) {
	if yes, err := b.uvInstalled(); err != nil {
		return false, err
	} else if !yes {
		return true, nil
	}

	if yes, err := b.uvboxConfigurationInstalled(); err != nil {
		return false, err
	} else if !yes {
		return true, nil
	}

	// Only boxes configured to use a custom CA bundle need it to launch.
	if b.CertificatesBundle != "" {
		installed, err := b.certificatesBundleInstalled()
		if err != nil {
			return false, err
		}

		return !installed, nil
	}

	return false, nil
}

// InstallWithSpinner installs the box with a spinner showing progress to the user
func (b *Box) InstallWithSpinner() error {
	return withSpinner(" 📦 Preparing environment...", "Failed to set up environment", b.Install)
}

// Install installs the box
// It installs Python, uv, uv configuration, uvbox configuration and launcher script
// If any of these components are already installed, they are skipped
func (b *Box) Install() error {
	if err := b.installUvIfNeeded(); err != nil {
		return fmt.Errorf("error while installing uv if needed: %w", err)
	}

	if err := b.installUvboxConfigurationIfNeeded(); err != nil {
		return fmt.Errorf("error while installing configuration file if needed: %w", err)
	}

	if err := b.installCertificatesBundleIfNeeded(); err != nil {
		return fmt.Errorf("error while installing certificates bundle file if needed: %w", err)
	}

	return nil
}

func (b *Box) Uninstall() error {
	logger.Trace("Uninstalling box")

	if err := deleteFolderWithLogs(b.dedicatedFolder()); err != nil {
		return fmt.Errorf("error while deleting folder: %w", err)
	}

	return nil
}

func (b *Box) CleanCache() error {
	if err := b.uvCacheClean(); err != nil {
		return fmt.Errorf("error while cleaning uv cache: %w", err)
	}

	return nil
}

// installUvIfNeeded installs uv if it is not already installed
func (b *Box) installUvIfNeeded() error {
	if yes, err := b.uvInstalled(); err != nil {
		return fmt.Errorf("error while checking if uv is installed: %w", err)
	} else if !yes {
		if err := b.installUv(); err != nil {
			return fmt.Errorf("error while installing uv: %w", err)
		}
	}

	return nil
}

// installUvboxConfigurationIfNeeded installs uvbox configuration if it is not already installed
func (b *Box) installUvboxConfigurationIfNeeded() error {
	if yes, err := b.uvboxConfigurationInstalled(); err != nil {
		return fmt.Errorf("error while checking if configuration file is installed: %w", err)
	} else if !yes {
		if err := b.installUvboxConfiguration(); err != nil {
			return fmt.Errorf("error while installing configuration file: %w", err)
		}
	}

	return nil
}

func (b *Box) installCertificatesBundleIfNeeded() error {
	if yes, err := b.certificatesBundleInstalled(); err != nil {
		return fmt.Errorf("error while checking if certificates bundle file is installed: %w", err)
	} else if !yes {
		if err := b.installCertificatesBundle(); err != nil {
			return fmt.Errorf("error while installing certificates bundle file: %w", err)
		}
	}

	return nil
}

// installUv installs uv
func (b *Box) installUv() error {
	if err := b.createUvDirectory(); err != nil {
		return err
	}

	return b.installDownloadedUv()
}

// installUvboxConfiguration installs uvbox configuration
func (b *Box) installUvboxConfiguration() error {
	if err := b.createDedicatedConfigurationFolder(); err != nil {
		return fmt.Errorf("error while trying to create configuration file directory: %w", err)
	}

	if err := b.installEmbeddedUvboxConfiguration(); err != nil {
		return fmt.Errorf("error while installing embedded configuration file: %w", err)
	}

	return nil
}

func (b *Box) installCertificatesBundle() error {
	if err := b.createDedicatedConfigurationFolder(); err != nil {
		return fmt.Errorf("error while trying to create configuration file directory: %w", err)
	}

	if err := b.installEmbeddedCertificatesBundle(); err != nil {
		return fmt.Errorf("error while installing embedded certificates bundle file: %w", err)
	}

	return nil
}

// uvInstalled returns true if uv is installed
func (b *Box) uvInstalled() (bool, error) {
	logger.Trace("Checking if uv is installed")

	// Reject a redirected installation directory before looking inside it.
	if err := checkUvDirectory(b.dedicatedUvFolderPath()); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}

	// Check the executable itself without following a link. Only absence calls for installation.
	info, err := os.Lstat(b.InstalledUvExecutablePath())
	if os.IsNotExist(err) {
		return false, nil
	} else if err != nil {
		return false, err
	}

	// Apply the same readiness checks as for a newly staged executable.
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return false, fmt.Errorf("installed uv is not a non-empty regular file")
	}

	return true, nil
}

// checkUvDirectory verifies that the uv installation directory exists and is not a symlink.
func checkUvDirectory(dir string) error {
	// Inspect the directory itself so a symlink cannot redirect installation.
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}

	// Only a real directory can hold the staged and installed executables.
	if !info.IsDir() {
		return fmt.Errorf("expected a uv directory at %s", dir)
	}

	return nil
}

// uvboxConfigurationInstalled returns true if uvbox configuration is installed
func (b *Box) uvboxConfigurationInstalled() (bool, error) {
	logger.Trace("Checking if configuration file is installed")

	_, err := os.Stat(b.InstalledUvboxConfigurationFilePath())
	if os.IsNotExist(err) {
		return false, nil
	} else if err != nil {
		return false, fmt.Errorf("error while getting configuration file metadata: %w", err)
	}

	return true, nil
}

// certificatesBundleInstalled reports whether the bundle exists and rejects
// non-regular files when the box is configured to use the bundle.
func (b *Box) certificatesBundleInstalled() (bool, error) {
	logger.Trace("Checking if certificates bundle file is installed")

	// Only a missing bundle calls for installation. Propagate other filesystem errors.
	path := b.InstalledCertificatesBundleFilePath()
	info, err := os.Stat(path)
	if os.IsNotExist(err) {
		return false, nil
	} else if err != nil {
		return false, fmt.Errorf("error while getting certificates bundle file metadata: %w", err)
	}

	// Never replace a directory or special file at the configured bundle path.
	if b.CertificatesBundle != "" && !info.Mode().IsRegular() {
		return false, fmt.Errorf("configured CA bundle %s is not a regular file", path)
	}

	return true, nil
}

// createUvDirectory creates the directory where uv will be installed
func (b *Box) createUvDirectory() error {
	uvFolder := b.dedicatedUvFolderPath()

	err := os.MkdirAll(uvFolder, 0755)
	if err != nil {
		return err
	}

	return nil
}

func (b *Box) createDedicatedConfigurationFolder() error {
	configFolder := b.dedicatedConfigurationFolderPath()

	err := os.MkdirAll(configFolder, 0755)
	if err != nil {
		return err
	}

	return nil
}

func deleteFolderWithLogs(path string) error {
	logger.Trace("Deleting folder", logger.Args("path", path))
	if err := os.RemoveAll(path); err != nil {
		return fmt.Errorf("failed to delete folder %s: %w", path, err)
	}

	return nil
}

// installDownloadedUv stages the release only after download and checksum verification.
func (b *Box) installDownloadedUv() error {
	uvArchive, err := b.downloadUv()
	if err != nil {
		return fmt.Errorf("failed to download uv: %w", err)
	}
	return installUvArchive(uvArchive, b.dedicatedUvFolderPath())
}

// installEmbeddedUvboxConfiguration extracts the embedded uvbox configuration file to the configuration folder
func (b *Box) installEmbeddedUvboxConfiguration() error {
	destination := b.InstalledUvboxConfigurationFilePath()

	if err := os.WriteFile(destination, embeddedConfigurationFile, 0644); err != nil {
		return fmt.Errorf("error while writing %s: %w", destination, err)
	}

	return nil
}

func (b *Box) installEmbeddedCertificatesBundle() error {
	destination := b.InstalledCertificatesBundleFilePath()

	// Stat also reports a dangling symlink as missing. Never write through it.
	file, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return fmt.Errorf("error while creating %s: %w", destination, err)
	}

	// Check both operations because a write failure can surface on close.
	_, writeErr := file.Write(embeddedCertificatesBundle)
	closeErr := file.Close()

	// Remove a partial bundle so it cannot pass the next readiness check.
	if err := errors.Join(writeErr, closeErr); err != nil {
		removeErr := os.Remove(destination)
		return fmt.Errorf("error while writing %s: %w", destination, errors.Join(err, removeErr))
	}

	return nil
}

// extractArchive extracts an archive (zip or tar.gz) to a destination folder.
// It uses mholt/archives which auto-detects the archive format from the content.
func extractArchive(source []byte, destination string) error {
	return extractArchiveInto(source, destination, false)
}

// Both paths visit every entry and read every regular payload through copyArchiveEntry.
func extractArchiveInto(source []byte, destination string, uvOnly bool) error {
	ctx := context.Background()
	reader := bytes.NewReader(source)

	// Auto-detect archive format (zip, tar.gz, etc.) by peeking at the stream header
	format, stream, err := archives.Identify(ctx, "", reader)
	if err != nil {
		return fmt.Errorf("failed to identify archive format: %w", err)
	}

	// Ensure the detected format supports extraction
	extractor, ok := format.(archives.Extractor)
	if !ok {
		return fmt.Errorf("format does not support extraction")
	}

	// Anchor every entry lookup to the destination, including through existing symlinks.
	if err := os.MkdirAll(destination, 0755); err != nil {
		return fmt.Errorf("failed to create destination directory: %w", err)
	}
	root, err := os.OpenRoot(destination)
	if err != nil {
		return fmt.Errorf("failed to open destination directory: %w", err)
	}
	defer root.Close()

	// Reject absolute paths and entries naming the destination itself.
	var forwardLinks []string
	handler := func(_ context.Context, f archives.FileInfo) error {
		targetPath := filepath.Clean(f.NameInArchive)
		if targetPath == "." || !filepath.IsLocal(f.NameInArchive) {
			return fmt.Errorf("invalid file path (path traversal attempt): %s", f.NameInArchive)
		}

		// Downloaded releases have a stricter policy than general extraction.
		if uvOnly {
			return stageUvEntry(root, f)
		}

		// Root accepts only permission bits, not archive type flags.
		if f.IsDir() {
			return root.MkdirAll(targetPath, f.Mode().Perm())
		}

		// Archives may omit directory entries for nested files and links.
		parent := filepath.Dir(targetPath)
		if err := root.MkdirAll(parent, 0755); err != nil {
			return fmt.Errorf("failed to create parent directory for %s: %w", targetPath, err)
		}

		if link := f.LinkTarget; link != "" {
			// Root.Symlink confines the link name, not its target. Resolve from
			// the link's parent without cleaning away symlinks before "..".
			relative := parent + string(os.PathSeparator) + link
			if os.IsPathSeparator(link[0]) || filepath.VolumeName(link) != "" || !filepath.IsLocal(relative) {
				return fmt.Errorf("invalid symlink target for %s: %s", targetPath, link)
			}

			// Check existing links along the path, allowing targets that appear later.
			_, statErr := root.Stat(relative)
			if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
				return fmt.Errorf("invalid symlink target for %s: %w", targetPath, statErr)
			}

			// Preserve the relative target and flag unresolved links for a final check.
			if err := root.Symlink(link, targetPath); err != nil {
				return err
			}
			if statErr != nil {
				forwardLinks = append(forwardLinks, targetPath)
			}
			return nil
		}

		// Handle regular files inside the extraction root.
		outFile, err := root.OpenFile(targetPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, f.Mode().Perm())
		if err != nil {
			return fmt.Errorf("failed to create file %s: %w", targetPath, err)
		}

		// Check for delayed write errors on close before restoring metadata.
		copyErr := copyArchiveEntry(outFile, f)
		if err := errors.Join(copyErr, outFile.Close()); err != nil {
			return fmt.Errorf("failed to write file contents to %s: %w", targetPath, err)
		}

		// Preserve original modification time from the archive
		if err := root.Chtimes(targetPath, f.ModTime(), f.ModTime()); err != nil {
			return fmt.Errorf("failed to set modification time for %s: %w", targetPath, err)
		}

		return nil
	}

	// Keep the extraction error while checking any links already created.
	err = extractor.Extract(ctx, stream, handler)

	// Later entries can change how a forward link resolves, even on partial extraction.
	for _, name := range forwardLinks {
		if _, statErr := root.Stat(name); statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
			err = errors.Join(err, fmt.Errorf("invalid symlink target for %s: %w", name, statErr), root.Remove(name))
		}
	}
	if err != nil {
		return fmt.Errorf("failed to extract archive: %w", err)
	}

	return nil
}

// copyArchiveEntry reads the full payload even when the caller discards it.
func copyArchiveEntry(dst io.Writer, f archives.FileInfo) error {
	rc, err := f.Open()
	if err != nil {
		return fmt.Errorf("failed to open file in archive: %w", err)
	}

	// Surface integrity errors reported while reading or closing the entry.
	_, copyErr := io.Copy(dst, rc)
	return errors.Join(copyErr, rc.Close())
}

func (b *Box) determineUvDownloadURL() (string, error) {
	baseReleasesURL := "https://github.com/astral-sh/uv/releases/download"
	baseVersion := "0.13.5"

	releasesURL := ""
	version := ""

	if b.UvInstallationReleasesMirror != "" {
		releasesURL = b.UvInstallationReleasesMirror
		releasesURL = strings.TrimSuffix(releasesURL, "/")
	} else {
		releasesURL = baseReleasesURL
	}

	if b.UvVersion != "" {
		version = b.UvVersion
	} else {
		version = baseVersion
	}

	uvURLs := map[string]string{
		"darwin/amd64":  fmt.Sprintf("%s/%s/uv-x86_64-apple-darwin.tar.gz", releasesURL, version),
		"darwin/arm64":  fmt.Sprintf("%s/%s/uv-aarch64-apple-darwin.tar.gz", releasesURL, version),
		"linux/amd64":   fmt.Sprintf("%s/%s/uv-x86_64-unknown-linux-gnu.tar.gz", releasesURL, version),
		"linux/arm64":   fmt.Sprintf("%s/%s/uv-aarch64-unknown-linux-gnu.tar.gz", releasesURL, version),
		"windows/amd64": fmt.Sprintf("%s/%s/uv-x86_64-pc-windows-msvc.zip", releasesURL, version),
		"windows/arm64": fmt.Sprintf("%s/%s/uv-aarch64-pc-windows-msvc.zip", releasesURL, version),
	}

	target := fmt.Sprintf("%s/%s", runtime.GOOS, runtime.GOARCH)

	url, ok := uvURLs[target]
	if !ok {
		return "", fmt.Errorf("failed to determine uv download url for %s", target)
	}

	return url, nil

}

func downloadArchiveContent(client *http.Client, url string) ([]byte, error) {
	body, err := fetch(client, "uv archive", url)
	if err != nil {
		return nil, err
	}
	defer body.Close()

	content, err := io.ReadAll(body)
	if err != nil {
		return content, fmt.Errorf("failed to read response content: %w", err)
	}

	return content, nil
}

func (b *Box) downloadUv() ([]byte, error) {
	url, err := b.determineUvDownloadURL()
	if err != nil {
		return []byte{}, fmt.Errorf("failed to determine uv download url: %w", err)
	}

	content, err := downloadArchiveContent(b.clients.archive, url)
	if err != nil {
		return []byte{}, fmt.Errorf("failed to download uv: %w", err)
	}

	// Verify the exact bytes that will be passed to the extractor.
	if b.VerifyUvChecksum {
		if err := verifyUvChecksum(b.clients.archive, url, content); err != nil {
			return nil, fmt.Errorf("verify uv archive: %w", err)
		}
	}

	logger.Trace("Downloaded UV", logger.Args("Length", len(content)))

	return content, nil
}
