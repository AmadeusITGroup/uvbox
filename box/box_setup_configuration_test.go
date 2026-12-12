package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCreateConfigurationFolder(t *testing.T) {
	homePath := testDirectory(t)
	defer os.RemoveAll(homePath)

	installedTextBoxWithDummyPackage(t, homePath, "myIdentifier")

	expectedPath := filepath.Join(homePath, "uvbox", "myIdentifier", "configuration")
	if _, err := os.Stat(expectedPath); os.IsNotExist(err) {
		t.Fatalf("expected folder %s to exist", expectedPath)
	} else if err != nil {
		t.Fatalf("could not check if folder %s exists: %v", expectedPath, err)
	}
}

func TestInstallUvboxConfigurationFile(t *testing.T) {
	homePath := testDirectory(t)
	defer os.RemoveAll(homePath)

	box := installedTextBoxDummy(t, homePath)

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

func TestInstalledUvboxConfigurationFileHasSameContentHasEmbeddedOne(t *testing.T) {
	homePath := testDirectory(t)
	defer os.RemoveAll(homePath)

	box := installedTextBoxDummy(t, homePath)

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
	homePath := testDirectory(t)
	defer os.RemoveAll(homePath)

	box := installedTextBoxDummy(t, homePath)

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

func TestInstalledCertificatesBundleFileHasSameContentHasEmbeddedOne(t *testing.T) {
	homePath := testDirectory(t)
	defer os.RemoveAll(homePath)

	box := installedTextBoxDummy(t, homePath)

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
