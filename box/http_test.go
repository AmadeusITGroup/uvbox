package main

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/pelletier/go-toml/v2"
)

// Inspect each request before it reaches the network. Simulate expiration
// immediately so the tests never have to wait for the real download timeout.
type timeoutTransport struct {
	t       *testing.T
	maxWait time.Duration
}

func (tr timeoutTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	deadline, ok := req.Context().Deadline()
	if !ok {
		tr.t.Error("request has no deadline")
	} else if remaining := time.Until(deadline); remaining <= 0 || remaining > tr.maxWait {
		tr.t.Errorf("request deadline in %s, expected at most %s", remaining, tr.maxWait)
	}

	return nil, context.DeadlineExceeded
}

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
			var cfg Configuration
			if err := toml.Unmarshal([]byte(tc.config), &cfg); err != nil {
				t.Fatal(err)
			}

			// Each launcher owns its clients. Other tests can keep using the real network.
			clients := cfg.httpClients()
			check := func(name string, client *http.Client, want time.Duration) {
				t.Helper()
				if client.Timeout != want {
					t.Fatalf("%s timeout = %s, want %s", name, client.Timeout, want)
				}
				client.Transport = timeoutTransport{t: t, maxWait: want}
			}
			check("version", clients.version, tc.version)
			check("constraints", clients.constraints, tc.constraints)
			check("archive", clients.archive, tc.archive)

			const url = "https://example.invalid"
			cfg.Package.Version.Dynamic = url

			if _, err := cfg.PackageVersion(clients.version); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("expected version check timeout, got %v", err)
			}

			if _, err := prepareConstraintsFile(clients.constraints, url); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("expected constraints timeout, got %v", err)
			}

			if _, err := downloadArchiveContent(clients.archive, url); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("expected archive timeout, got %v", err)
			}
		})
	}
}
