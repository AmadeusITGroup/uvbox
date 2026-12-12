package main

import (
	"errors"
	"os"
	"strings"
	"testing"
)

func TestForwardArgumentsAndReturnCode(t *testing.T) {
	box := installedTestBoxWithPackage(t, t.TempDir(), "cowsay", "6.1", "")

	// A usage error belongs to the application, not the launcher.
	for _, tt := range []struct {
		arg  string
		want int
	}{
		{"--help", 0},
		{"--bad-argument", 2},
	} {
		t.Run(tt.arg, func(t *testing.T) {
			code, err := box.Run("cowsay", []string{tt.arg})
			if err != nil {
				t.Fatal(err)
			}
			if code != tt.want {
				t.Errorf("exit code = %d, want %d", code, tt.want)
			}
		})
	}
}

func TestRunMissingScript(t *testing.T) {
	box := GetBox("test", "demo", nil, t.TempDir())

	// No child started. Report the missing script without exposing its arguments.
	code, err := box.Run("missing-script.exe", []string{"private-argument"})
	if code != 1 || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("got (%d, %v), want exit code 1 and a missing file error", code, err)
	}
	if !strings.Contains(err.Error(), "missing-script") || strings.Contains(err.Error(), "private-argument") {
		t.Errorf("unexpected launch error: %v", err)
	}
}
