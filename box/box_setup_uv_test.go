package main

import (
	"errors"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/adrg/xdg"
)

func TestCreateUvHomeFolder(t *testing.T) {
	homePath := t.TempDir()

	installedTestBoxWithDummyPackage(t, homePath, "myIdentifier")

	expectedPath := filepath.Join(homePath, "uvbox", "myIdentifier", "uv")
	if _, err := os.Stat(expectedPath); os.IsNotExist(err) {
		t.Fatalf("expected folder %s to exist", expectedPath)
	} else if err != nil {
		t.Fatalf("could not check if folder %s exists: %v", expectedPath, err)
	}
}

func TestDoesNotRemoveExistingUvFolderIfAlreadyInstalled(t *testing.T) {
	homePath := t.TempDir()

	box := installedTestBoxDummy(t, homePath)

	// Create file in uv folder
	fileWhichShouldNotBeRemoved := filepath.Join(box.dedicatedUvFolderPath(), "myfile")
	err := os.WriteFile(fileWhichShouldNotBeRemoved, []byte("hello"), 0644)
	if err != nil {
		t.Fatalf("could not create file %s: %v", fileWhichShouldNotBeRemoved, err)
	}
	// Assert file exists
	if _, err := os.Stat(fileWhichShouldNotBeRemoved); os.IsNotExist(err) {
		t.Fatalf("expected file %s to exist", fileWhichShouldNotBeRemoved)
	} else if err != nil {
		t.Fatalf("could not check if file %s exists: %v", fileWhichShouldNotBeRemoved, err)
	}

	// Reinstall
	err = box.Install()
	if err != nil {
		t.Fatalf("could not reinstall: %v", err)
	}

	// Assert file still exists
	if _, err := os.Stat(fileWhichShouldNotBeRemoved); os.IsNotExist(err) {
		t.Fatalf("expected file %s to exist", fileWhichShouldNotBeRemoved)
	} else if err != nil {
		t.Fatalf("could not check if file %s exists: %v", fileWhichShouldNotBeRemoved, err)
	}
}

func TestInstallUvBinaries(t *testing.T) {
	homePath := t.TempDir()

	box := installedTestBoxDummy(t, homePath)

	executable := box.InstalledUvExecutablePath()
	if _, err := os.Stat(executable); os.IsNotExist(err) {
		t.Fatalf("expected uv binary %s to exist", executable)
	} else if err != nil {
		t.Fatalf("could not check if uv binary %s exists: %v", executable, err)
	}
}

func TestUvExecutableIsUnderUvFolder(t *testing.T) {
	homePath := t.TempDir()

	home := filepath.Join(homePath, "user data")
	box := GetBox("myIdentifier", "demo", nil, home)

	filename := "uv"
	if runtime.GOOS == "windows" {
		filename = "uv.exe"
	}

	want := filepath.Join(home, "uvbox", "myIdentifier", "uv", filename)
	if got := box.InstalledUvExecutablePath(); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestUvExecutableIsCallable(t *testing.T) {
	homePath := t.TempDir()

	box := installedTestBoxDummy(t, homePath)

	executable := box.InstalledUvExecutablePath()
	out, err := exec.Command(executable, "--version").Output()
	if err != nil {
		t.Fatalf("could not run uv: %v", err)
	}

	version := string(out)
	strings.Contains(version, "uv")
}

func TestCanCleanUvCache(t *testing.T) {
	homePath := t.TempDir()

	box := installedTestBoxWithPackage(t, homePath, "cowsay", "6.1", "")

	cachePath := box.uvCacheDirPath()
	if _, err := os.Stat(cachePath); err != nil {
		t.Fatalf("expected cache after installing %s: %v", box.PackageName, err)
	}

	if err := box.CleanCache(); err != nil {
		t.Fatalf("clear cache for %s: %v", box.PackageName, err)
	}

	// uv 0.13.5 retains the cache lock; older versions remove the directory.
	entries, err := os.ReadDir(cachePath)
	if err != nil && !os.IsNotExist(err) {
		t.Fatalf("check cache after cleanup: %v", err)
	}
	for _, entry := range entries {
		if entry.Name() != ".lock" || !entry.Type().IsRegular() {
			t.Errorf("unexpected cache entry after cleanup: %s", entry.Name())
		}
	}
}

func TestCanInvokeManualUvCommand(t *testing.T) {
	// The CLI calls os.Exit, so run it in a child copy of the test binary.
	// Only the child gets the temporary installation path and CLI arguments.
	const homeEnv = "UVBOX_TEST_SELF_UV_HOME"
	if home := os.Getenv(homeEnv); home != "" {
		xdg.DataHome = home
		embeddedConfigurationFile = []byte("[package]\nname = 'demo'\nscript = 'demo'")
		os.Args = append([]string{"demo"}, flag.Args()...)
		main()
		return
	}

	testBinary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	// Both cases share one real uv installation. No Python package is needed.
	home := t.TempDir()
	cfg := Configuration{Package: PackageConfiguration{Name: "demo", Script: "demo"}}
	installedTestBox(t, home, cfg.ComputeIdentifier(), cfg.PackageName())

	tests := []struct {
		name     string
		arg      string
		wantCode int
	}{
		{name: "version succeeds", arg: "--version", wantCode: 0},
		{name: "invalid command forwards uv error", arg: "invalid-uvbox-command", wantCode: 2},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// The first separator ends Go test flags. The second passes flags through Cobra to uv.
			cmd := exec.Command(testBinary, "-test.run=^TestCanInvokeManualUvCommand$", "--",
				"self", "uv", "--", tc.arg)
			cmd.Env = append(os.Environ(), homeEnv+"="+home)

			output, err := cmd.CombinedOutput()
			if cmd.ProcessState == nil {
				t.Fatalf("could not start self uv: %v", err)
			}

			if got := cmd.ProcessState.ExitCode(); got != tc.wantCode {
				t.Fatalf("self uv %s exited with %d, want %d\n%s", tc.arg, got, tc.wantCode, output)
			}
		})
	}
}

func TestMissingUvDirectoryReturnsError(t *testing.T) {
	// WalkDir reports a missing root with a nil directory entry.
	missing := filepath.Join(t.TempDir(), "missing")
	err := symlinkExecutableAtRoot("uv", missing)

	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected a missing directory error, got %v", err)
	}
}
