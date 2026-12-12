package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildCleansUpAfterConfigError(t *testing.T) {
	dir := isolatedTempDir(t)
	configPath := filepath.Join(dir, "uvbox.toml")

	b := builder{options: buildOptions{
		configPath: configPath,
		output:     "dist",
		noBanner:   true,
	}}

	// Check that the build reached config loading after extraction. An earlier
	// failure could leave dir empty without exercising cleanup.
	if err := b.run(); err == nil || !strings.Contains(err.Error(), configPath) {
		t.Fatalf("expected an error for missing %s, got %v", configPath, err)
	}

	assertEmptyDir(t, dir)
}

func TestNfpmCleansUpAfterConfigError(t *testing.T) {
	dir := isolatedTempDir(t)
	nfpmConfig := filepath.Join(dir, "nfpm.yaml")
	b := builder{options: buildOptions{nfpmConfig: nfpmConfig}}

	// Call the packaging step directly so the missing config triggers cleanup
	// of the staging directory without requiring nfpm on PATH.
	err := b.packageWithNfpm("deb", "app", "app", "linux", "amd64")
	if err == nil || !strings.Contains(err.Error(), nfpmConfig) {
		t.Fatalf("expected an error for missing %s, got %v", nfpmConfig, err)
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
