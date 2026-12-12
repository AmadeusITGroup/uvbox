package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestBuildHTTPTimeouts checks that both formats preserve durations in the launcher.
func TestBuildHTTPTimeouts(t *testing.T) {
	for _, filename := range []string{"uvbox.toml", "pyproject.toml"} {
		t.Run(filename, func(t *testing.T) {
			t.Chdir(t.TempDir())
			input := `package.version.timeout = "1500ms"
package.constraints.timeout = "1m30s"
uv.download-timeout = "10m"
`
			if filename == "pyproject.toml" {
				input = "[tool.uvbox]\n" + input
			}
			if err := os.WriteFile(filename, []byte(input), 0600); err != nil {
				t.Fatal(err)
			}

			config, err := loadConfigurationFromCLIOrCurrentDirectory("")
			if err != nil {
				t.Fatal(err)
			}

			repo := t.TempDir()
			var b builder
			if err := b.insertFilesIntoBoxRepository(repo, config); err != nil {
				t.Fatal(err)
			}

			// Inspect the file that the builder embeds in the launcher.
			cfg, err := loadConfigurationFromUvboxTOML(filepath.Join(repo, "uvbox.toml"))
			if err != nil {
				t.Fatal(err)
			}

			if got := cfg.Package.Version.Timeout; got != "1500ms" {
				t.Errorf("version timeout = %q, want 1500ms", got)
			}
			if got := cfg.Package.Constraints.Timeout; got != "1m30s" {
				t.Errorf("constraints timeout = %q, want 1m30s", got)
			}
			if got := cfg.Uv.DownloadTimeout; got != "10m" {
				t.Errorf("uv download timeout = %q, want 10m", got)
			}
		})
	}
}

func TestRejectInvalidHTTPTimeouts(t *testing.T) {
	tests := []struct {
		key   string
		value string
	}{
		{"package.version.timeout", `"0s"`},
		{"package.constraints.timeout", `"-5s"`},
		{"uv.download-timeout", `"30"`},
		{"package.version.timeout", `"forever"`},
		{"package.constraints.timeout", `""`},
		{"uv.download-timeout", `30`},
	}

	for _, tc := range tests {
		t.Run(tc.key+"="+tc.value, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "uvbox.toml")
			if err := os.WriteFile(path, []byte(tc.key+" = "+tc.value), 0600); err != nil {
				t.Fatal(err)
			}

			// Point the user to the faulty key before compilation starts.
			_, err := loadConfigurationFromFile(path)
			if err == nil || !strings.Contains(err.Error(), tc.key) {
				t.Fatalf("expected error naming %s, got %v", tc.key, err)
			}
		})
	}
}
