package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCreateConfigurationFolder(t *testing.T) {
	homePath := t.TempDir()

	installedTestBoxWithDummyPackage(t, homePath, "myIdentifier")

	expectedPath := filepath.Join(homePath, "uvbox", "myIdentifier", "configuration")
	if _, err := os.Stat(expectedPath); os.IsNotExist(err) {
		t.Fatalf("expected folder %s to exist", expectedPath)
	} else if err != nil {
		t.Fatalf("could not check if folder %s exists: %v", expectedPath, err)
	}
}

func TestInstallUvboxConfigurationFile(t *testing.T) {
	homePath := t.TempDir()

	box := installedTestBoxDummy(t, homePath)

	file := box.InstalledUvboxConfigurationFilePath()
	if _, err := os.Stat(file); os.IsNotExist(err) {
		t.Fatalf("expected uvbox configuration file %s to exist", file)
	} else if err != nil {
		t.Fatalf("could not check if uvbox configuration file %s exists: %v", file, err)
	}
}

func TestInstalledUvboxConfigurationFileIsUnderConfigurationFolder(t *testing.T) {
	homePath := t.TempDir()

	home := filepath.Join(homePath, "user data")
	box := GetBox("myIdentifier", "demo", nil, home)

	want := filepath.Join(home, "uvbox", "myIdentifier", "configuration", "uvbox.toml")
	if got := box.InstalledUvboxConfigurationFilePath(); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestInstalledUvboxConfigurationFileHasSameContentAsEmbeddedFile(t *testing.T) {
	homePath := t.TempDir()

	box := installedTestBoxDummy(t, homePath)

	installedFile := box.InstalledUvboxConfigurationFilePath()
	content, err := os.ReadFile(installedFile)
	if err != nil {
		t.Fatalf("could not read file %s: %v", installedFile, err)
	}

	textContent := string(content)
	textEmbeddedContent := string(embeddedConfigurationFile)

	if textContent != textEmbeddedContent {
		t.Fatalf("expected installed content to be equal to embedded content. Got:\n%s\nExpected:\n%s\n", textContent, textEmbeddedContent)
	}
}

func TestInstallCertificatesFile(t *testing.T) {
	homePath := t.TempDir()

	box := installedTestBoxDummy(t, homePath)

	file := box.InstalledCertificatesBundleFilePath()
	if _, err := os.Stat(file); os.IsNotExist(err) {
		t.Fatalf("expected certificates bundle file %s to exist", file)
	} else if err != nil {
		t.Fatalf("could not check if certificates bundle file %s exists: %v", file, err)
	}
}

func TestInstalledCertificatesBundleFileIsUnderConfigurationFolder(t *testing.T) {
	homePath := t.TempDir()

	home := filepath.Join(homePath, "user data")
	box := GetBox("myIdentifier", "demo", nil, home)

	want := filepath.Join(home, "uvbox", "myIdentifier", "configuration", "ca-bundle.crt")
	if got := box.InstalledCertificatesBundleFilePath(); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestInstalledCertificatesBundleFileHasSameContentAsEmbeddedFile(t *testing.T) {
	homePath := t.TempDir()

	box := installedTestBoxDummy(t, homePath)

	installedFile := box.InstalledCertificatesBundleFilePath()
	content, err := os.ReadFile(installedFile)
	if err != nil {
		t.Fatalf("could not read file %s: %v", installedFile, err)
	}

	textContent := string(content)
	textEmbeddedContent := string(embeddedCertificatesBundle)

	if textContent != textEmbeddedContent {
		t.Fatalf("expected installed content to be equal to embedded content. Got:\n%s\nExpected:\n%s\n", textContent, textEmbeddedContent)
	}
}

// TestNeedsInstallMissingCertificatesBundle checks how CA bundle availability affects installation readiness.
func TestNeedsInstallMissingCertificatesBundle(t *testing.T) {
	// Set up the executable and configuration so only the CA bundle can be missing.
	box := GetBox("myIdentifier", "demo", nil, t.TempDir())
	if err := box.createUvDirectory(); err != nil {
		t.Fatalf("Failed to create the uv directory: %v", err)
	}
	if err := os.WriteFile(box.InstalledUvExecutablePath(), []byte("stub"), 0755); err != nil {
		t.Fatalf("Failed to write the stub uv executable: %v", err)
	}
	if err := box.installUvboxConfiguration(); err != nil {
		t.Fatalf("Failed to install the saved configuration: %v", err)
	}

	// No bundle is required until one is configured.
	if needed, err := box.NeedsInstall(); err != nil {
		t.Fatalf("Failed to check readiness without a configured CA bundle: %v", err)
	} else if needed {
		t.Fatal("Expected the box to be ready without a configured CA bundle")
	}

	// A configured but missing bundle requires installation.
	box.SetCertificatesBundlePath("custom.crt")
	if needed, err := box.NeedsInstall(); err != nil {
		t.Fatalf("Failed to check readiness with the configured CA bundle missing: %v", err)
	} else if !needed {
		t.Fatal("Expected installation to be required because the configured CA bundle is missing")
	}

	// Never replace an unexpected directory with the embedded bundle.
	path := box.InstalledCertificatesBundleFilePath()
	if err := os.Mkdir(path, 0755); err != nil {
		t.Fatalf("Failed to create a directory at the CA bundle path: %v", err)
	}
	if _, err := box.NeedsInstall(); err == nil {
		t.Errorf("Expected NeedsInstall to reject the directory at the CA bundle path %q", path)
	}

	// Remove the obstruction so Install can restore the missing bundle.
	if err := os.Remove(path); err != nil {
		t.Fatalf("Failed to remove the directory at the CA bundle path: %v", err)
	}

	if err := box.Install(); err != nil {
		t.Fatalf("Failed to restore the missing CA bundle: %v", err)
	}

	// The restored bundle should make the installation ready again.
	if needed, err := box.NeedsInstall(); err != nil {
		t.Fatalf("Failed to check readiness after restoring the CA bundle: %v", err)
	} else if needed {
		t.Fatal("Expected the box to be ready after restoring the CA bundle")
	}
}

// TestInstallCertificatesBundleRejectsDanglingSymlink checks that installation cannot write through a dangling CA bundle link.
func TestInstallCertificatesBundleRejectsDanglingSymlink(t *testing.T) {
	// Prepare the configuration directory for a custom CA bundle.
	box := GetBox("myIdentifier", "demo", nil, t.TempDir())
	box.SetCertificatesBundlePath("custom.crt")
	if err := box.createDedicatedConfigurationFolder(); err != nil {
		t.Fatalf("Failed to create the configuration directory for the CA bundle symlink: %v", err)
	}

	// Point the bundle link at a missing file outside the configuration directory.
	target := filepath.Join(t.TempDir(), "outside.crt")
	if err := os.Symlink(target, box.InstalledCertificatesBundleFilePath()); err != nil {
		t.Skipf("cannot create symlink: %v", err)
	}

	// Installation must reject the link rather than follow it.
	if err := box.installCertificatesBundleIfNeeded(); err == nil {
		t.Error("expected an error for a dangling bundle symlink")
	}

	// Verify that the external file was never created.
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("expected symlink target to remain missing, got %v", err)
	}
}
