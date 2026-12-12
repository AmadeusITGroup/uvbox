package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/AmadeusITGroup/uvbox/boxer/internal/archive"
	"github.com/mholt/archives"
)

// outputFolderAbsolutePath resolves outputDir before tools run in a temporary directory.
func outputFolderAbsolutePath(outputDir string) (string, error) {
	output := filepath.Clean(outputDir)
	output, err := filepath.Abs(output)
	if err != nil {
		return "", fmt.Errorf("resolve output directory %q: %w", outputDir, err)
	}

	return output, nil
}

func determineArchiveNameFromPlatform(executableName, platform, arch string) (string, error) {
	archiveName := ""
	switch platform {
	case platformWindows:
		switch arch {
		case archAMD64:
			archiveName = "x86_64-pc-windows-msvc.zip"
		case archARM64:
			archiveName = "aarch64-pc-windows-msvc.zip"
		default:
			return "", fmt.Errorf("unsupported architecture: %s/%s", platform, arch)
		}
	case platformLinux:
		switch arch {
		case archAMD64:
			archiveName = "x86_64-unknown-linux-gnu.tar.gz"
		case archARM64:
			archiveName = "aarch64-unknown-linux-gnu.tar.gz"
		default:
			return "", fmt.Errorf("unsupported architecture: %s/%s", platform, arch)
		}
	case platformDarwin:
		switch arch {
		case archAMD64:
			archiveName = "x86_64-apple-darwin.tar.gz"
		case archARM64:
			archiveName = "aarch64-apple-darwin.tar.gz"
		default:
			return "", fmt.Errorf("unsupported architecture: %s/%s", platform, arch)
		}
	}

	archiveName = executableName + "-" + archiveName
	return archiveName, nil
}

// determineExecutableArchiveDestination returns the absolute archive path for one target.
func determineExecutableArchiveDestination(executableName, platform, arch, outputDir string) (string, error) {
	output, err := outputFolderAbsolutePath(outputDir)
	if err != nil {
		return "", err
	}

	archiveName, err := determineArchiveNameFromPlatform(executableName, platform, arch)
	if err != nil {
		return "", err
	}

	return filepath.Join(output, archiveName), nil
}

func createArchive(executable, destination, entryName string) error {
	switch {
	case strings.HasSuffix(destination, ".zip"):
		return archive.CreateZip(executable, destination, entryName)
	case strings.HasSuffix(destination, ".tar.gz"):
		return archive.CreateTarGz(context.Background(), executable, destination, entryName)
	default:
		return fmt.Errorf("unsupported archive extension for %q", destination)
	}
}

// archiveExecutable writes a ZIP for Windows or a gzipped tarball for Linux
// and macOS and returns the archive's path.
func archiveExecutable(builtExecutablePath, executableName, platform, arch, outputDir string) (string, error) {
	archiveDestination, err := determineExecutableArchiveDestination(executableName, platform, arch, outputDir)
	if err != nil {
		return "", err
	}

	// Use the target OS naming convention even when cross-compiling.
	entryName := determineBuildName(executableName, platform)

	if err := createArchive(builtExecutablePath, archiveDestination, entryName); err != nil {
		return "", err
	}

	return archiveDestination, nil
}

// extractArchive detects the archive format from the data and extracts its entries.
func extractArchive(data []byte, destination string) error {
	ctx := context.Background()
	reader := bytes.NewReader(data)

	// Auto-detect archive format (tar.gz, etc.) by peeking at the stream header
	format, stream, err := archives.Identify(ctx, "", reader)
	if err != nil {
		return fmt.Errorf("failed to identify archive format: %w", err)
	}

	// Ensure the detected format supports extraction
	extractor, ok := format.(archives.Extractor)
	if !ok {
		return fmt.Errorf("format does not support extraction")
	}

	// Normalize destination to absolute path for secure path validation
	destination, err = filepath.Abs(destination)
	if err != nil {
		return fmt.Errorf("failed to get absolute destination path: %w", err)
	}

	// Create the destination directory if it doesn't exist
	if err := os.MkdirAll(destination, 0755); err != nil {
		return fmt.Errorf("failed to create destination directory: %w", err)
	}

	// Handler is called for each file in the archive.
	// The library uses this callback pattern to give us control over how files are written,
	// allowing us to implement security checks and handle different file types appropriately.
	handler := func(ctx context.Context, f archives.FileInfo) error {
		targetPath := filepath.Join(destination, f.NameInArchive)

		// Security: Prevent path traversal attacks (e.g., "../../../etc/passwd")
		// by ensuring the resolved path stays within our destination directory
		cleanPath := filepath.Clean(targetPath)
		if !strings.HasPrefix(cleanPath, filepath.Clean(destination)+string(os.PathSeparator)) {
			return fmt.Errorf("invalid file path (path traversal attempt): %s", f.NameInArchive)
		}

		// Handle directories: create them and continue to next entry
		if f.IsDir() {
			return os.MkdirAll(targetPath, f.Mode())
		}

		// Ensure parent directories exist for this file
		if err := os.MkdirAll(filepath.Dir(targetPath), 0755); err != nil {
			return fmt.Errorf("failed to create parent directory for %s: %w", targetPath, err)
		}

		// Handle symbolic links
		if f.LinkTarget != "" {
			return os.Symlink(f.LinkTarget, targetPath)
		}

		// Handle regular files: open from archive, create on disk, copy contents
		rc, err := f.Open()
		if err != nil {
			return fmt.Errorf("failed to open file in archive: %w", err)
		}
		defer rc.Close()

		outFile, err := os.OpenFile(targetPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, f.Mode())
		if err != nil {
			return fmt.Errorf("failed to create file %s: %w", targetPath, err)
		}
		_, copyErr := io.Copy(outFile, rc)
		if err := errors.Join(copyErr, outFile.Close()); err != nil {
			return fmt.Errorf("failed to write file contents to %s: %w", targetPath, err)
		}

		// Preserve original modification time from the archive
		if err := os.Chtimes(targetPath, f.ModTime(), f.ModTime()); err != nil {
			return fmt.Errorf("failed to set modification time for %s: %w", targetPath, err)
		}

		return nil
	}

	// Walk through all entries in the archive and process each one via the handler
	if err := extractor.Extract(ctx, stream, handler); err != nil {
		return fmt.Errorf("failed to extract archive: %w", err)
	}

	return nil
}
