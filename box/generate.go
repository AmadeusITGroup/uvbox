//go:build generate

package main

import (
	"log"
	"os"
	"path/filepath"
)

var CONFIGURATION_FILENAME = "uvbox.toml"
var CERTIFICATES_BUNDLE_FILENAME = "ca-bundle.crt"
var WHEELS_FOLDER = "wheels"
var WHEELS_PLACEHOLDER = filepath.Join(WHEELS_FOLDER, "placeholder")

func main() {
	if err := os.MkdirAll(WHEELS_FOLDER, 0755); err != nil {
		log.Fatal(err)
	}

	// Supply missing embed targets without truncating files staged by the builder.
	for _, path := range []string{
		CONFIGURATION_FILENAME,
		CERTIFICATES_BUNDLE_FILENAME,
		"embedded_constraints.txt",
		WHEELS_PLACEHOLDER,
	} {
		file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0666)
		if os.IsExist(err) {
			continue
		}
		if err != nil {
			log.Fatal(err)
		}
		if err := file.Close(); err != nil {
			log.Fatal(err)
		}
	}
}
