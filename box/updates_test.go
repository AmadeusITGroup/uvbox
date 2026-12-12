package main

import (
	"bytes"
	"flag"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/adrg/xdg"
	"github.com/pelletier/go-toml/v2"
)

// An empty response simulates an outage. Count requests even on failure so
// a successful fallback cannot hide an unnecessary network call.
func responseServer(t *testing.T, response string, wantRequests int32) *httptest.Server {
	t.Helper()
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		if response == "" {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = fmt.Fprint(w, response)
	}))
	t.Cleanup(func() {
		server.Close()
		if got := requests.Load(); got != wantRequests {
			t.Errorf("got %d requests, want %d", got, wantRequests)
		}
	})
	return server
}

func TestVersionForLaunch(t *testing.T) {
	// Installed tools start at 1.0. Only first installs lack a fallback.
	tests := []struct {
		name         string
		firstRun     bool
		autoUpdate   bool
		static       string
		unpinned     bool
		response     string
		wantRequests int32
		wantVersion  string
		wantInstall  bool
		wantError    bool
	}{
		{
			name:         "first install",
			firstRun:     true,
			response:     "2.0",
			wantRequests: 1,
			wantVersion:  "2.0",
			wantInstall:  true,
		},
		{
			name:         "failed first lookup",
			firstRun:     true,
			wantRequests: 1,
			wantError:    true,
		},

		{name: "updates disabled"},

		{
			name:         "already current",
			autoUpdate:   true,
			response:     "1.0",
			wantRequests: 1,
			wantVersion:  "1.0",
		},
		{
			name:         "new version",
			autoUpdate:   true,
			response:     "2.0",
			wantRequests: 1,
			wantVersion:  "2.0",
			wantInstall:  true,
		},
		{
			name:        "static wins over dynamic",
			autoUpdate:  true,
			static:      "2.0",
			wantVersion: "2.0",
			wantInstall: true,
		},
		{
			name:        "upgrade without a version source",
			autoUpdate:  true,
			unpinned:    true,
			wantInstall: true,
		},

		{
			name:         "server unavailable",
			autoUpdate:   true,
			wantRequests: 1,
		},
		{
			name:         "blank first line",
			autoUpdate:   true,
			response:     "  \n2.0",
			wantRequests: 1,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server := responseServer(t, tc.response, tc.wantRequests)

			var cfg Configuration
			cfg.Package.Version = PackageVersionConfiguration{AutoUpdate: tc.autoUpdate, Static: tc.static}
			if !tc.unpinned {
				cfg.Package.Version.Dynamic = server.URL
			}

			current := "1.0"
			if tc.firstRun {
				current = ""
			}

			version, install, err := cfg.versionForLaunch(server.Client(), current, !tc.firstRun)
			if (err != nil) != tc.wantError {
				t.Fatalf("got error %v, want error %t", err, tc.wantError)
			}

			if version != tc.wantVersion || install != tc.wantInstall {
				t.Errorf("got version %q, install %t, want version %q, install %t",
					version, install, tc.wantVersion, tc.wantInstall)
			}
		})
	}
}

