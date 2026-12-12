//go:build generate

package main

import (
	"context"
	"fmt"
	"log"

	"github.com/AmadeusITGroup/uvbox/boxer/internal/archive"
)

func main() {
	const destination = "embedded_box.tar.gz"
	if err := archive.CreateTarGz(context.Background(), "../box", destination, "box"); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("Successfully created archive file: %s\n", destination)
}
