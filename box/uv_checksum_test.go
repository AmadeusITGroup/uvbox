package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
)

// TestUvChecksumSidecar checks which .sha256 responses allow the launcher
// to return the archive and which must leave the caller with no bytes.
func TestUvChecksumSidecar(t *testing.T) {
	// Use the same archive for every case so only the checksum response varies.
	const archive = "test archive"
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(archive)))

	// NAME stands for the platform-specific filename in sha256sum records.
	cases := []struct {
		name, record string
		wantErr      bool
	}{
		{"upstream", digest + "  NAME\n", false},
		{"binary", digest + " *NAME\r\n", false},
		{"bare", strings.ToUpper(digest), false},

		{"missing", "", true},
		{"empty", "\n", true},
		{"wrong asset", digest + "  other.zip", true},
		{"short", digest[:62], true},
		{"non-hex", strings.Repeat("x", 64), true},
		{"multiple", digest + "\n" + digest, true},
		{"oversized", digest + strings.Repeat(" ", 1024), true},
	}

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			// Resolve the archive name for the platform running the test.
			b := GetBox("test", "demo", nil, t.TempDir())
			url, err := b.determineUvDownloadURL()
			if err != nil {
				t.Fatal(err)
			}
			name := path.Base(url)

			// Serve only the expected default release under the mirror prefix.
			asset := "/mirror/0.13.5/" + name
			mux := http.NewServeMux()
			mux.HandleFunc(asset, func(w http.ResponseWriter, _ *http.Request) {
				_, _ = fmt.Fprint(w, archive)
			})

			// Leave the checksum route unregistered to simulate a missing file.
			if tt.record != "" {
				record := strings.ReplaceAll(tt.record, "NAME", name)
				mux.HandleFunc(asset+".sha256", func(w http.ResponseWriter, _ *http.Request) {
					_, _ = fmt.Fprint(w, record)
				})
			}

			// Exercise the launcher's download path against the local mirror.
			server := httptest.NewServer(mux)
			defer server.Close()

			b.SetUvInstallationReleasesMirror(server.URL + "/mirror/")
			got, err := b.downloadUv()

			// Never return unverified bytes on a checksum failure.
			if tt.wantErr {
				if err == nil || !strings.Contains(err.Error(), "checksum") || len(got) != 0 {
					t.Fatalf("expected checksum error and no bytes, got %q, %v", got, err)
				}
				return
			}

			// Verification must preserve the exact bytes for extraction.
			if err != nil || string(got) != archive {
				t.Fatalf("expected verified archive, got %q, %v", got, err)
			}
		})
	}
}

// TestUvChecksumMismatchStopsExtraction checks that a valid ZIP with the
// wrong digest cannot install a file at the uv executable path.
func TestUvChecksumMismatchStopsExtraction(t *testing.T) {
	// Use a valid ZIP containing only inert text, never an actual executable.
	home := t.TempDir()
	file := filepath.Join(home, "fixture")
	if err := os.WriteFile(file, []byte("replacement"), 0600); err != nil {
		t.Fatal(err)
	}
	archive := testUVArchive(t, file)

	// The mirror advertises the digest of different bytes.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".sha256") {
			_, _ = fmt.Fprintf(w, "%x\n", sha256.Sum256([]byte("original")))
			return
		}
		_, _ = w.Write(archive)
	}))
	defer server.Close()

	// Attempt installation through the same path used on first launch.
	b := GetBox("test", "demo", nil, home)
	b.SetUvInstallationReleasesMirror(server.URL)
	err := b.installUv()

	// The mismatch must be reported without leaving a runnable installation.
	if err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Errorf("expected checksum mismatch, got %v", err)
	}
	if _, err := os.Stat(b.InstalledUvExecutablePath()); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("expected no installed uv, stat returned %v", err)
	}
}
