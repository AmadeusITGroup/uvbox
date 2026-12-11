package main

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"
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
	const url = "https://example.invalid"

	// These tests share the default transport, so restore it after each case.
	checkTimeout := func(t *testing.T, maxWait time.Duration) {
		original := http.DefaultTransport
		t.Cleanup(func() { http.DefaultTransport = original })
		http.DefaultTransport = timeoutTransport{t: t, maxWait: maxWait}
	}

	t.Run("dynamic version", func(t *testing.T) {
		checkTimeout(t, 5*time.Second)

		var cfg Configuration
		cfg.Package.Version.Dynamic = url
		_, err := cfg.PackageVersion()
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected version check timeout, got %v", err)
		}
	})

	t.Run("remote constraints", func(t *testing.T) {
		checkTimeout(t, 30*time.Second)

		_, err := prepareConstraintsFile(url)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected constraints timeout, got %v", err)
		}
	})

	t.Run("uv archive", func(t *testing.T) {
		checkTimeout(t, 5*time.Minute)

		_, err := downloadArchiveContent(url)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected archive timeout, got %v", err)
		}
	})
}
