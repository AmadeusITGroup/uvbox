package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/adrg/xdg"
)

// Distinguish the application's exit status from a launcher failure (1).
const testAppExitCode = 42

// TestMain lets the first-launch test reuse the test binary as the launcher,
// downloaded uv, and installed app. Other tests run normally.
func TestMain(m *testing.M) {
	server := os.Getenv("UVBOX_TEST_LAUNCH_SERVER")
	if server == "" {
		os.Exit(m.Run())
	}

	// The archive and the fake installer each give this binary a new name.
	// Use that name to decide which part of the launch to simulate.
	switch filepath.Base(os.Args[0]) {
	case "uv", "uv.exe":
		if err := runTestUV(server); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}

	case "probe", "probe.exe":
		launchEvent(server, "/run")
		if os.Getenv("UVBOX_TEST_APP_FAILURE") != "" {
			os.Exit(testAppExitCode)
		}

	default:
		xdg.DataHome = os.Getenv("UVBOX_TEST_LAUNCH_HOME")
		embeddedConfigurationFile = []byte(fmt.Sprintf(`[package]
name = "probe"
script = "probe"
[uv]
mirror = "%s"
version = "0.11.6"
verify-checksum = false
`, server))

		launchEvent(server, "/ready")
		main()
	}
}

// launchEvent notifies the test server of a launch step. Only the list event
// returns output, which the launcher reads from uv's stdout.
func launchEvent(server, path string) {
	resp, err := http.Get(server + path)
	if err != nil {
		panic(err)
	}
	defer resp.Body.Close()

	// Fail the child if the server rejected the event or a gate timed out.
	if resp.StatusCode != http.StatusOK {
		panic(path + ": " + resp.Status)
	}

	// Forward the tool listing to the launcher. Other events have empty bodies.
	if _, err := io.Copy(os.Stdout, resp.Body); err != nil {
		panic(err)
	}
}

// runTestUV simulates the two uv commands needed for a first launch.
// All processes share the installation state held by the test server.
func runTestUV(server string) error {
	switch {
	case len(os.Args) >= 3 && os.Args[1] == "tool" && os.Args[2] == "list":
		// Report the package only after the first installer has finished.
		launchEvent(server, "/list")
		return nil

	case len(os.Args) >= 4 && os.Args[2] == "tool" && os.Args[3] == "install":
		// A failed resolution leaves the existing executable untouched.
		if os.Getenv("UVBOX_TEST_INSTALL_FAILURE") != "" {
			launchEvent(server, "/failed-install")
			return fmt.Errorf("simulated resolution failure")
		}

		// Use the tool directory supplied by the real launcher.
		dir := os.Getenv("UV_TOOL_BIN_DIR")
		if err := os.MkdirAll(dir, 0755); err != nil {
			return err
		}

		// Reuse the running fake uv binary as the application executable.
		binary, err := os.ReadFile(os.Args[0])
		if err != nil {
			return err
		}

		// Install it as probe so TestMain runs the app, preserving .exe on Windows.
		script := filepath.Join(dir, "probe"+filepath.Ext(os.Args[0]))
		if err := os.WriteFile(script, binary, 0755); err != nil {
			return err
		}

		// Publish the installation only once the executable is in place.
		launchEvent(server, "/install")
		return nil

	default:
		return fmt.Errorf("unexpected uv command: %v", os.Args)
	}
}

// testUVArchive packages the test binary as dist/uv or dist/uv.exe in a ZIP.
// The launcher must extract and move it into place. The test verifies that
// concurrent launches download the archive once and all reach the app.
func testUVArchive(t *testing.T, binary string) []byte {
	t.Helper()

	file, err := os.Open(binary)
	if err != nil {
		t.Fatalf("open test executable for uv archive: %v", err)
	}
	defer file.Close()

	// Put the executable in a nested directory, as in a uv release archive.
	name := filepath.Base((&Box{}).InstalledUvExecutablePath())
	header := &zip.FileHeader{Name: "dist/" + name}
	header.SetMode(0755)

	// The default ZIP method stores the binary without compressing it.
	var archive bytes.Buffer
	zw := zip.NewWriter(&archive)

	// Create the uv entry with the release path and executable permissions.
	entry, err := zw.CreateHeader(header)
	if err != nil {
		t.Fatalf("create uv archive entry: %v", err)
	}

	// Supply the test binary as uv so the launcher can run it after extraction.
	if _, err := io.Copy(entry, file); err != nil {
		t.Fatalf("copy test executable into uv archive: %v", err)
	}

	// Closing the writer finishes the ZIP directory before the mirror serves it.
	if err := zw.Close(); err != nil {
		t.Fatalf("finish uv archive: %v", err)
	}

	return archive.Bytes()
}

// Avoid accumulating the race detector's one-second exit delay across child
// processes. Keep any other race detector settings supplied by the caller.
func helperEnvironment() []string {
	return append(os.Environ(), "GORACE="+os.Getenv("GORACE")+" atexit_sleep_ms=0")
}

// TestConcurrentFirstLaunch starts four launchers against one empty home.
// Only one should download uv and install the package, but all four apps
// must be able to run together once setup is complete.
func TestConcurrentFirstLaunch(t *testing.T) {
	checkConcurrentLaunch(t, false)
}

// TestConcurrentRecovery checks that waiters reuse a repaired installation
// instead of resetting it again while the first application is running.
func TestConcurrentRecovery(t *testing.T) {
	checkConcurrentLaunch(t, true)
}

