package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/adrg/xdg"
)

// recoveryBox isolates successive launch calls while the fake uv keeps reporting
// the package as installed even if its entry point disappears.
func recoveryBox(t *testing.T, script string, autoUpdate bool) (*Box, *launchCounts) {
	t.Helper()

	// Serve the test binary as uv and let each probe run finish independently.
	binary, err := os.Executable()
	if err != nil {
		t.Fatalf("locate test executable for recovery mirror: %v", err)
	}
	server, counts := newLaunchTestServer(t.Context(), testUVArchive(t, binary), 1)
	t.Cleanup(server.Close)
	t.Setenv("UVBOX_TEST_LAUNCH_SERVER", server.URL)
	t.Setenv("GORACE", os.Getenv("GORACE")+" atexit_sleep_ms=0")

	// Point launch at a private home and the offline mirror for this test only.
	home, config := xdg.DataHome, embeddedConfigurationFile
	t.Cleanup(func() {
		xdg.DataHome, embeddedConfigurationFile = home, config
	})
	xdg.DataHome = t.TempDir()
	embeddedConfigurationFile = []byte(fmt.Sprintf(`[package]
name = "probe"
script = %q
[package.version]
auto-update = %t
static = "2.0"
[uv]
mirror = %q
version = "0.11.6"
`, script, autoUpdate, server.URL))

	cfg, err := loadConfiguration()
	if err != nil {
		t.Fatalf("load recovery test configuration: %v", err)
	}
	return GetBox(cfg.ComputeIdentifier(), cfg.PackageName(), nil, xdg.DataHome), counts
}

// TestLaunchRecoversMissingScript checks that a listed package with a deleted
// entry point is repaired once and runs on the very next launch.
func TestLaunchRecoversMissingScript(t *testing.T) {
	box, counts := recoveryBox(t, "probe", false)

	checkLaunch := func(step string, wantInstalls, wantRuns int32) {
		t.Helper()
		if code, err := launch(); err != nil || code != 0 {
			t.Fatalf("%s: launch returned (%d, %v), want (0, nil)", step, code, err)
		}
		if installs, runs := counts.installs.Load(), counts.runs.Load(); installs != wantInstalls || runs != wantRuns {
			t.Fatalf("%s: installs=%d runs=%d, want installs=%d runs=%d", step, installs, runs, wantInstalls, wantRuns)
		}
	}

	// Mark the original installation so an in-place repair cannot pass.
	checkLaunch("initial install", 1, 1)
	sentinel := box.dedicatedSubfolder("old-installation")
	if err := os.Mkdir(sentinel, 0700); err != nil {
		t.Fatalf("mark original installation: %v", err)
	}

	// Simulate an interrupted update that left the package listed.
	script := filepath.Join(box.uvToolBinDirPath(), "probe"+filepath.Ext(box.InstalledUvExecutablePath()))
	if err := os.Remove(script); err != nil {
		t.Fatalf("remove installed probe: %v", err)
	}

	// Repair must reach the app, and a healthy launch must reuse the repair.
	checkLaunch("missing script", 2, 2)
	checkLaunch("healthy relaunch", 2, 3)

	// A clean reinstall replaces the entire environment, including uv.
	if _, err := os.Stat(sentinel); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("old installation marker: got %v, want not found", err)
	}
	if got := counts.checksums.Load(); got != 2 {
		t.Fatalf("uv checksums = %d, want one per download by default", got)
	}
	if got := counts.downloads.Load(); got != 2 {
		t.Fatalf("uv downloads = %d, want initial download and one recovery", got)
	}
}

// TestLaunchWrongScriptBoundsRepairs checks that a configuration typo cannot
// trigger a new reinstall on every launch or run an unintended executable.
func TestLaunchWrongScriptBoundsRepairs(t *testing.T) {
	_, counts := recoveryBox(t, "wrong-script", false)

	// Each launch should identify the typo even after a repair has failed.
	for attempt := 1; attempt <= 3; attempt++ {
		code, err := launch()
		if code != 1 || err == nil || !strings.Contains(err.Error(), "wrong-script") {
			t.Fatalf("launch %d returned (%d, %v), want exit 1 and a wrong-script diagnostic", attempt, code, err)
		}
	}

	// Allow the initial install and at most one repair across all launches.
	if installs, runs := counts.installs.Load(), counts.runs.Load(); installs < 1 || installs > 2 || runs != 0 {
		t.Fatalf("installs=%d runs=%d, want one or two installs and no runs", installs, runs)
	}
}

