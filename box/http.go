package main

import (
	"cmp"
	"fmt"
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
