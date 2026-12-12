package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
)

func installedTextBoxWithPackage(t *testing.T, homePath, packageName, packageVersion, packageConstraintsUrl string) *Box {
	t.Helper()

	box := GetBox("myIdentifier", packageName, []string{}, homePath)

	err := box.Install()
	if err != nil {
		t.Fatalf("Error while installing box: %v", err)
	}

	err = box.InstallPackage(packageVersion, packageConstraintsUrl)
	if err != nil {
		t.Fatalf("install %s==%s: %v", packageName, packageVersion, err)
	}

	return box
}

func TestCanInstallPackageWithSpinner(t *testing.T) {
	homePath := t.TempDir()

	box := installedTestBox(t, homePath, "myIdentifier", "cowsay")

	packageVersion := "6.1"

	err := box.InstallPackageWithSpinner(packageVersion, "")
	if err != nil {
		t.Fatalf("could not install package %s: %v", box.PackageName, err)
	}

	if yes, err := box.IsPackageInstalled(); err != nil {
		t.Fatalf("could not check if package %s is installed: %v", box.PackageName, err)
	} else if !yes {
		t.Fatalf("expected package %s to be installed", box.PackageName)
	}
}

func TestCanUpdatePackageWithSpinner(t *testing.T) {
	homePath := t.TempDir()

	packageToInstall := "cowsay"
	initialPackageVersion := "6.0"
	box := installedTextBoxWithPackage(t, homePath, packageToInstall, initialPackageVersion, "")

	newPackageVersion := "6.1"
	err := box.UpdatePackageWithSpinner(initialPackageVersion, newPackageVersion, "")
	if err != nil {
		t.Fatalf("could not update package %s: %v", packageToInstall, err)
	}

	version, err := box.InstalledPackageVersion()
	if err != nil {
		t.Fatalf("could not get installed version of package %s: %v", packageToInstall, err)
	}

	if version != newPackageVersion {
		t.Fatalf("expected package %s to be version %s, got %s", packageToInstall, newPackageVersion, version)
	}
}

func TestCanInstallPackage(t *testing.T) {
	homePath := t.TempDir()

	packageToInstall := "cowsay"
	packageVersion := "6.1"

	box := installedTextBoxWithPackage(t, homePath, packageToInstall, packageVersion, "")

	if yes, err := box.IsPackageInstalled(); err != nil {
		t.Fatalf("could not check if package %s is installed: %v", packageToInstall, err)
	} else if !yes {
		t.Fatalf("expected package %s to be installed", packageToInstall)
	}
}

func TestCanDetectNotInstalledPackage(t *testing.T) {
	homePath := t.TempDir()

	box := installedTestBox(t, homePath, "myIdentifier", "cowsay")

	if yes, err := box.IsPackageInstalled(); err != nil {
		t.Fatalf("could not check if package %s is installed: %v", box.PackageName, err)
	} else if yes {
		t.Fatalf("expected package %s to not be installed", box.PackageName)
	}
}

func TestCanDetectInstalledPackageVersion(t *testing.T) {
	homePath := t.TempDir()

	packageToInstall := "cowsay"
	packageVersion := "6.1"

	box := installedTextBoxWithPackage(t, homePath, packageToInstall, packageVersion, "")

	version, err := box.InstalledPackageVersion()
	if err != nil {
		t.Fatalf("could not get installed version of package %s: %v", packageToInstall, err)
	}

	if version != packageVersion {
		t.Fatalf("expected package %s to be version %s, got %s", packageToInstall, packageVersion, version)
	}
}

func TestCanInstallPytestWithConstraintsPackagingTo240(t *testing.T) {
	// Serve constraints only to this box. The uv download uses its usual client.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if _, err := io.WriteString(w, "packaging==24.0\ncowsay==6.1"); err != nil {
			t.Errorf("serve constraints: %v", err)
		}
	}))
	t.Cleanup(server.Close)

	packageToInstall := "pytest"
	box := installedTextBoxWithPackage(t, t.TempDir(), packageToInstall, "8.3.3", server.URL+"/constraints.txt")

	path, err := box.InstalledPackagePath()
	if err != nil {
		t.Fatalf("could not get installation path of package %s: %v", packageToInstall, err)
	}

	uvExecutable, err := box.InstalledUvExecutablePath()
	if err != nil {
		t.Fatalf("could not get installed uv executable path: %v", err)
	}

	cmd := exec.Command(uvExecutable, "pip", "freeze")
	cmd.Dir = path
	cmd.Env = []string{}

	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("could not run pip freeze: %v", err)
	}

	if strings.Contains(string(out), "cowsay==") {
		t.Fatal("an unrelated constraint was installed as a requirement")
	}
	expectedFreeze := "packaging==24.0"
	if !strings.Contains(string(out), expectedFreeze) {
		t.Fatalf("expected %s in pip freeze output:\n%s", expectedFreeze, out)
	}
}

func TestCanDetectNotInstalledPackageVersion(t *testing.T) {
	homePath := t.TempDir()

	box := installedTextBoxDummy(t, homePath)

	_, err := box.InstalledPackageVersion()
	if err == nil {
		t.Fatalf("expected an error checking the version of %s", box.PackageName)
	}
}

func TestCanInstallPackageWithoutSpecifyingVersion(t *testing.T) {
	homePath := t.TempDir()

	packageVersion := ""
	expectedInstalledVersion := "6.1"
	box := installedTextBoxWithPackage(t, homePath, "cowsay", packageVersion, "")

	installedVersion, err := box.InstalledPackageVersion()
	if err != nil {
		t.Fatalf("get installed version of %s: %v", box.PackageName, err)
	}

	if installedVersion != expectedInstalledVersion {
		t.Fatalf("%s version = %s, want %s", box.PackageName, installedVersion, expectedInstalledVersion)
	}
}
