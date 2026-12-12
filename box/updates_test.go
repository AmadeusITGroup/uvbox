package main

import (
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
func versionServer(t *testing.T, response string, wantRequests int32) *httptest.Server {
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
			t.Errorf("got %d version requests, want %d", got, wantRequests)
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
			server := versionServer(t, tc.response, tc.wantRequests)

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

	// Share a real, isolated uv installation across commands. A failed manual
	// lookup must leave the pinned version untouched.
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
	if err := box.InstallPackage("6.0", ""); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name         string
		args         []string
		response     string
		wantRequests int32
		wantOutput   string
		wantFailure  bool
	}{
		// Local commands skip the lookup even when automatic updates are enabled.
		{
			name:       "local command",
			args:       []string{"self", "path"},
			wantOutput: "data folder:",
		},
		{
			name:         "automatic fallback",
			args:         []string{"-t", "offline"},
			wantRequests: 1,
			wantOutput:   "offline",
		},

		// Manual updates require a usable version before invoking the installer.
		{
			name:         "failed manual lookup",
			args:         []string{"self", "update"},
			wantRequests: 1,
			wantOutput:   "Could not check version",
			wantFailure:  true,
		},
		{
			name:         "blank manual version",
			args:         []string{"self", "update"},
			response:     " \n",
			wantRequests: 1,
			wantOutput:   "dynamic version is empty",
			wantFailure:  true,
		},
		{
			name:         "manual update",
			args:         []string{"self", "update"},
			response:     "6.1",
			wantRequests: 1,
			wantOutput:   "Updated from 6.0 to 6.1",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := versionServer(t, tc.response, tc.wantRequests)
			config := baseConfig + fmt.Sprintf("dynamic = %q", server.URL)

			args := append([]string{"-test.run=^TestLauncherUpdates$", "--"}, tc.args...)
			cmd := exec.Command(binary, args...)
			cmd.Env = append(os.Environ(), "UVBOX_TEST_UPDATE_HOME="+home, "UVBOX_TEST_UPDATE_CONFIG="+config)

			out, err := cmd.CombinedOutput()
			if (err != nil) != tc.wantFailure || !strings.Contains(string(out), tc.wantOutput) {
				t.Errorf("launcher returned %v, wanted %q in output:\n%s", err, tc.wantOutput, out)
			}
		})
	}
}
