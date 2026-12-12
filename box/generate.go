//go:build generate

package main

import (
	"log"
	"os"
	"path/filepath"
)

const configurationFilename = "uvbox.toml"
const certificatesBundleFilename = "ca-bundle.crt"
const wheelsFolder = "wheels"

var wheelsPlaceholder = filepath.Join(wheelsFolder, "placeholder")

func main() {
	if err := os.MkdirAll(wheelsFolder, 0755); err != nil {
		log.Fatal(err)
	}

	// Supply missing embed targets without truncating files staged by the builder.
	for _, path := range []string{
		configurationFilename,
		certificatesBundleFilename,
		"embedded_constraints.txt",
		wheelsPlaceholder,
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
