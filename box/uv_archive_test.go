package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// uvTarFixture builds a tar.gz archive with the supplied headers and inert text instead of binaries.
func uvTarFixture(t *testing.T, entries ...tar.Header) []byte {
	t.Helper()

	// Build the compressed release in memory without creating files on disk.
	var data bytes.Buffer
	gz := gzip.NewWriter(&data)
	tw := tar.NewWriter(gz)

	// Preserve entry order so tests can place an invalid entry after a valid executable.
	for _, h := range entries {
		if err := tw.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}

		// Non-empty entries declare four bytes for the shared test payload.
		if h.Size != 0 {
			if _, err := tw.Write([]byte("demo")); err != nil {
				t.Fatal(err)
			}
		}
	}

	// Finish the tar stream before flushing the gzip trailer.
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}

	return data.Bytes()
}

// TestUvArchivePublication checks that flat and nested releases install only uv with safe permissions.
func TestUvArchivePublication(t *testing.T) {
	name := filepath.Base((&Box{}).InstalledUvExecutablePath())
	for _, prefix := range []string{"", "release/bin/"} {
		t.Run(prefix+name, func(t *testing.T) {
			// Neither companion files nor archive permissions belong in the installation.
			dir := t.TempDir()
			data := uvTarFixture(t, tar.Header{Name: "release/", Typeflag: tar.TypeDir, Mode: 0777},
				tar.Header{Name: prefix + name, Mode: 07777, Size: 4}, tar.Header{Name: "LICENSE", Size: 4})

			// Install the release into an empty directory.
			if err := installUvArchive(data, dir); err != nil {
				t.Fatal(err)
			}

			// Only the platform executable should remain at the top level.
			entries, err := os.ReadDir(dir)
			if err != nil || len(entries) != 1 || entries[0].Name() != name {
				t.Fatalf("expected only %s, got %v, %v", name, entries, err)
			}

			// Check the file type and owner-only Unix permissions.
			info, err := entries[0].Info()
			if err != nil {
				t.Fatal(err)
			}
			if !info.Mode().IsRegular() || (runtime.GOOS != "windows" && info.Mode() != 0700) {
				t.Fatalf("unexpected executable mode %v", info.Mode())
			}

			// Verify that the entire executable payload survived.
			if data, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(data) != "demo" {
				t.Fatalf("installed content %q, %v", data, err)
			}
		})
	}
}

// TestUvArchivePreservesExistingInstallation checks that a failed install leaves the previous uv intact.
func TestUvArchivePreservesExistingInstallation(t *testing.T) {
	// Publication must leave an occupied destination and its contents alone.
	dir := t.TempDir()
	name := uvExecutableName()
	final := filepath.Join(dir, name)
	if err := os.WriteFile(final, []byte("previous"), 0700); err != nil {
		t.Fatal(err)
	}

	// Try to install a different payload at the occupied path.
	if err := installUvArchive(uvTarFixture(t, tar.Header{Name: name, Size: 4}), dir); err == nil {
		t.Fatal("expected publication to fail")
	}

	// Verify that the original contents survived.
	if data, err := os.ReadFile(final); err != nil || string(data) != "previous" {
		t.Fatalf("existing installation: %q, %v", data, err)
	}

	// Check that the failed attempt removed its staging directory.
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
		t.Fatalf("unexpected staging residue: %v, %v", files, err)
	}
}

// TestUvArchiveRejectsRedirectedDirectory checks that installation never writes through a directory symlink.
func TestUvArchiveRejectsRedirectedDirectory(t *testing.T) {
	// Keep both directories inside the fixture, including the link target.
	dir := t.TempDir()
	link := filepath.Join(t.TempDir(), "uv")
	if err := os.Symlink(dir, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	// Try a valid release so only the redirected destination causes rejection.
	data := uvTarFixture(t, tar.Header{Name: uvExecutableName(), Size: 4})
	if err := installUvArchive(data, link); err == nil {
		t.Fatal("accepted redirected install directory")
	}

	// Verify that nothing was written to the link target.
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatalf("unexpected files: %v, %v", files, err)
	}
}

// TestUvArchiveReadsCompanionPayload checks that a damaged companion file prevents installation.

func TestUvArchiveReadsCompanionPayload(t *testing.T) {
	// Store both entries without compression so the companion text is easy to locate.
	var data bytes.Buffer
	zw := zip.NewWriter(&data)
	for _, name := range []string{uvExecutableName(), "LICENSE"} {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte("payload-" + name)); err != nil {
			t.Fatal(err)
		}
	}

	// Finish the ZIP before changing the companion payload.
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}

	// A late CRC error in a discarded file must still prevent publication.
	broken := bytes.Replace(data.Bytes(), []byte("payload-LICENSE"), []byte("changed-LICENSE"), 1)
	dir := t.TempDir()

	// Reject the archive even though the executable was read successfully.
	if err := installUvArchive(broken, dir); err == nil {
		t.Error("ignored damaged companion payload")
	}

	// Check that the staged executable was removed.
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatalf("installation residue: %v, %v", files, err)
	}
}

// TestUvArchiveFailureLeavesNoInstallation checks that invalid releases leave no executable or temporary files.
func TestUvArchiveFailureLeavesNoInstallation(t *testing.T) {
	name := filepath.Base((&Box{}).InstalledUvExecutablePath())

	// Choose the other platform's filename to test a release without a matching binary.
	other := "uv.exe"
	if name == other {
		other = "uv"
	}

	// Put a valid executable first in cases that test a later failure.
	valid := tar.Header{Name: name, Mode: 0755, Size: 4}
	for label, entries := range map[string][]tar.Header{
		"wrong platform":    {{Name: other, Size: 4}},
		"empty":             {{Name: name}},
		"directory":         {{Name: name + "/", Typeflag: tar.TypeDir}},
		"duplicate":         {valid, {Name: "bin/" + name, Size: 4}},
		"link":              {valid, {Name: "alias", Typeflag: tar.TypeSymlink, Linkname: name}},
		"hard link":         {valid, {Name: "alias", Typeflag: tar.TypeLink, Linkname: name}},
		"fifo":              {valid, {Name: "pipe", Typeflag: tar.TypeFifo}},
		"invalid component": {valid, {Name: "docs/../notes"}},
	} {
		t.Run(label, func(t *testing.T) {
			// Isolate each invalid release in a fresh installation directory.
			dir := t.TempDir()
			if err := installUvArchive(uvTarFixture(t, entries...), dir); err == nil {
				t.Error("accepted invalid release")
			}

			// Even a late rejection must leave nothing for the next launch to find.
			if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
				t.Fatalf("installation residue: %v, %v", files, err)
			}
		})
	}
}
