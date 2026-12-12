package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildCleansUpAfterConfigError(t *testing.T) {
	dir := isolatedTempDir(t)

	// A missing configuration fails after extraction, before invoking Go.
	originalConfig, originalBanner := Config, NoBanner
	t.Cleanup(func() { Config, NoBanner = originalConfig, originalBanner })
	Config, NoBanner = filepath.Join(dir, "uvbox.toml"), true
	if err := run(); err == nil || !strings.Contains(err.Error(), Config) {
		t.Fatalf("expected an error for missing %s, got %v", Config, err)
	}
	assertEmptyDir(t, dir)
}

func TestNfpmCleansUpAfterConfigError(t *testing.T) {
	dir := isolatedTempDir(t)

	// Fail while staging the package, without requiring nfpm on PATH.
	originalNfpm := Nfpm
	t.Cleanup(func() { Nfpm = originalNfpm })
	Nfpm = filepath.Join(dir, "nfpm.yaml")
	err := packageWithNfpm("deb", "app", "app", "linux", "amd64")
	if err == nil || !strings.Contains(err.Error(), Nfpm) {
		t.Fatalf("expected an error for missing %s, got %v", Nfpm, err)
	}
	assertEmptyDir(t, dir)
}

func isolatedTempDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	// os.MkdirTemp uses TMPDIR on Unix and TMP or TEMP on Windows.
	t.Setenv("TMPDIR", dir)
	t.Setenv("TMP", dir)
	t.Setenv("TEMP", dir)
	return dir
}

func assertEmptyDir(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("temporary files left behind in %s: %v", dir, entries)
	}
}
