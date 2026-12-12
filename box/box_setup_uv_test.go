package main

import (
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCreateUvHomeFolder(t *testing.T) {
	homePath := t.TempDir()

	installedTextBoxWithDummyPackage(t, homePath, "myIdentifier")

	expectedPath := filepath.Join(homePath, "uvbox", "myIdentifier", "uv")
	if _, err := os.Stat(expectedPath); os.IsNotExist(err) {
		t.Fatalf("expected folder %s to exist", expectedPath)
	} else if err != nil {
		t.Fatalf("could not check if folder %s exists: %v", expectedPath, err)
	}
}

func TestDoesNotRemoveExistingUvFolderIfAlreadyInstalled(t *testing.T) {
	homePath := t.TempDir()

	box := installedTextBoxDummy(t, homePath)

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

	box := installedTextBoxDummy(t, homePath)

	// Check if uv binary exists
	executable, err := box.InstalledUvExecutablePath()
	if err != nil {
		t.Fatalf("could not get installed uv executable path: %v", err)
	}
	if _, err := os.Stat(executable); os.IsNotExist(err) {
		t.Fatalf("expected uv binary %s to exist", executable)
	} else if err != nil {
		t.Fatalf("could not check if uv binary %s exists: %v", executable, err)
	}
}

func TestUvExecutableIsUnderUvFolder(t *testing.T) {
	homePath := t.TempDir()

	box := installedTextBoxWithDummyPackage(t, homePath, "myIdentifier")

	executable, err := box.InstalledUvExecutablePath()
	if err != nil {
		t.Fatalf("could not get installed uv executable path: %v", err)
	}

	expectedParent := filepath.Join(homePath, "uvbox", "myIdentifier", "uv")
	_, err = filepath.Rel(expectedParent, executable)
	if err != nil {
		t.Fatalf("could not get relative path: %v", err)
	}
}

func TestUvExecutableIsCallable(t *testing.T) {
	homePath := t.TempDir()

	box := installedTextBoxDummy(t, homePath)

	executable, err := box.InstalledUvExecutablePath()
	if err != nil {
		t.Fatalf("could not get installed uv executable path: %v", err)
	}

	// Run uv
	out, err := exec.Command(executable, "--version").Output()
	if err != nil {
		t.Fatalf("could not run uv: %v", err)
	}

	version := string(out)
	strings.Contains(version, "uv")
}

func TestCanCleanUvCache(t *testing.T) {
	homePath := t.TempDir()

	box := installedTextBoxWithPackage(t, homePath, "cowsay", "6.1", "")

	cachePath := box.uvCacheDirPath()
	if _, err := os.Stat(cachePath); err != nil {
		t.Fatalf("expected cache after installing %s: %v", box.PackageName, err)
	}

	if err := box.CleanCache(); err != nil {
		t.Fatalf("clear cache for %s: %v", box.PackageName, err)
	}

	if _, err := os.Stat(cachePath); err == nil {
		t.Fatalf("expected cache folder %s to be removed", cachePath)
	} else if !os.IsNotExist(err) {
		t.Fatalf("check cache after cleanup: %v", err)
	}
}

func TestCanInvokeManualUvCommand(t *testing.T) {
	// The CLI calls os.Exit, so run it in a child copy of the test binary.
	// Only the child gets the temporary installation path and CLI arguments.
	const homeEnv = "UVBOX_TEST_SELF_UV_HOME"
	if home := os.Getenv(homeEnv); home != "" {
		box := GetBox("test", "demo", nil, home)
		os.Args = append([]string{"demo"}, flag.Args()...)
		runHiddenCliAndExitIfCalled(box, Configuration{})
		t.Fatal("self uv returned without exiting")
	}

	testBinary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	// Both cases share one real uv installation. No Python package is needed.
	home := t.TempDir()
	installedTestBox(t, home, "test", "demo")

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
