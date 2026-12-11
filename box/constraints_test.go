package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMissingConstraintsStopsInstall(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()
	b := GetBox("test", "demo", nil, t.TempDir())
	err := b.InstallPackage("1", server.URL)
	if err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("expected constraints error before running uv, got %v", err)
	}
}
