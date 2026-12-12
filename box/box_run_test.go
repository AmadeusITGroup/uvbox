package main

import (
	"os"
	"testing"
)

// Run forwards the process arguments to the installed script.
func setTestArgs(t *testing.T, args ...string) {
	t.Helper()

	original := os.Args
	t.Cleanup(func() { os.Args = original })
	os.Args = args
}

func TestForwardArgumentsAndReturnCode(t *testing.T) {
	homePath := t.TempDir()

	packageToInstall := "cowsay"
	packageVersion := "6.1"
	box := installedTextBoxWithPackage(t, homePath, packageToInstall, packageVersion, "")

	// cowsay --help returns code 0
	setTestArgs(t, "cowsay", "--help")

	expectedCode := 0
	returnCode, err := box.Run("cowsay", "cowsay")
	if err != nil {
		t.Fatalf("could not run package %s: %v", packageToInstall, err)
	}

	if returnCode != expectedCode {
		t.Fatalf("expected exit code %d, got %d", expectedCode, returnCode)
	}
}

func TestCanRunInstalledPackageAndForwardReturnFailureCode(t *testing.T) {
	homePath := t.TempDir()

	packageToInstall := "cowsay"
	packageVersion := "6.1"
	box := installedTextBoxWithPackage(t, homePath, packageToInstall, packageVersion, "")

	setTestArgs(t, "cowsay", "--bad-argument")

	expectedCode := 2
	returnCode, err := box.Run("cowsay", "cowsay")
	if err != nil {
		t.Fatalf("could not run package %s: %v", packageToInstall, err)
	}

	if returnCode != expectedCode {
		t.Fatalf("expected exit code %d, got %d", expectedCode, returnCode)
	}
}
