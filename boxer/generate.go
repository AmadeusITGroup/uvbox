//go:build generate

package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"

	"github.com/AmadeusITGroup/uvbox/boxer/internal/archive"
	"github.com/mholt/archives"
)

func main() {
	const archive = "embedded_box.tar.gz"
	if err := archiveBoxRepository(archive); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("Successfully created archive file: %s\n", archive)
}

func archiveBoxRepository(destination string) error {
	ctx := context.Background()
	files, err := archives.FilesFromDisk(ctx, nil, map[string]string{"../box": "box"})
	if err != nil {
		return fmt.Errorf("read box repository: %w", err)
	}

	out, err := os.Create(destination)
	if err != nil {
		return fmt.Errorf("create box archive: %w", err)
	}

	writeErr := archive.WriteTarGz(ctx, out, files)
	if err := errors.Join(writeErr, out.Close()); err != nil {
		return fmt.Errorf("write box archive: %w", err)
	}
	return nil
}
