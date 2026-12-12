package main

import (
	"errors"
	"maps"
	"os"
	"testing"
)

func TestParseInstalledPackages(t *testing.T) {
	tests := []struct {
		name string
		out  string
		want map[string]InstalledPackage
	}{
		{
			name: "paths with spaces and parentheses",
			out: "demo v1.2 (/home/First Last/tools/demo)\r\n" +
				"other v2.0 (C:\\Program Files (x86)\\tools\\other)\r\n",
			want: map[string]InstalledPackage{
				"demo":  {Name: "demo", Version: "1.2", Path: "/home/First Last/tools/demo"},
				"other": {Name: "other", Version: "2.0", Path: `C:\Program Files (x86)\tools\other`},
			},
		},
		{
			name: "ignore executable rows",
			out:  "demo v1 (/tools/demo)\n- demo (/bin/demo)\n- v1 (/bin/v1)\n",
			want: map[string]InstalledPackage{
				"demo": {Name: "demo", Version: "1", Path: "/tools/demo"},
			},
		},
		{
			name: "skip incomplete rows and keep parsing",
			out:  "first v1\nsecond v2 (/tools/second\nthird v3 ()\nvalid v4 (/tools/valid)",
			want: map[string]InstalledPackage{
				"valid": {Name: "valid", Version: "4", Path: "/tools/valid"},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := parseInstalledPackages([]byte(tt.out)); !maps.Equal(got, tt.want) {
				t.Errorf("parseInstalledPackages() = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestPackageLookupPreservesPathError(t *testing.T) {
	// A NUL byte cannot be part of a path on any supported platform.
	box := GetBox("test", "demo", nil, "invalid\x00home")
	_, err := box.IsPackageInstalled()

	var pathErr *os.PathError
	if !errors.As(err, &pathErr) {
		t.Fatalf("expected a path error, got %v", err)
	}
}