// TestLaunchKeepsHealthyFallback verifies that a failed update still runs
// the old app and that its exit status never triggers a reinstall.
func TestLaunchKeepsHealthyFallback(t *testing.T) {
	_, counts := recoveryBox(t, "probe", true)

	// The fake listing reports 1.0, so the next launch will request 2.0.
	if code, err := launch(); err != nil || code != 0 {
		t.Fatalf("initial launch returned (%d, %v), want (0, nil)", code, err)
	}

	// Fail resolution, then make the fallback application exit nonzero.
	t.Setenv("UVBOX_TEST_INSTALL_FAILURE", "1")
	t.Setenv("UVBOX_TEST_APP_FAILURE", "1")
	if code, err := launch(); err != nil || code != testAppExitCode {
		t.Fatalf("fallback launch returned (%d, %v), want (%d, nil)", code, err, testAppExitCode)
	}

	// Confirm that the launcher actually attempted the failing update.
	if failures := counts.failures.Load(); failures != 1 {
		t.Fatalf("failed updates = %d, want exactly one", failures)
	}

	// Neither failure should lead to another download or an extra app run.
	if downloads, runs := counts.downloads.Load(), counts.runs.Load(); downloads != 1 || runs != 2 {
		t.Fatalf("downloads=%d runs=%d, want one download and two runs", downloads, runs)
	}
}

// TestFailedRecoveryStops checks that an unsuccessful clean install does
// not cause another reset when uv still reports a stale package.
func TestFailedRecoveryStops(t *testing.T) {
	_, counts := recoveryBox(t, "probe", false)

	// Report an installed package without an executable and fail resolution.
	counts.installs.Store(1)
	t.Setenv("UVBOX_TEST_INSTALL_FAILURE", "1")

	// Neither the original launch nor the next one should retry the reset.
	for attempt := 1; attempt <= 2; attempt++ {
		if code, err := launch(); code != 1 || err == nil {
			t.Fatalf("launch %d returned (%d, %v), want a recovery error", attempt, code, err)
		}
	}
	if failures := counts.failures.Load(); failures != 1 {
		t.Fatalf("failed recovery installs = %d, want exactly one", failures)
	}

	// Once uv reports an empty installation, normal setup can still finish.
	counts.installs.Store(0)
	t.Setenv("UVBOX_TEST_INSTALL_FAILURE", "")
	if code, err := launch(); err != nil || code != 0 {
		t.Fatalf("resume setup returned (%d, %v), want (0, nil)", code, err)
	}
}

// TestLaunchKeepsUnusableScript ensures that an existing but unusable
// executable is not treated as missing, even with an explicit .exe suffix.
func TestLaunchKeepsUnusableScript(t *testing.T) {
	box, counts := recoveryBox(t, "probe.exe", true)

	// Put a directory where the launcher expects an executable.
	script := filepath.Join(box.uvToolBinDirPath(), "probe.exe")
	if err := os.MkdirAll(script, 0700); err != nil {
		t.Fatalf("create unusable entry point: %v", err)
	}
	counts.installs.Store(1)

	// Fail an ordinary update so final verification still sees the directory.
	t.Setenv("UVBOX_TEST_INSTALL_FAILURE", "1")
	code, err := launch()
	if code != 1 || err == nil || !strings.Contains(err.Error(), "verify installation") {
		t.Fatalf("unusable script returned (%d, %v), want a final verification error", code, err)
	}

	// The lookup error should block only the reset, not the update attempt.
	if failures := counts.failures.Load(); failures != 1 {
		t.Fatalf("failed updates = %d, want one despite the lookup error", failures)
	}
	if info, err := os.Stat(script); err != nil || !info.IsDir() {
		t.Fatalf("expected original script directory to survive, got (%v, %v)", info, err)
	}
}
