package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestArchiveFiles(t *testing.T) {
	for _, extension := range []string{".zip", ".tar.gz"} {
		t.Run(extension, func(t *testing.T) {
			source := filepath.Join(t.TempDir(), "source")
			if err := os.WriteFile(source, []byte("demo"), 0700); err != nil {
				t.Fatal(err)
			}

			t.Run("creates parent directories", func(t *testing.T) {
				checkArchiveRoundTrip(t, extension, source, "demo")
			})

			t.Run("empty file", func(t *testing.T) {
				empty := filepath.Join(t.TempDir(), "empty")
				if err := os.WriteFile(empty, nil, 0600); err != nil {
					t.Fatal(err)
				}
				checkArchiveRoundTrip(t, extension, empty, "")
			})

			t.Run("missing source", func(t *testing.T) {
				dir := t.TempDir()
				err := createArchive(filepath.Join(dir, "missing"), filepath.Join(dir, "out"+extension), "demo")
				if !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("expected missing source, got %v", err)
				}
				entries, err := os.ReadDir(dir)
				if err != nil {
					t.Fatal(err)
				}
				if len(entries) != 0 {
					t.Fatalf("failed build left files behind: %v", entries)
				}
			})

			t.Run("destination is a directory", func(t *testing.T) {
				dir := t.TempDir()
				destination := filepath.Join(dir, "out"+extension)
				if err := os.Mkdir(destination, 0755); err != nil {
					t.Fatal(err)
				}

				if err := createArchive(source, destination, "demo"); err == nil {
					t.Fatal("expected destination creation to fail")
				}
			})
		})
	}
}

func checkArchiveRoundTrip(t *testing.T, extension, source, want string) {
	t.Helper()

	// The builder must create the output directory and use the requested
	// executable name inside the archive, independent of the source name.
	dir := t.TempDir()
	destination := filepath.Join(dir, "dist", "output"+extension)
	if err := createArchive(source, destination, "demo"); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(destination)
	if err != nil {
		t.Fatal(err)
	}

	// The builder's extractor detects both formats from their contents.
	extracted := filepath.Join(dir, "extracted")
	if err := extractArchive(data, extracted); err != nil {
		// Keep only the synthetic input, never a user's package or the extraction tree.
		fixture := filepath.Join(t.ArtifactDir(), "synthetic-demo"+extension)
		if writeErr := os.WriteFile(fixture, data, 0600); writeErr != nil {
			t.Logf("save synthetic archive: %v", writeErr)
		}
		t.Fatal(err)
	}

	got, err := os.ReadFile(filepath.Join(extracted, "demo"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("extracted %q, want %q", got, want)
	}
}

func TestArchiveExecutablePreservesPreviousBuild(t *testing.T) {
	for _, platform := range []string{"windows", "linux"} {
		t.Run(platform, func(t *testing.T) {
			output := t.TempDir()
			destination, err := determineExecutableArchiveDestination("demo", platform, "amd64", output)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(destination, []byte("previous"), 0600); err != nil {
				t.Fatal(err)
			}

			// A failed rebuild must leave the last successful artifact in place.
			_, err = archiveExecutable(filepath.Join(output, "missing"), "demo", platform, "amd64", output)
			if !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("expected missing executable, got %v", err)
			}
			got, err := os.ReadFile(destination)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != "previous" {
				t.Fatalf("previous archive was replaced with %q", got)
			}
		})
	}
}
