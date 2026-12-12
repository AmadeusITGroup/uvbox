package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
)

func TestLoadConfigurationPreservesDecodeError(t *testing.T) {
	original := embeddedConfigurationFile
	t.Cleanup(func() { embeddedConfigurationFile = original })

	// Callers should be able to inspect the parser error without matching text.
	embeddedConfigurationFile = []byte("[package")
	_, err := loadConfiguration()

	var decodeErr *toml.DecodeError
	if !errors.As(err, &decodeErr) {
		t.Fatalf("expected a TOML decode error, got %v", err)
	}
}

func TestLoadConfigurationRequiresPackageFields(t *testing.T) {
	original := embeddedConfigurationFile
	t.Cleanup(func() { embeddedConfigurationFile = original })

	for _, tc := range []struct {
		input   string
		missing string
	}{
		{`[package]`, "package.name"},
		{`[package]
name = "demo"`, "package.script"},
	} {
		t.Run(tc.missing, func(t *testing.T) {
			embeddedConfigurationFile = []byte(tc.input)

			_, err := loadConfiguration()
			if err == nil || !strings.Contains(err.Error(), tc.missing) {
				t.Fatalf("expected a missing %s error, got %v", tc.missing, err)
			}
		})
	}
}
