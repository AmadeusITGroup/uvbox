package archive

import (
	"archive/zip"
	"bytes"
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

func TestWriteZipReportsFinalWriteFailure(t *testing.T) {
	// A tiny file fits in the ZIP writer's buffer. The first write to the
	// destination happens when Close flushes the central directory.
	source := filepath.Join(t.TempDir(), "demo")
	if err := os.WriteFile(source, []byte("demo"), 0600); err != nil {
		t.Fatal(err)
	}

	err := WriteZip(fullDisk{}, source, "demo")
	if !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("expected a short write error, got %v", err)
	}
}

func TestWriteZipRoundTrip(t *testing.T) {
	source := filepath.Join(t.TempDir(), "source")
	if err := os.WriteFile(source, []byte("demo"), 0600); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := WriteZip(&out, source, "bin/demo.exe"); err != nil {
		t.Fatal(err)
	}

	zr, err := zip.NewReader(bytes.NewReader(out.Bytes()), int64(out.Len()))
	if err != nil {
		t.Fatal(err)
	}
	if len(zr.File) != 1 {
		t.Fatalf("got %d entries, want 1", len(zr.File))
	}
	entry := zr.File[0]
	if entry.Name != "bin/demo.exe" || entry.Method != zip.Deflate {
		t.Fatalf("unexpected entry %q with method %d", entry.Name, entry.Method)
	}

	r, err := entry.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	content, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "demo" {
		t.Fatalf("unexpected content %q", content)
	}
}
