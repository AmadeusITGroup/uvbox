package main

import (
	_ "embed"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

//go:embed embedded_box.tar.gz
var embeddedBoxRepository []byte

func isConstraintsURL(source string) bool {
	u, err := url.Parse(strings.ReplaceAll(source, "<VERSION>", "1"))
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Hostname() != ""
}

// insertFilesIntoBoxRepository stages launcher inputs, rewriting local
// constraint paths only in the configuration copy passed by value.
func (b *builder) insertFilesIntoBoxRepository(boxRepository string, embedded Configuration) error {
	constraints := &embedded.Package.Constraints
	if constraints.Static == "" && constraints.Dynamic != "" && !isConstraintsURL(constraints.Dynamic) {
		return fmt.Errorf("package.constraints.dynamic must be an HTTP(S) URL")
	}
	if constraints.Static != "" && !isConstraintsURL(constraints.Static) {
		const name = "embedded_constraints.txt"
		if _, err := copyFileToFolder(constraints.Static, name, boxRepository); err != nil {
			return fmt.Errorf("embed package constraints: %w", err)
		}
		constraints.Static = name
	}

	if err := saveConfigurationToDirectory(embedded, boxRepository, "uvbox.toml"); err != nil {
		return fmt.Errorf("failed to copy configuration file to box repository: %w", err)
	}

	// Create wheels folder
	wheelsFolderPath := filepath.Join(boxRepository, "wheels")
	if err := os.MkdirAll(wheelsFolderPath, 0755); err != nil {
		return fmt.Errorf("failed to create wheels folder inside box repository: %w", err)
	}

	for _, wheel := range b.wheels {
		if _, err := copyFileToFolder(wheel, filepath.Base(wheel), wheelsFolderPath); err != nil {
			return fmt.Errorf("failed to copy wheel file to box repository: %w", err)
		}
	}

	if path := embedded.Certs.Path; path != "" {
		if _, err := copyFileToFolder(path, "ca-bundle.crt", boxRepository); err != nil {
			return fmt.Errorf("failed to copy user certificates bundle to box repository: %w", err)
		}
	}

	return nil
}

func copyFileToFolder(source, name, destination string) (string, error) {
	// Read source file
	sourceFile, err := os.ReadFile(source)
	if err != nil {
		return "", fmt.Errorf("failed to read source file for copy %s: %w", source, err)
	}

	// Write to destination
	destinationFile := filepath.Join(destination, name)
	if err := os.WriteFile(destinationFile, sourceFile, 0755); err != nil {
		return "", fmt.Errorf("failed to write file for copy %s: %w", destinationFile, err)
	}

	return destinationFile, nil
}

func extractBoxRepository(destination string) (string, error) {
	err := extractArchive(embeddedBoxRepository, destination)
	if err != nil {
		return "", fmt.Errorf("failed to extract box repository: %w", err)
	}

	boxRepositoryPath := filepath.Join(destination, "box")
	// Ensure box repository folder exists
	if _, err := os.Stat(boxRepositoryPath); os.IsNotExist(err) {
		return "", fmt.Errorf("box repository path does not exist: %w", err)
	} else if err != nil {
		return "", fmt.Errorf("failed to get box repository path: %w", err)
	}

	return boxRepositoryPath, nil
}
