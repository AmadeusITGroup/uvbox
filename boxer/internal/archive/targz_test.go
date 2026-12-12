package archive

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/mholt/archives"
)

type headerOnlyWriter struct{ wroteHeader bool }

func (w *headerOnlyWriter) Write(p []byte) (int, error) {
	if w.wroteHeader {
		return 0, io.ErrShortWrite
	}
	w.wroteHeader = true
	return len(p), nil
}

func TestWriteTarGzReportsFlushFailure(t *testing.T) {
	// An empty tar fits in the compressor's buffer. Accept the gzip header,
	// then fail when Close flushes the compressed data.
	err := WriteTarGz(t.Context(), &headerOnlyWriter{}, nil)
	if !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("expected a short write error, got %v", err)
	}
}

func tarSource(t *testing.T, path string) []archives.FileInfo {
	t.Helper()
	if err := os.WriteFile(path, []byte("demo"), 0600); err != nil {
		t.Fatal(err)
	}
	files, err := archives.FilesFromDisk(t.Context(), nil, map[string]string{path: "bin/demo"})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func readWrittenTar(t *testing.T, files []archives.FileInfo) *tar.Reader {
	t.Helper()

	var out bytes.Buffer
	if err := WriteTarGz(t.Context(), &out, files); err != nil {
		t.Fatal(err)
	}

	gz, err := gzip.NewReader(&out)
	if err != nil {
		t.Fatal(err)
	}
	defer gz.Close()

	// Read through the gzip trailer so a corrupt checksum fails the test.
	data, err := io.ReadAll(gz)
	if err != nil {
		t.Fatal(err)
	}
	return tar.NewReader(bytes.NewReader(data))
}

func TestWriteTarGzRoundTrip(t *testing.T) {
	files := tarSource(t, filepath.Join(t.TempDir(), "source"))
	tr := readWrittenTar(t, files)

	header, err := tr.Next()
	if err != nil {
		t.Fatal(err)
	}
	if header.Name != "bin/demo" {
		t.Fatalf("unexpected entry %q", header.Name)
	}

	content, err := io.ReadAll(tr)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "demo" {
		t.Fatalf("unexpected content %q", content)
	}
	if _, err := tr.Next(); err != io.EOF {
		t.Fatalf("expected end of tar, got %v", err)
	}
}

func TestWriteTarGzEmptyArchive(t *testing.T) {
	tr := readWrittenTar(t, nil)
	if _, err := tr.Next(); err != io.EOF {
		t.Fatalf("expected empty tar, got %v", err)
	}
}

func TestWriteTarGzCancelledContext(t *testing.T) {
	files := tarSource(t, filepath.Join(t.TempDir(), "source"))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := WriteTarGz(ctx, io.Discard, files)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
}

func TestWriteTarGzSourceFailure(t *testing.T) {
	// The file disappears after it was listed but before tar opens it.
	path := filepath.Join(t.TempDir(), "source")
	files := tarSource(t, path)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}

	err := WriteTarGz(t.Context(), io.Discard, files)
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected missing source, got %v", err)
	}
}

func TestWriteTarGzRejectsTruncatedSource(t *testing.T) {
	// The final entry shrinks after its size was recorded in the tar header.
	path := filepath.Join(t.TempDir(), "source")
	files := tarSource(t, path)
	if err := os.Truncate(path, 1); err != nil {
		t.Fatal(err)
	}

	err := WriteTarGz(t.Context(), io.Discard, files)
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("expected a short source error, got %v", err)
	}
}
