package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestUvDownloadLimit checks that fixed-length and chunked responses accept
// an exact fit but reject one extra byte without exposing the mirror URL.
func TestUvDownloadLimit(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		chunked    bool
	}{
		{"exact", "abcd", false},
		{"over", "abcde", false},
		{"unknown exact", "abcd", true},
		{"unknown over", "abcde", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Flush headers before writing to omit Content-Length.
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if tc.chunked {
					w.(http.Flusher).Flush()
				}

				_, _ = io.WriteString(w, tc.body)
			}))
			defer server.Close()

			// Only complete, in-budget bytes may reach checksum verification.
			got, err := downloadUvArchive(server.Client(), server.URL+"/secret", 4)
			if len(tc.body) == 4 {
				if err != nil || string(got) != tc.body {
					t.Fatalf("got %q, %v", got, err)
				}

				return
			}

			// An oversized response must expose neither partial bytes nor the URL path.
			if err == nil || got != nil || strings.Contains(err.Error(), "secret") {
				t.Fatalf("expected redacted limit error and no content, got %q, %v", got, err)
			}
		})
	}
}

// TestUvArchiveLimits isolates the entry, per-file and total byte limits
// using the same ZIP archive for every boundary case.
func TestUvArchiveLimits(t *testing.T) {
	// Include a directory and an empty file so entry accounting is independent of size.
	var archive bytes.Buffer
	zw := zip.NewWriter(&archive)
	for _, file := range []struct{ name, data string }{
		{"dist/", ""},
		{"dist/uv", "abcd"},
		{"dist/uvx", "ef"},
		{"empty", ""},
	} {
		header := &zip.FileHeader{Name: file.name, Method: zip.Deflate}
		header.SetMode(0755)
		w, err := zw.CreateHeader(header)
		if err != nil {
			t.Fatal(err)
		}

		if _, err := io.WriteString(w, file.data); err != nil {
			t.Fatal(err)
		}
	}

	// Finalize the ZIP directory before the extraction cases share the bytes.
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}

	// Lower one threshold at a time by one unit.
	for _, tc := range []struct {
		name    string
		budget  uvArchiveBudget
		wantErr string
	}{
		{"exact", uvArchiveBudget{4, 4, 6}, ""},
		{"entries", uvArchiveBudget{3, 4, 6}, "entry limit"},
		{"file", uvArchiveBudget{4, 3, 6}, "file size limit"},
		{"total", uvArchiveBudget{4, 4, 5}, "total size limit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			err := tc.budget.extractInto(archive.Bytes(), dir, false)

			// Check that the intended limit stopped extraction.
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("want %q, got %v", tc.wantErr, err)
				}

				return
			}

			// An exact fit must preserve the last nonempty file in full.
			if err != nil {
				t.Fatal(err)
			}

			if got, err := os.ReadFile(filepath.Join(dir, "dist", "uvx")); err != nil || string(got) != "ef" {
				t.Fatalf("last nonempty file: %q, %v", got, err)
			}
		})
	}
}

// TestUvArchiveTarGzLimit verifies that tar.gz extraction accepts an exact fit
// and rejects an over-budget entry before creating its parent directory.
func TestUvArchiveTarGzLimit(t *testing.T) {
	// The root fixture contains one directory and a two-byte executable.
	archive := archiveRootFixture(t, "dist/uv", "")
	budget := uvArchiveBudget{entries: 2, fileBytes: 2, totalBytes: 2}
	if err := budget.extractInto(archive, t.TempDir(), false); err != nil {
		t.Fatal(err)
	}

	// Reject the second entry before creating even its parent directory.
	for _, tc := range []struct {
		budget  uvArchiveBudget
		wantErr string
	}{
		{uvArchiveBudget{1, 2, 2}, "entry limit"},
		{uvArchiveBudget{2, 1, 2}, "file size limit"},
	} {
		dir := t.TempDir()
		if err := tc.budget.extractInto(archive, dir, false); err == nil || !strings.Contains(err.Error(), tc.wantErr) {
			t.Fatalf("want %q, got %v", tc.wantErr, err)
		}

		checkArchivePathAbsent(t, filepath.Join(dir, "dist"))
	}
}

// TestUvArchiveCopyLimit checks that the copy stops at the tighter byte limit
// even without a declared file size.
func TestUvArchiveCopyLimit(t *testing.T) {
	// Make the per-file limit bind first, then the remaining archive budget.
	for _, budget := range []uvArchiveBudget{{1, 3, 5}, {1, 5, 3}} {
		var dst bytes.Buffer
		src := strings.NewReader("abcde")

		// Read one byte to detect overflow, but never write it or drain the stream.
		err := budget.copyFile(&dst, src)
		if err == nil || dst.String() != "abc" || src.Len() != 1 {
			t.Fatalf("expected one probe byte beyond abc, wrote %q, unread %d, err %v", dst.String(), src.Len(), err)
		}
	}
}

// TestUvArchiveStagingTotalLimit checks that staged and discarded payloads
// share one byte budget regardless of their order in the archive.
func TestUvArchiveStagingTotalLimit(t *testing.T) {
	executable := tar.Header{Name: uvExecutableName(), Size: 4}
	companion := tar.Header{Name: "LICENSE", Size: 4}
	for _, tc := range []struct {
		name          string
		first, second tar.Header
	}{
		{"executable first", executable, companion},
		{"companion first", companion, executable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			archive := uvTarFixture(t, tc.first, tc.second)
			budget := uvArchiveBudget{entries: 2, fileBytes: 4, totalBytes: 8}
			if err := budget.extractInto(archive, t.TempDir(), true); err != nil {
				t.Fatalf("exact fit: %v", err)
			}

			budget.totalBytes--
			err := budget.extractInto(archive, t.TempDir(), true)
			if err == nil || !strings.Contains(err.Error(), "total size limit") {
				t.Fatalf("want total size limit error, got %v", err)
			}
		})
	}
}
