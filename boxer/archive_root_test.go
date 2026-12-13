package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestExtractArchiveRoot(t *testing.T) {
	// Build small tarballs in memory so link resolution is exercised by the real extractor.
	stamp := time.Unix(1700000000, 0)
	archive := func(t *testing.T, name, link string, extra ...tar.Header) []byte {
		t.Helper()
		var buf bytes.Buffer
		gz := gzip.NewWriter(&buf)
		tw := tar.NewWriter(gz)
		if err := tw.WriteHeader(&tar.Header{Name: "empty/", Typeflag: tar.TypeDir, Mode: 0755}); err != nil {
			t.Fatal(err)
		}
		h := &tar.Header{Name: name, Mode: 0755, ModTime: stamp, Size: 2}
		if link != "" {
			h.Typeflag, h.Linkname, h.Size = tar.TypeSymlink, link, 0
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if link == "" {
			if _, err := tw.Write([]byte("uv")); err != nil {
				t.Fatal(err)
			}
		}
		for i := range extra {
			if err := tw.WriteHeader(&extra[i]); err != nil {
				t.Fatal(err)
			}
		}
		if err := tw.Close(); err != nil {
			t.Fatal(err)
		}
		if err := gz.Close(); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}

	// Explicit directory entries and implicit parents must both work.
	t.Run("nested file", func(t *testing.T) {
		dest := filepath.Join(t.TempDir(), "dest")
		if err := extractArchive(archive(t, "bin/uv", ""), dest); err != nil {
			t.Fatal(err)
		}
		if info, err := os.Stat(filepath.Join(dest, "empty")); err != nil || !info.IsDir() {
			t.Fatalf("expected extracted directory: %v", err)
		}
		path := filepath.Join(dest, "bin", "uv")
		if data, err := os.ReadFile(path); err != nil || string(data) != "uv" {
			t.Fatalf("read: %q, %v", data, err)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if !info.ModTime().Equal(stamp) || (runtime.GOOS != "windows" && info.Mode()&0100 == 0) {
			t.Fatalf("unexpected metadata: %v", info)
		}
	})

	// An existing directory link must not redirect a file write outside the root.
	t.Run("preexisting symlink", func(t *testing.T) {
		dest, outside := t.TempDir(), t.TempDir()
		if err := os.Symlink(outside, filepath.Join(dest, "bin")); err != nil {
			t.Skip(err)
		}
		if err := extractArchive(archive(t, "bin/uv", ""), dest); err == nil {
			t.Error("accepted escaping path")
		}
		if _, err := os.Lstat(filepath.Join(outside, "uv")); !os.IsNotExist(err) {
			t.Errorf("outside file: %v", err)
		}
	})

	// Permit relative links to siblings but not escapes above the destination.
	t.Run("archive symlinks", func(t *testing.T) {
		dest := t.TempDir()
		if err := extractArchive(archive(t, "uv", ""), dest); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("uv", filepath.Join(dest, "probe")); err != nil {
			t.Skip(err)
		}
		if err := extractArchive(archive(t, "bin/tool", "../uv"), dest); err != nil {
			t.Fatal(err)
		}
		if data, err := os.ReadFile(filepath.Join(dest, "bin", "tool")); err != nil || string(data) != "uv" {
			t.Fatalf("read link: %q, %v", data, err)
		}
		if err := extractArchive(archive(t, "bin/bad", "../../outside"), dest); err == nil {
			t.Error("accepted escaping link")
		}
		if _, err := os.Lstat(filepath.Join(dest, "bin", "bad")); !os.IsNotExist(err) {
			t.Errorf("unsafe link left behind: %v", err)
		}
	})

	// A later entry can change how a previously dangling link resolves.
	t.Run("forward link through later symlink", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("Windows resolves .. lexically before following links")
		}
		dest := t.TempDir()
		if err := os.Symlink(".", filepath.Join(dest, "probe")); err != nil {
			t.Skip(err)
		}
		data := archive(t, "alias", "later/../outside", tar.Header{Name: "later", Typeflag: tar.TypeSymlink, Linkname: "."})
		if err := extractArchive(data, dest); err == nil {
			t.Error("accepted escaping forward link")
		}
		if _, err := os.Lstat(filepath.Join(dest, "alias")); !os.IsNotExist(err) {
			t.Errorf("unsafe link left behind: %v", err)
		}
	})
}
