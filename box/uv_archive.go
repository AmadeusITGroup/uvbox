package main

import (
	"archive/tar"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/mholt/archives"
)

// installUvArchive extracts uv into a temporary directory, checks it, then moves it into place.
func installUvArchive(source []byte, destination string) error {
	// Reject a redirected installation directory before creating any files.
	if err := checkUvDirectory(destination); err != nil {
		return err
	}

	// Anchor validation, publication and cleanup to the installation directory.
	root, err := os.OpenRoot(destination)
	if err != nil {
		return fmt.Errorf("open uv directory: %w", err)
	}
	defer root.Close()

	// Keep staging private and on the same filesystem as the final executable.
	stage, err := os.MkdirTemp(destination, ".uv-stage-")
	if err != nil {
		return fmt.Errorf("stage uv: %w", err)
	}
	defer root.RemoveAll(filepath.Base(stage))

	// Do not publish even a valid candidate if a later archive entry fails.
	if err := defaultUvArchiveBudget().extractInto(source, stage, true); err != nil {
		return err
	}

	// Inspect the expected platform binary without following links.
	name := uvExecutableName()
	staged := filepath.Join(filepath.Base(stage), name)
	info, err := root.Lstat(staged)
	if err != nil {
		return fmt.Errorf("expected %s in uv archive: %w", name, err)
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return fmt.Errorf("expected a non-empty regular %s in uv archive", name)
	}

	// Leave any existing installation or dangling link untouched.
	if _, err := root.Lstat(name); err == nil {
		return fmt.Errorf("publish uv: %s already exists", name)
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("check uv destination: %w", err)
	}

	// Make the completed executable visible to launchers in one rename.
	if err := root.Rename(staged, name); err != nil {
		return fmt.Errorf("publish uv: %w", err)
	}

	return nil
}

// stageUvEntry checks one archive entry and saves only the uv executable for this platform.
func (budget *uvArchiveBudget) stageUvEntry(root *os.Root, f archives.FileInfo) error {
	// Accept flat and nested releases without using archive names for disk writes.
	entry := strings.TrimPrefix(f.NameInArchive, "./")
	if f.IsDir() {
		entry = strings.TrimSuffix(entry, "/")
	}
	if !fs.ValidPath(entry) || strings.ContainsAny(entry, "\\:\x00") {
		return fmt.Errorf("invalid uv archive path %q", f.NameInArchive)
	}

	// Tar hard links and unknown header types can appear regular in FileMode.
	if h, ok := f.Header.(*tar.Header); ok && h.Typeflag != tar.TypeReg && h.Typeflag != tar.TypeDir {
		return fmt.Errorf("unsupported tar entry %q", entry)
	}
	if f.LinkTarget != "" || !f.IsDir() && !f.Mode().IsRegular() {
		return fmt.Errorf("unsupported uv archive entry %q", entry)
	}
	if f.IsDir() {
		return nil
	}

	// Consume companion files too, so integrity errors and byte accounting apply.
	name := uvExecutableName()
	if filepath.Base(entry) != name {
		return budget.copyArchiveEntry(io.Discard, f)
	}

	// Exclusive creation rejects duplicate candidates. Ignore archive permissions.
	out, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0700)
	if err != nil {
		return fmt.Errorf("create staged uv: %w", err)
	}
	copyErr := budget.copyArchiveEntry(out, f)
	return errors.Join(copyErr, out.Close())
}
