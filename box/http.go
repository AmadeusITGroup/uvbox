package main

import (
	"cmp"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"
)

// An omitted timeout leaves the zero value, which selects the resource's default.
type timeout time.Duration

func (t *timeout) UnmarshalText(text []byte) error {
	d, err := time.ParseDuration(string(text))
	if err != nil || d <= 0 {
		return fmt.Errorf("expected a positive duration, got %q", text)
	}
	*t = timeout(d)
	return nil
}

type httpClients struct {
	version     *http.Client
	constraints *http.Client
	archive     *http.Client
}

func (c Configuration) httpClients() httpClients {
	return httpClients{
		version:     &http.Client{Timeout: cmp.Or(time.Duration(c.Package.Version.Timeout), 5*time.Second)},
		constraints: &http.Client{Timeout: cmp.Or(time.Duration(c.Package.Constraints.Timeout), 30*time.Second)},
		archive:     &http.Client{Timeout: cmp.Or(time.Duration(c.Uv.DownloadTimeout), 5*time.Minute)},
	}
}

// fetch logs only the resource label and numeric status. URLs and server-supplied
// status text can contain credentials. The caller closes a successful response.
func fetch(client *http.Client, resource, url string) (io.ReadCloser, error) {
	logger.Debug("Fetching", logger.Args("resource", resource))
	resp, err := client.Get(url)
	if err != nil {
		return nil, fmt.Errorf("fetch %s: %w", resource, requestError{err})
	}
	logger.Debug("Received response", logger.Args("resource", resource, "status", resp.StatusCode))
	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close()
		return nil, fmt.Errorf("fetch %s: HTTP %d %s", resource, resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	return responseBody{resp.Body, resource}, nil
}

// Even nested errors can include the original URL. Preserve the cause for
// errors.Is and errors.As without printing its contents.
type requestError struct{ cause error }

func (e requestError) Unwrap() error { return e.cause }

func (e requestError) Error() string {
	var dnsErr *net.DNSError
	var certErr *tls.CertificateVerificationError
	switch {
	case errors.Is(e.cause, context.DeadlineExceeded):
		return "request timed out"
	case errors.Is(e.cause, context.Canceled):
		return "request canceled"
	case errors.As(e.cause, &dnsErr):
		return "DNS lookup failed"
	case errors.As(e.cause, &certErr):
		return "TLS certificate verification failed"
	default:
		return "HTTP request failed"
	}
}

// A transport may report an error after headers arrive. Apply the same
// redaction during streaming, preserving EOF for io.Copy and io.ReadAll.
type responseBody struct {
	io.ReadCloser
	resource string
}

func (b responseBody) Read(buf []byte) (int, error) {
	n, err := b.ReadCloser.Read(buf)
	if err != nil && err != io.EOF {
		return n, fmt.Errorf("read %s: %w", b.resource, requestError{err})
	}
	return n, err
}
