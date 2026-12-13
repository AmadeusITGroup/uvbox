package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestForwardArgumentsAndReturnCode(t *testing.T) {
	box := installedTestBoxWithPackage(t, t.TempDir(), "cowsay", "6.1", "")

	// A usage error belongs to the application, not the launcher.
	for _, tt := range []struct {
		arg  string
		want int
	}{
		{"--help", 0},
		{"--bad-argument", 2},
	} {
		t.Run(tt.arg, func(t *testing.T) {
			code, err := box.Run("cowsay", []string{tt.arg})
			if err != nil {
				t.Fatal(err)
			}
			if code != tt.want {
				t.Errorf("exit code = %d, want %d", code, tt.want)
			}
		})
	}
}

func TestRunMissingScript(t *testing.T) {
	box := GetBox("test", "demo", nil, t.TempDir())

	// No child started. Report the missing script without exposing its arguments.
	code, err := box.Run("missing-script.exe", []string{"private-argument"})
	if code != 1 || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("got (%d, %v), want exit code 1 and a missing file error", code, err)
	}
	if !strings.Contains(err.Error(), "missing-script") || strings.Contains(err.Error(), "private-argument") {
		t.Errorf("unexpected launch error: %v", err)
	}
}

// TestRunUnavailableScript checks that Run reports unavailable scripts without removing dangling links.
func TestRunUnavailableScript(t *testing.T) {
	// Start with an empty tool bin directory.
	box := GetBox("test", "demo", nil, t.TempDir())
	if err := os.MkdirAll(box.uvToolBinDirPath(), 0755); err != nil {
		t.Fatalf("Failed to create the empty tools-bin directory: %v", err)
	}

	// Both failure modes should produce the same exit code and diagnostic.
	check := func(t *testing.T) {
		t.Helper()
		code, err := box.Run("demo", nil)
		if code != 1 || err == nil || !strings.Contains(err.Error(), "check the configured script") {
			t.Fatalf("expected a script readiness diagnostic, got (%d, %v)", code, err)
		}
	}

	// Check the script name before any directory entry exists.
	t.Run("missing", check)

	// Now give the script name a link to a missing target.
	t.Run("dangling link", func(t *testing.T) {
		path := filepath.Join(box.uvToolBinDirPath(), "demo")
		if runtime.GOOS == "windows" {
			path += ".exe"
		}
		if err := os.Symlink(filepath.Join(t.TempDir(), "missing"), path); err != nil {
			t.Skipf("cannot create symlink: %v", err)
		}

		check(t)

		// Run must leave the script link in place.
		if _, err := os.Readlink(path); err != nil {
			t.Fatalf("script link was not preserved: %v", err)
		}
	})
}
