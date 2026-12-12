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

func TestBuildGoflagsEnv_PyPIMode(t *testing.T) {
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
	b := builder{options: buildOptions{output: t.TempDir()}}

	// A PyPI build does not require any wheel files.
	if err := b.validateBuildInputs(); err != nil {
		t.Fatal(err)
	}

	b.wheels = []string{b.options.output}
	if err := b.validateBuildInputs(); err == nil {
		t.Fatal("expected a directory to be rejected as a wheel")
	}
}

func TestRootCommandRejectsMissingWheel(t *testing.T) {
	// Reject missing wheels before extracting the launcher or loading its config.
	missing := filepath.Join(t.TempDir(), "missing.whl")
	cmd := newRootCommand()
	cmd.SilenceUsage, cmd.SilenceErrors = true, true
	cmd.SetArgs([]string{"wheel", missing})
	if err := cmd.Execute(); !errors.Is(err, os.ErrNotExist) || !strings.Contains(err.Error(), missing) {
		t.Fatalf("expected a missing wheel error, got %v", err)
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

	// A missing configuration stops builds that pass validation before compilation.
	missingConfig := filepath.Join(t.TempDir(), "uvbox.toml")
	for _, tt := range []struct {
		name        string
		flags       []string
		wantMissing bool
	}{
		{"windows", []string{"-w", "--nfpm", "nfpm.yaml"}, false},
		{"darwin", []string{"--darwin", "--nfpm", "nfpm.yaml"}, false},
		{"linux without packages", []string{"-l"}, false},
		{"linux", []string{"--linux", "--nfpm", "nfpm.yaml"}, true},
		{"mixed", []string{"-l", "--windows", "--nfpm", "nfpm.yaml"}, true},
		{"all by default", []string{"--nfpm", "nfpm.yaml"}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cmd := newRootCommand()
			cmd.SilenceUsage, cmd.SilenceErrors = true, true
			cmd.SetArgs(append([]string{"pypi", "--no-banner", "--config", missingConfig}, tt.flags...))
			err := cmd.Execute()
			if tt.wantMissing {
				if !errors.Is(err, exec.ErrNotFound) || !strings.Contains(err.Error(), "nfpm") {
					t.Fatalf("expected missing nfpm, got %v", err)
				}
			} else if !errors.Is(err, os.ErrNotExist) || !strings.Contains(err.Error(), missingConfig) {
				t.Fatalf("expected validation to reach config loading, got %v", err)
			}
		})
	}
}

func TestRootCommandIsolatesWheelAndPyPIBuilds(t *testing.T) {
	t.Chdir(t.TempDir())
	// Stop both builds at script validation, after staging but before compilation.
	if err := os.WriteFile("wheel.toml", []byte(`package.name = "demo"`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("uvbox.toml", nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("demo.whl", nil, 0600); err != nil {
		t.Fatal(err)
	}

	// Construct both roots first so registering defaults cannot mask shared flags.
	wheel, pypi := newRootCommand(), newRootCommand()
	wheel.SilenceUsage, wheel.SilenceErrors = true, true
	wheel.SetArgs([]string{
		"wheel", "demo.whl", "-c", "wheel.toml", "-o", "custom", "-d", "--arm",
		"--no-banner", "--release-version", "1.2.3", "--nfpm", "nfpm.yaml",
	})
	if err := wheel.Execute(); err == nil || !strings.Contains(err.Error(), "package.script must not be empty") {
		t.Fatalf("expected wheel config to lack a script, got %v", err)
	}

	// A PyPI build must not try to validate or stage the previous wheel.
	if err := os.Remove("demo.whl"); err != nil {
		t.Fatal(err)
	}
	pypi.SilenceUsage, pypi.SilenceErrors = true, true
	pypi.SetArgs([]string{"pypi"})
	cmd, err := pypi.ExecuteC()
	if err == nil || !strings.Contains(err.Error(), "package.name must not be empty") {
		t.Fatalf("expected auto-detected config to lack a name, got %v", err)
	}
	for flag, want := range map[string]string{
		"config": "", "output": "dist", "nfpm": "", "release-version": "0.0.0", "no-banner": "false",
		"darwin": "false", "linux": "false", "windows": "false", "amd": "false", "arm": "false",
	} {
		f := cmd.Flags().Lookup(flag)
		if f == nil {
			t.Fatalf("pypi lacks --%s", flag)
		}
		if got := f.Value.String(); got != want {
			t.Errorf("pypi --%s = %q, want %q", flag, got, want)
		}
	}
}
