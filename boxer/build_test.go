package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestBuildTargets checks that OS and architecture flags narrow the build
// independently and preserve the default build order.
func TestBuildTargets(t *testing.T) {
	allPlatforms := []string{"darwin", "linux", "windows"}
	allArchs := []string{"amd64", "arm64"}

	for _, tt := range []struct {
		name             string
		options          buildOptions
		platforms, archs []string
	}{
		{"defaults", buildOptions{}, allPlatforms, allArchs},

		{"one OS", buildOptions{linux: true}, []string{"linux"}, allArchs},
		{"one architecture", buildOptions{arm64: true}, allPlatforms, []string{"arm64"}},

		{"mixed",
			buildOptions{darwin: true, windows: true, amd64: true},
			[]string{"darwin", "windows"}, []string{"amd64"}},

		{"all explicit",
			buildOptions{darwin: true, linux: true, windows: true, amd64: true, arm64: true},
			allPlatforms, allArchs},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.options.platforms(); !slices.Equal(got, tt.platforms) {
				t.Errorf("platforms = %v, want %v", got, tt.platforms)
			}

			if got := tt.options.architectures(); !slices.Equal(got, tt.archs) {
				t.Errorf("architectures = %v, want %v", got, tt.archs)
			}
		})
	}
}

// TestBuildConfigurationSnapshot checks that staging and script validation
// agree even when the source configuration disappears during a build.
func TestBuildConfigurationSnapshot(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("bundle.crt", []byte("test bundle"), 0600); err != nil {
		t.Fatal(err)
	}

	// A missing script stops the build before invoking the compiler.
	_, path := testDirectoryWithFileContent(t, "custom.toml", `
[tool.uv]
python-install-mirror = "https://example.org/python"

[tool.uvbox]
package.name = "demo"
certificates.path = "bundle.crt"
`)
	b := builder{options: buildOptions{configPath: path}}
	config, err := loadConfigurationFromCLIOrCurrentDirectory(b.options.configPath)
	if err != nil {
		t.Fatal(err)
	}

	// Any later attempt to read --config will now fail deterministically.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}

	// The embedded configuration and certificate must come from the same input.
	repo := t.TempDir()
	if err := b.insertFilesIntoBoxRepository(repo, config); err != nil {
		t.Fatal(err)
	}

	embedded, err := loadConfigurationFromUvboxTOML(filepath.Join(repo, "uvbox.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if embedded.Package.Name != config.Package.Name || embedded.Certs.Path != config.Certs.Path {
		t.Fatalf("embedded configuration = %+v, want %+v", embedded, config)
	}
	assertUvEnvironmentVariableInConfiguration(t, embedded, "UV_PYTHON_INSTALL_MIRROR=https://example.org/python")

	bundle, err := os.ReadFile(filepath.Join(repo, "ca-bundle.crt"))
	if err != nil || string(bundle) != "test bundle" {
		t.Fatalf("embedded bundle = %q, err = %v", bundle, err)
	}

	// Validation must report the original package error, not a missing file.
	err = b.buildExecutableForEveryTarget(repo, config)
	if err == nil || !strings.Contains(err.Error(), "package.script must not be empty") {
		t.Fatalf("expected a missing script, got %v", err)
	}
}
