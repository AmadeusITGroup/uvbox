package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"path"
	"strings"
)

// verifyUvChecksum downloads the archive's .sha256 file and checks the
// downloaded bytes against the digest before extraction.
func verifyUvChecksum(client *http.Client, archiveURL string, archive []byte) error {
	body, err := fetch(client, "uv checksum", archiveURL+".sha256")
	if err != nil {
		return err
	}
	defer body.Close()

	// A sidecar contains one short line. Never read a second archive into memory.
	const maxSize = 1024
	data, err := io.ReadAll(io.LimitReader(body, maxSize+1))
	if err != nil {
		return fmt.Errorf("read uv checksum: %w", err)
	}
	if len(data) > maxSize {
		return fmt.Errorf("uv checksum file too large")
	}

	// Accept a bare digest or a sha256sum record for this exact asset.
	line := strings.TrimSpace(string(data))
	fields := strings.Fields(line)
	if strings.ContainsAny(line, "\r\n") || len(fields) == 0 || len(fields) > 2 {
		return fmt.Errorf("invalid uv checksum record")
	}
	if len(fields) == 2 && strings.TrimPrefix(fields[1], "*") != path.Base(archiveURL) {
		return fmt.Errorf("uv checksum names a different archive")
	}

	// Keep server-controlled response text and mirror credentials out of errors.
	want, err := hex.DecodeString(fields[0])
	if err != nil || len(want) != sha256.Size {
		return fmt.Errorf("invalid uv SHA-256 checksum")
	}
	got := sha256.Sum256(archive)
	if !bytes.Equal(got[:], want) {
		return fmt.Errorf("uv archive SHA-256 checksum mismatch")
	}
	return nil
}
