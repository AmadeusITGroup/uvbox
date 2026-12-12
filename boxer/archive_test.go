package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestArchiveFiles(t *testing.T) {
	for _, format := range []struct {
		extension string
		write     func(source, destination, entryName string) error
	}{
		{"zip", zipFile},
		{"tar.gz", gzipFile},
	} {
		t.Run(format.extension, func(t *testing.T) {
			source := filepath.Join(t.TempDir(), "source")
			if err := os.WriteFile(source, []byte("demo"), 0700); err != nil {
				t.Fatal(err)
			}

			t.Run("creates parent directories", func(t *testing.T) {
				checkArchiveRoundTrip(t, format.write, source, "demo")
			})

			t.Run("empty file", func(t *testing.T) {
				empty := filepath.Join(t.TempDir(), "empty")
				if err := os.WriteFile(empty, nil, 0600); err != nil {
					t.Fatal(err)
				}
				checkArchiveRoundTrip(t, format.write, empty, "")
			})

			t.Run("missing source", func(t *testing.T) {
				dir := t.TempDir()
				err := format.write(filepath.Join(dir, "missing"), filepath.Join(dir, "out"), "demo")
				if !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("expected missing source, got %v", err)
				}
			})

			t.Run("destination is a directory", func(t *testing.T) {
				if err := format.write(source, t.TempDir(), "demo"); err == nil {
					t.Fatal("expected destination creation to fail")
				}
			})
		})
	}
}

func checkArchiveRoundTrip(t *testing.T, write func(string, string, string) error, source, want string) {
	t.Helper()

	// The builder must create the output directory and use the requested
	// executable name inside the archive, independent of the source name.
	dir := t.TempDir()
	destination := filepath.Join(dir, "dist", "output")
	if err := write(source, destination, "demo"); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(destination)
	if err != nil {
		t.Fatal(err)
	}

	// The builder's extractor detects both formats from their contents.
	extracted := filepath.Join(dir, "extracted")
	if err := extractGzipFolder(data, extracted); err != nil {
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