func TestLauncherUpdates(t *testing.T) {
	// Run only the launcher in a child process because CLI commands call os.Exit.
	if home := os.Getenv("UVBOX_TEST_UPDATE_HOME"); home != "" {
		xdg.DataHome = home
		embeddedConfigurationFile = []byte(os.Getenv("UVBOX_TEST_UPDATE_CONFIG"))
		os.Args = append([]string{"cowsay"}, flag.Args()...)
		main()
		return
	}

	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	// Download uv once. Each sequential subtest pins its own starting version
	// so it can also run alone or after another case changed the installation.
	home := t.TempDir()
	const baseConfig = `[package]
name = "cowsay"
script = "cowsay"
[package.version]
auto-update = true
`
	var cfg Configuration
	if err := toml.Unmarshal([]byte(baseConfig), &cfg); err != nil {
		t.Fatal(err)
	}
	box := installedTestBox(t, home, cfg.ComputeIdentifier(), cfg.PackageName())

	for _, tc := range []struct {
		name            string
		startVersion    string
		args            []string
		response        string
		constraintsDown bool

		wantRequests   int32
		wantOutput     string
		wantDiagnostic string
		wantFailure    bool
		wantVersion    string
	}{
		// Local commands skip the lookup even when automatic updates are enabled.
		{
			name:         "local command",
			startVersion: "6.0",
			args:         []string{"self", "path"},
			wantOutput:   "data folder:",
			wantVersion:  "6.0",
		},

		// Normal launches must run cowsay and leave the expected version installed.
		{
			name:         "automatic upgrade",
			startVersion: "6.0",
			args:         []string{"-t", "upgrade"},
			response:     "6.1",
			wantRequests: 1,
			wantOutput:   "upgrade",
			wantVersion:  "6.1",
		},
		{
			name:         "automatic downgrade",
			startVersion: "6.1",
			args:         []string{"-t", "downgrade"},
			response:     "6.0",
			wantRequests: 1,
			wantOutput:   "downgrade",
			wantVersion:  "6.0",
		},
		{
			name:           "automatic fallback",
			startVersion:   "6.0",
			args:           []string{"-t", "offline"},
			wantRequests:   1,
			wantOutput:     "offline",
			wantDiagnostic: "Could not check version",
			wantVersion:    "6.0",
		},
		{
			name:            "automatic update with unavailable constraints",
			startVersion:    "6.0",
			constraintsDown: true,
			args:            []string{"-t", "fallback"},
			response:        "6.1",
			wantRequests:    1,
			wantOutput:      "fallback",
			wantDiagnostic:  "Failed to update",
			wantVersion:     "6.0",
		},
		{
			name:           "automatic update with unavailable release",
			startVersion:   "6.0",
			args:           []string{"-t", "fallback"},
			response:       "9999.0.0",
			wantRequests:   1,
			wantOutput:     "fallback",
			wantDiagnostic: "Failed to update",
			wantVersion:    "6.0",
		},

		// Manual updates require a usable version before invoking the installer.
		{
			name:           "failed manual lookup",
			startVersion:   "6.0",
			args:           []string{"self", "update"},
			wantRequests:   1,
			wantDiagnostic: "check version for cowsay",
			wantFailure:    true,
			wantVersion:    "6.0",
		},
		{
			name:           "blank manual version",
			startVersion:   "6.0",
			args:           []string{"self", "update"},
			response:       " \n",
			wantRequests:   1,
			wantDiagnostic: "dynamic version is empty",
			wantFailure:    true,
			wantVersion:    "6.0",
		},
		{
			name:         "manual update",
			startVersion: "6.0",
			args:         []string{"self", "update"},
			response:     "6.1",
			wantRequests: 1,
			wantOutput:   "Updated from 6.0 to 6.1",
			wantVersion:  "6.1",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := box.InstallPackage(tc.startVersion, ""); err != nil {
				t.Fatal(err)
			}
			assertInstalledVersion(t, box, tc.startVersion)

			server := responseServer(t, tc.response, tc.wantRequests)
			config := baseConfig + fmt.Sprintf("dynamic = %q", server.URL)

			if tc.constraintsDown {
				pins := responseServer(t, "", 1)
				config += fmt.Sprintf("\n[package.constraints]\ndynamic = %q", pins.URL)
			}

			args := append([]string{"-test.run=^TestLauncherUpdates$", "--"}, tc.args...)
			cmd := exec.Command(binary, args...)
			cmd.Env = append(os.Environ(), "UVBOX_TEST_UPDATE_HOME="+home, "UVBOX_TEST_UPDATE_CONFIG="+config)

			// A warning on stderr alone does not prove that the app ran.
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			out, err := cmd.Output()
			if (err != nil) != tc.wantFailure {
				t.Fatalf("launcher returned %v, want failure %t: %s", err, tc.wantFailure, stderr.String())
			}
			if tc.wantOutput != "" && !strings.Contains(string(out), tc.wantOutput) {
				t.Errorf("expected %q on stdout, got %s", tc.wantOutput, out)
			}
			if tc.wantDiagnostic != "" && !strings.Contains(stderr.String(), tc.wantDiagnostic) {
				t.Errorf("expected %q on stderr, got %s", tc.wantDiagnostic, stderr.String())
			}

			// Confirm the actual installation after both successful and failed updates.
			assertInstalledVersion(t, box, tc.wantVersion)
		})
	}
}

func assertInstalledVersion(t *testing.T, box *Box, want string) {
	t.Helper()

	got, err := box.InstalledPackageVersion()
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("installed version = %s, want %s", got, want)
	}
}
