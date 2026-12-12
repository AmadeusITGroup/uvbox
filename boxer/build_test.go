package main

import (
	"slices"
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
