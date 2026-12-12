package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/pterm/pterm"
)

// Capture both debug and trace without changing the environment visible to uv.
func captureTrace(t *testing.T) *bytes.Buffer {
	t.Helper()
	var log bytes.Buffer
	original := logger
	t.Cleanup(func() { logger = original })
	logger = logger.WithLevel(pterm.LogLevelTrace).WithWriter(&log)
	return &log
}

func TestLauncherDiagnosticsKeepEnvironmentPrivate(t *testing.T) {
	log := captureTrace(t)
	t.Setenv("APP_TOKEN", "inherited-canary")
	const index = "UV_INDEX_URL=https://name:configured-canary@example.invalid?key=value"
	extra := []string{
		index,
		"UV_NATIVE_TLS=true",
		"malformed-canary",
		"=empty-name-canary",
		"https://name:url-canary@example.invalid?key=value",
	}
	b := GetBox("test", "demo", extra, t.TempDir())

	// Show configured names only. A malformed entry could itself be a secret.
	if !strings.Contains(log.String(), "[UV_INDEX_URL UV_NATIVE_TLS]") {
		t.Error("expected the configured variable names in order")
	}
	if strings.Contains(log.String(), "APP_TOKEN") || strings.Contains(log.String(), "canary") {
		t.Error("logged an inherited name, a value or a malformed entry")
	}

	// Logging must leave the child's environment intact.
	env, err := b.commandsEnvironment()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(env, index) || !slices.Contains(env, "APP_TOKEN=inherited-canary") {
		t.Fatal("configured and inherited values should still reach the child")
	}

	// No uv executable exists in this temporary box. Exercise launch failures
	// without running an actual install or passing credentials to a server.
	if err := b.InstallPackage("1", ""); err == nil {
		t.Fatal("expected missing uv")
	}
	if strings.Contains(log.String(), "canary") {
		t.Error("launcher logged environment values")
	}
	if _, err := b.RunUv([]string{"--index-url", index}); err == nil || strings.Contains(err.Error(), "canary") {
		t.Error("expected a launch error without the uv arguments")
	}
}

// A server can echo credentials in its status text. Transports and redirect
// handlers can also include the original URL in a nested error.
type diagnosticTransport string

func (tr diagnosticTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	err := fmt.Errorf("contacting %s: %w", req.URL, context.DeadlineExceeded)
	switch tr {
	case "timeout":
		return nil, err
	case "body":
		return &http.Response{StatusCode: 200, Body: io.NopCloser(iotest.ErrReader(err))}, nil
	default:
		return &http.Response{StatusCode: 404, Status: "404 canary", Body: http.NoBody}, nil
	}
}

func TestLauncherDiagnosticsKeepURLsPrivate(t *testing.T) {
	log := captureTrace(t)
	// URL.Redacted alone would still expose the username, path and query.
	const url = "https://canary:canary@example.invalid/canary?token=canary"
	b := GetBox("test", "demo", nil, t.TempDir())
	b.SetUvInstallationReleasesMirror(url)

	for _, failure := range []diagnosticTransport{"status", "timeout", "body"} {
		client := &http.Client{Transport: failure}
		b.clients.archive = client
		_, versionErr := readVersionFromRemote(client, url)
		_, constraintsErr := prepareConstraintsFile(client, url)
		_, archiveErr := b.downloadUv()
		for resource, err := range map[string]error{"version": versionErr, "constraints": constraintsErr, "uv": archiveErr} {
			if err == nil || strings.Contains(err.Error(), "canary") || !strings.Contains(err.Error(), resource) {
				t.Errorf("expected a useful %s error without credentials, got %v", resource, err)
			} else if failure != "status" && !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("%s timeout lost its cause", resource)
			} else if failure == "status" && !strings.Contains(err.Error(), "404") {
				t.Errorf("%s failure lost its status code", resource)
			}
		}
	}
	if strings.Contains(log.String(), "canary") {
		t.Error("launcher logged a private URL")
	}
}

// Run the real CLI in a subprocess so logger initialization and os.Exit work
// normally. No download is needed for the local "self path" command.
func TestLauncherDiagnosticsOnStderr(t *testing.T) {
	if os.Getenv("UVBOX_TEST_SELF_PATH") == "1" {
		embeddedConfigurationFile = []byte(`
			[package]
			name = "demo"
			script = "demo"
			[uv]
			environment = ["UV_INDEX_URL=https://name:canary@example.invalid"]
			mirror = "https://example.invalid/canary"
		`)
		os.Args = []string{"demo", "self", "path"}
		main()
		return
	}

	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^TestLauncherDiagnosticsOnStderr$")
	cmd.Env = append(os.Environ(), "UVBOX_TEST_SELF_PATH=1", "UVBOX_TRACE=1", "XDG_DATA_HOME="+t.TempDir())
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.Output()
	if err != nil {
		t.Fatalf("self path failed: %v", err)
	}
	if !strings.HasPrefix(string(stdout), "data folder: ") || !strings.Contains(stderr.String(), "Running hidden CLI command") {
		t.Error("expected paths on stdout and trace diagnostics on stderr")
	}
	if strings.Contains(stderr.String(), "canary") {
		t.Error("configuration trace leaked a credential")
	}
}
