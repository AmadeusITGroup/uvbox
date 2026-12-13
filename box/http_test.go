package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/pelletier/go-toml/v2"
)

func TestLauncherHTTPTimeouts(t *testing.T) {
	tests := []struct {
		name        string
		config      string
		version     time.Duration
		constraints time.Duration
		archive     time.Duration
	}{
		{
			name:        "defaults",
			version:     5 * time.Second,
			constraints: 30 * time.Second,
			archive:     5 * time.Minute,
		},
		{
			name:        "override only the version check",
			config:      `package.version.timeout = "1500ms"`,
			version:     1500 * time.Millisecond,
			constraints: 30 * time.Second,
			archive:     5 * time.Minute,
		},
		{
			name: "independent download timeouts",
			config: `package.constraints.timeout = "1m30s"
uv.download-timeout = "10m"`,
			version:     5 * time.Second,
			constraints: 90 * time.Second,
			archive:     10 * time.Minute,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// Build the launcher's clients from the same TOML a user would supply.
			var cfg Configuration
			if err := toml.Unmarshal([]byte(tc.config), &cfg); err != nil {
				t.Fatal(err)
			}
			clients := cfg.httpClients()

			// Exercise the dynamic version lookup with its own deadline.
			t.Run("version", func(t *testing.T) {
				checkHTTPTimeout(t, clients.version, tc.version, false, func(url string) error {
					cfg.Package.Version.Dynamic = url
					_, err := cfg.PackageVersion(clients.version)
					return err
				})
			})

			// Constraints downloads must not inherit the version lookup timeout.
			t.Run("constraints", func(t *testing.T) {
				checkHTTPTimeout(t, clients.constraints, tc.constraints, false, func(url string) error {
					_, err := prepareConstraintsFile(clients.constraints, url)
					return err
				})
			})

			// Use the same download path for stalls before and after the headers.
			archive := func(url string) error {
				_, err := downloadArchiveContent(clients.archive, url)
				return err
			}

			t.Run("archive", func(t *testing.T) {
				checkHTTPTimeout(t, clients.archive, tc.archive, false, archive)
			})

			t.Run("archive body", func(t *testing.T) {
				checkHTTPTimeout(t, clients.archive, tc.archive, true, archive)
			})
		})
	}
}

// checkHTTPTimeout verifies that the launcher cancels a stalled request at the
// configured deadline and reports the timeout without exposing the request URL.
// When stallBody is true, the server sends headers before it stops responding.
func checkHTTPTimeout(
	t *testing.T,
	client *http.Client,
	want time.Duration,
	stallBody bool,
	request func(string) error,
) {
	t.Helper()

	// Distinguish configuration errors from failures to enforce the deadline.
	if client.Timeout != want {
		t.Fatalf("timeout = %s, want %s", client.Timeout, want)
	}

	// Stall before or after headers on an in-memory connection so only virtual time passes.
	synctest.Test(t, func(t *testing.T) {
		canceled := false
		server := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Flushing forces the client to wait in a body read rather than in Get.
			if stallBody {
				if err := http.NewResponseController(w).Flush(); err != nil {
					t.Errorf("flush headers: %v", err)
				}
			}

			// Only the client should end the request.
			<-r.Context().Done()
			canceled = true
		}))

		// Replace only the transport, keeping the launcher's timeout policy.
		client.Transport = server.Client().Transport

		// Measure the entire request, including any time spent reading the body.
		start := time.Now()
		err := request(server.URL + "?token=secret")
		elapsed := time.Since(start)

		// Verify the cause and exact deadline, not just that the request failed.
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected deadline exceeded, got %v", err)
		}
		if elapsed != want {
			t.Errorf("timed out after %s, want %s", elapsed, want)
		}

		// The user should see which operation timed out, but never the token.
		if strings.Contains(err.Error(), "secret") || !strings.Contains(err.Error(), "request timed out") {
			t.Errorf("expected redacted timeout, got %v", err)
		}
		if stallBody && !strings.Contains(err.Error(), "read uv archive") {
			t.Errorf("expected archive body read timeout, got %v", err)
		}

		// Wait for the handler to observe cancellation before reading its result.
		synctest.Wait()
		if !canceled {
			t.Error("server did not observe request cancellation")
		}
	})
}
