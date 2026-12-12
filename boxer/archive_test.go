package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

type fullDisk struct{}

func (fullDisk) Write([]byte) (int, error) {
	return 0, io.ErrShortWrite
}

func TestZipReportsFinalWriteFailure(t *testing.T) {
	// A tiny file fits in the ZIP writer's buffer. The first write to the
	// destination happens when Close flushes the central directory.
	source := filepath.Join(t.TempDir(), "demo")
	if err := os.WriteFile(source, []byte("demo"), 0600); err != nil {
		t.Fatal(err)
	}

	err := writeZip(fullDisk{}, source, "demo")
	if !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("expected a short write error, got %v", err)
	}
}
