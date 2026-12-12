package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// TestBuildConstraints checks how local files and URLs are staged for the launcher.
func TestBuildConstraints(t *testing.T) {
	// Relative paths are resolved from the directory where the build runs.
	t.Chdir(t.TempDir())

	const pins = "packaging==24.0\n"
	if err := os.WriteFile("pins.txt", []byte(pins), 0600); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name       string
		static     string
		dynamic    string
		wantStatic string
		wantErr    bool
	}{
		{
			name:       "embed a local file",
			static:     "./pins.txt",
			wantStatic: "embedded_constraints.txt",
		},
		{
			name:    "reject a missing local file",
			static:  "missing.txt",
			wantErr: true,
		},
		{
			name:       "preserve a static URL",
			static:     "https://example.org/pins.txt",
			wantStatic: "https://example.org/pins.txt",
		},
		{
			name:    "accept a version placeholder in a dynamic URL",
			dynamic: "https://example.org/<VERSION>/pins.txt",
		},
		{
			// Only the builder can assign the embedded filename to a local file.
			name:    "reject the embedded filename as a dynamic URL",
			dynamic: "embedded_constraints.txt",
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			input := fmt.Sprintf(`[package.constraints]
static = %q
dynamic = %q
`, tc.static, tc.dynamic)
			if err := os.WriteFile("uvbox.toml", []byte(input), 0600); err != nil {
				t.Fatal(err)
			}

			config, err := loadConfigurationFromCLIOrCurrentDirectory("")
			if err != nil {
				t.Fatal(err)
			}

			// Only the embedded copy may replace a local path with the packaged name.
			repo := t.TempDir()
			var b builder
			err = b.insertFilesIntoBoxRepository(repo, config)
			if got := config.Package.Constraints.Static; got != tc.static {
				t.Fatalf("resolved static path changed from %q to %q", tc.static, got)
			}

			if tc.wantErr {
				if err == nil {
					t.Fatal("invalid constraints must fail the build")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}

			// Check the configuration the launcher will read after packaging.
			cfg, err := loadConfigurationFromUvboxTOML(filepath.Join(repo, "uvbox.toml"))
			if err != nil {
				t.Fatal(err)
			}
			if got := cfg.Package.Constraints.Static; got != tc.wantStatic {
				t.Fatalf("static = %q, want %q", got, tc.wantStatic)
			}

			// A local file must travel with the launcher, including its original pins.
			if tc.static == "./pins.txt" {
				data, err := os.ReadFile(filepath.Join(repo, tc.wantStatic))
				if err != nil || string(data) != pins {
					t.Fatalf("embedded constraints = %q, err = %v", data, err)
				}
			}
		})
	}
}