// checkConcurrentLaunch exercises the same lock and execution gates for
// both an empty installation and a stale package listing.
func checkConcurrentLaunch(t *testing.T, damaged bool) {
	t.Helper()
	const count = 4

	// Prepare an isolated installation and an offline uv release.
	home := t.TempDir()
	binary, err := os.Executable()
	if err != nil {
		t.Fatalf("locate concurrent launcher test executable: %v", err)
	}
	archive := testUVArchive(t, binary)

	// Bound both synchronization points and unblock them before server shutdown.
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	server, counts := newLaunchTestServer(ctx, archive, count)
	defer server.Close()
	defer cancel()

	// Simulate a previous install whose script is missing. The first launcher
	// downloads uv to inspect the listing, then again during the clean reset.
	var want int32 = 1
	if damaged {
		counts.installs.Store(1)
		want = 2
	}

	runConcurrentLaunchers(t, ctx, cancel, binary, home, server.URL, count)

	// Every waiter should reuse the first launcher's installation.
	if downloads, installs := counts.downloads.Load(), counts.installs.Load(); downloads != want || installs != want {
		t.Fatalf("downloads=%d installs=%d, want %d each", downloads, installs, want)
	}
	if got := counts.checksums.Load(); got != 0 {
		t.Fatalf("verify-checksum=false requested %d checksums", got)
	}
	if runs := counts.runs.Load(); runs != count {
		t.Fatalf("application runs=%d, want %d", runs, count)
	}
}

// launchCounts records events from concurrent HTTP handlers.
type launchCounts struct {
	downloads atomic.Int32
	checksums atomic.Int32
	installs  atomic.Int32
	failures  atomic.Int32
	runs      atomic.Int32
}

// newLaunchTestServer serves the uv archive and shares the fake package state
// across processes. The two gates synchronize launchers and apps separately.
func newLaunchTestServer(ctx context.Context, archive []byte, count int32) (*httptest.Server, *launchCounts) {
	counts := &launchCounts{}
	var ready atomic.Int32
	start := make(chan struct{})
	finish := make(chan struct{})

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ready":
			// Start all first launches together to create contention.
			waitForAll(ctx, w, &ready, count, start)

		case "/list":
			// An empty listing tells the launcher to install the package.
			if counts.installs.Load() > 0 {
				_, _ = fmt.Fprintln(w, "probe v1.0 (path)")
			}

		case "/install":
			counts.installs.Add(1)

		case "/failed-install":
			counts.failures.Add(1)

		case "/run":
			// Holding the lock during app execution would strand the first app here.
			waitForAll(ctx, w, &counts.runs, count, finish)

		default:
			// Serve a sidecar without counting it as a second archive download.
			if strings.HasSuffix(r.URL.Path, ".sha256") {
				counts.checksums.Add(1)
				_, _ = fmt.Fprintf(w, "%x\n", sha256.Sum256(archive))
				return
			}

			// Tests assert the expected download count after all launches.
			counts.downloads.Add(1)
			_, _ = w.Write(archive)
		}
	}))

	return server, counts
}

// waitForAll holds each request until the last process opens the gate.
func waitForAll(ctx context.Context, w http.ResponseWriter, arrivals *atomic.Int32, count int32, gate chan struct{}) {
	if arrivals.Add(1) == count {
		close(gate)
	}

	// A failed child may never arrive. Let cancellation release its peers.
	select {
	case <-gate:
	case <-ctx.Done():
		http.Error(w, ctx.Err().Error(), http.StatusRequestTimeout)
	}
}

// runConcurrentLaunchers starts independent processes sharing one installation.
func runConcurrentLaunchers(t *testing.T, ctx context.Context, cancel context.CancelFunc, binary, home, server string, count int) {
	t.Helper()

	// Cancel the other launchers on failure rather than waiting at a gate.
	results := make(chan error, count)
	for range count {
		go func() {
			cmd := exec.CommandContext(ctx, binary)
			cmd.Env = append(helperEnvironment(),
				"UVBOX_TEST_LAUNCH_HOME="+home,
				"UVBOX_TEST_LAUNCH_SERVER="+server,
			)

			out, err := cmd.CombinedOutput()
			if err != nil {
				err = fmt.Errorf("%w: %s", err, out)
				cancel()
			}
			results <- err
		}()
	}

	// Collect every result before the temporary installation is removed.
	for range count {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
}

// TestInstallationLockProcessExit holds one installation lock while two
// successive child processes lock a different installation and exit without
// cleanup. This checks both per-installation isolation and OS lock release.
func TestInstallationLockProcessExit(t *testing.T) {
	if home := os.Getenv("UVBOX_TEST_LOCK_HOME"); home != "" {
		box := GetBox("second", "probe", nil, home)
		err := box.withInstallationLock(func() error {
			// Skip deferred cleanup, as happens when a launcher is killed.
			os.Exit(0)
			return nil
		})
		t.Fatalf("acquire second installation lock: %v", err)
	}

	// The parent gives both children the same isolated home and a shared
	// deadline so a lock that never releases cannot stall the test.
	home := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	// Hold one installation throughout. The other must remain independent
	// and be immediately reusable after its first owner exits abruptly.
	box := GetBox("first", "probe", nil, home)
	err := box.withInstallationLock(func() error {
		// Run this test in child mode twice against the same second installation.
		testPattern := "^" + regexp.QuoteMeta(t.Name()) + "$"
		for range 2 {
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run="+testPattern)
			cmd.Env = append(helperEnvironment(), "UVBOX_TEST_LOCK_HOME="+home)

			// Wait for each child to exit. The next one must acquire the lock
			// even though its predecessor skipped deferred cleanup.
			if out, err := cmd.CombinedOutput(); err != nil {
				return fmt.Errorf("lock second installation: %w: %s", err, out)
			}
		}

		return nil
	})
	if err != nil {
		t.Fatalf("check installation lock reuse after child exit: %v", err)
	}
}
