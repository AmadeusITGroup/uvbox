package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// TestExtractArchiveRoot verifies that extraction preserves files and relative
// links inside the destination, but never writes through an escaping symlink
// or leaves one behind, even when a later archive entry changes its target.
func TestExtractArchiveRoot(t *testing.T) {
	t.Run("nested file", func(t *testing.T) {
		// Extract into a fresh destination so the extractor must create bin itself.
		dest := filepath.Join(t.TempDir(), "dest")
		data := archiveRootFixture(t, "bin/uv", "")
		if err := extractArchive(data, dest); err != nil {
			t.Fatalf("extract nested executable: %v", err)
		}

		// An explicit directory entry must survive even when it contains no files.
		empty := filepath.Join(dest, "empty")
		dir, err := os.Stat(empty)
		if err != nil {
			t.Fatalf("stat extracted directory: %v", err)
		}
		if !dir.IsDir() {
			t.Errorf("%s: expected a directory, got mode %s", empty, dir.Mode())
		}

		// Check the payload and metadata independently to identify what was lost.
		path := filepath.Join(dest, "bin", "uv")
		checkArchivePayload(t, path)
		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("stat extracted executable: %v", err)
		}
		if want := time.Unix(archiveModTime, 0); !info.ModTime().Equal(want) {
			t.Errorf("%s: modification time = %v, want %v", path, info.ModTime(), want)
		}
		if runtime.GOOS != "windows" && info.Mode()&0100 == 0 {
			t.Errorf("%s: owner execute bit missing from mode %s", path, info.Mode())
		}
	})

	t.Run("preexisting symlink", func(t *testing.T) {
		// A directory already on disk redirects an otherwise ordinary archive path.
		dest, outside := t.TempDir(), t.TempDir()
		if err := os.Symlink(outside, filepath.Join(dest, "bin")); err != nil {
			t.Skipf("cannot create directory symlink: %v", err)
		}

		// Reporting an error is not sufficient if the write already happened.
		data := archiveRootFixture(t, "bin/uv", "")
		if err := extractArchive(data, dest); err == nil {
			t.Error("extraction accepted bin/uv through a link outside the destination")
		}
		checkArchivePathAbsent(t, filepath.Join(outside, "uv"))
	})

	t.Run("archive symlinks", func(t *testing.T) {
		// Establish a real target and check that this host permits symlinks.
		dest := t.TempDir()
		if err := extractArchive(archiveRootFixture(t, "uv", ""), dest); err != nil {
			t.Fatalf("extract symlink target uv: %v", err)
		}
		if err := os.Symlink("uv", filepath.Join(dest, "probe")); err != nil {
			t.Skipf("cannot create file symlink: %v", err)
		}

		// One parent step from bin still resolves to a file inside the destination.
		safe := archiveRootFixture(t, "bin/tool", "../uv")
		if err := extractArchive(safe, dest); err != nil {
			t.Fatalf("extract safe link bin/tool -> ../uv: %v", err)
		}
		checkArchivePayload(t, filepath.Join(dest, "bin", "tool"))

		// A second parent step escapes the destination, even if the target is missing.
		unsafe := archiveRootFixture(t, "bin/bad", "../../outside")
		if err := extractArchive(unsafe, dest); err == nil {
			t.Error("extraction accepted escaping link bin/bad -> ../../outside")
		}
		checkArchivePathAbsent(t, filepath.Join(dest, "bin", "bad"))
	})

	t.Run("forward link through later symlink", func(t *testing.T) {
		// This case depends on resolving symlinks before processing parent steps.
		if runtime.GOOS == "windows" {
			t.Skip("Windows resolves .. lexically before following links")
		}
		dest := t.TempDir()
		if err := os.Symlink(".", filepath.Join(dest, "probe")); err != nil {
			t.Skipf("cannot create directory symlink: %v", err)
		}

		// Once later points at the root, the .. in alias steps outside it.
		later := tar.Header{Name: "later", Typeflag: tar.TypeSymlink, Linkname: "."}
		data := archiveRootFixture(t, "alias", "later/../outside", later)
		if err := extractArchive(data, dest); err == nil {
			t.Error("extraction accepted alias after later -> . made its target escape")
		}
		checkArchivePathAbsent(t, filepath.Join(dest, "alias"))
	})
}

const archiveModTime = 1700000000

// archiveRootFixture builds a tar.gz containing an empty directory and either
// an executable or a symlink. Extra headers follow the main entry so tests can
// control when a link target becomes resolvable.
func archiveRootFixture(t *testing.T, name, link string, extra ...tar.Header) []byte {
	t.Helper()

	// Include a directory header with type bits distinct from its permissions.
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	dir := tar.Header{Name: "empty/", Typeflag: tar.TypeDir, Mode: 0755}
	if err := tw.WriteHeader(&dir); err != nil {
		t.Fatalf("write fixture directory %q: %v", dir.Name, err)
	}

	// Symlinks store their target in the header and have no payload.
	const payload = "uv"
	entry := tar.Header{
		Name:    name,
		Mode:    0755,
		ModTime: time.Unix(archiveModTime, 0),
		Size:    int64(len(payload)),
	}
	if link != "" {
		entry.Typeflag = tar.TypeSymlink
		entry.Linkname = link
		entry.Size = 0
	}
	if err := tw.WriteHeader(&entry); err != nil {
		t.Fatalf("write fixture header for %q: %v", name, err)
	}
	if link == "" {
		if _, err := tw.Write([]byte(payload)); err != nil {
			t.Fatalf("write fixture contents for %q: %v", name, err)
		}
	}

	// Preserve entry order for forward-link tests.
	for i := range extra {
		if err := tw.WriteHeader(&extra[i]); err != nil {
			t.Fatalf("write follow-up header for %q: %v", extra[i].Name, err)
		}
	}

	// Finish the tar stream before flushing the compressed bytes.
	if err := tw.Close(); err != nil {
		t.Fatalf("finish fixture tar stream: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("finish fixture gzip stream: %v", err)
	}
	return buf.Bytes()
}

func checkArchivePayload(t *testing.T, path string) {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read extracted payload: %v", err)
	}
	if string(data) != "uv" {
		t.Errorf("%s: contents = %q, want %q", path, data, "uv")
	}
}

func checkArchivePathAbsent(t *testing.T, path string) {
	t.Helper()

	// Lstat also detects a dangling symlink that Stat would report as missing.
	_, err := os.Lstat(path)
	if err == nil {
		t.Errorf("extraction left an unexpected entry at %s", path)
	} else if !errors.Is(err, os.ErrNotExist) {
		t.Errorf("check for unexpected archive entry: %v", err)
	}
}
