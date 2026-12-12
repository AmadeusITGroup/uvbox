package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestBuildGoflagsEnv_WheelsMode is the regression guard for the bug
// introduced in f19680f (PR #14): an ldflags string containing "-X" was
// fed into GOFLAGS unquoted, which Go's parser split on whitespace and
// rejected with "unknown flag -X". The output MUST wrap the entry in
// single quotes so Go's GOFLAGS parser (cmd/internal/quoted.Split) keeps
// the whole ldflags expression as one token.
func TestBuildGoflagsEnv_WheelsMode(t *testing.T) {
	got, err := buildGoflagsEnv("-s -w -X main.INSTALL_WHEELS=yes")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := "GOFLAGS='-ldflags=-s -w -X main.INSTALL_WHEELS=yes'"
	if got != want {
		t.Fatalf("\n  got:  %q\n  want: %q", got, want)
	}
}

func TestBuildGoflagsEnv_PypiMode(t *testing.T) {
	got, err := buildGoflagsEnv("-s -w")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := "GOFLAGS='-ldflags=-s -w'"
	if got != want {
		t.Fatalf("\n  got:  %q\n  want: %q", got, want)
	}
}

func TestBuildGoflagsEnv_RejectsSingleQuote(t *testing.T) {
	_, err := buildGoflagsEnv("-s -w -X main.NOTE=it's-broken")
	if err == nil {
		t.Fatal("expected error for ldflags containing a single quote")
	}
	if !strings.Contains(err.Error(), "single quote") {
		t.Fatalf("error should mention single quote, got: %v", err)
	}
}

func TestValidateBuildInputs(t *testing.T) {
	originalOutput, originalNfpm := Output, Nfpm
	t.Cleanup(func() { Output, Nfpm = originalOutput, originalNfpm })
	Output, Nfpm = t.TempDir(), ""

	// A PyPI build does not require any wheel files.
	if err := validateBuildInputs(nil); err != nil {
		t.Fatal(err)
	}

	// Reject missing wheels before extracting the launcher or loading its config.
	missing := filepath.Join(Output, "missing.whl")
	if err := validateBuildInputs([]string{missing}); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected a missing wheel error, got %v", err)
	}

	if err := validateBuildInputs([]string{Output}); err == nil {
		t.Fatal("expected a directory to be rejected as a wheel")
	}
}

func TestNfpmRequiredOnlyForLinuxPackages(t *testing.T) {
	// Only Go should be discoverable, even on machines with nfpm installed.
	bin := t.TempDir()
	goName := "go"
	if runtime.GOOS == "windows" {
		goName += ".exe"
	}
	if err := os.WriteFile(filepath.Join(bin, goName), nil, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)

	output, nfpm, darwin, linux, windows := Output, Nfpm, Darwin, Linux, Windows
	t.Cleanup(func() { Output, Nfpm, Darwin, Linux, Windows = output, nfpm, darwin, linux, windows })
	Output = t.TempDir()

	for _, tt := range []struct {
		name                   string
		darwin, linux, windows bool
		config                 string
		wantMissing            bool
	}{
		{name: "windows", windows: true, config: "nfpm.yaml"},
		{name: "darwin", darwin: true, config: "nfpm.yaml"},
		{name: "linux without packages", linux: true},
		{name: "linux", linux: true, config: "nfpm.yaml", wantMissing: true},
		{name: "mixed", linux: true, windows: true, config: "nfpm.yaml", wantMissing: true},
		{name: "all by default", config: "nfpm.yaml", wantMissing: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			Darwin, Linux, Windows, Nfpm = tt.darwin, tt.linux, tt.windows, tt.config
			err := validateBuildInputs(nil)
			if tt.wantMissing {
				if !errors.Is(err, exec.ErrNotFound) || !strings.Contains(err.Error(), "nfpm") {
					t.Fatalf("expected missing nfpm, got %v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
		})
	}
}
