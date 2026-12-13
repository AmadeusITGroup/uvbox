package main

import (
	"fmt"
	"io"
	"net/http"
)

// Supported uv 0.13.5 downloads are under 17 MiB. Allow room for growth,
// older releases and mirrors that package the binaries differently.
const maxUvDownload = 64 << 20

// downloadUvArchive returns the complete uv archive for checksum verification
// or no bytes if the download fails or exceeds the byte limit.
func downloadUvArchive(client *http.Client, url string, limit int64) ([]byte, error) {
	// Use the shared HTTP client path to keep URLs out of error messages.
	body, err := fetch(client, "uv archive", url)
	if err != nil {
		return nil, err
	}
	defer body.Close()

	// Probe one byte past the limit even when Content-Length is unknown.
	content, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("failed to read response content: %w", err)
	}

	// Reject oversized responses rather than returning a truncated archive.
	if int64(len(content)) > limit {
		return nil, fmt.Errorf("uv archive exceeds download limit of %d bytes", limit)
	}

	return content, nil
}

// Each extraction spends its own entry and byte budgets.
type uvArchiveBudget struct {
	entries               int
	fileBytes, totalBytes int64
}

// defaultUvArchiveBudget returns fresh limits for one extraction.
func defaultUvArchiveBudget() uvArchiveBudget {
	// Allow several binaries and auxiliary files alongside uv (roughly 47 MiB
	// on Linux amd64), without assuming a specific release layout.
	return uvArchiveBudget{
		entries:    128,
		fileBytes:  128 << 20,
		totalBytes: 256 << 20,
	}
}

// acceptEntry counts an archive entry and checks its declared size before
// the extractor decides whether to write it.
func (b *uvArchiveBudget) acceptEntry(size int64) error {
	// Count directories and empty files before doing any filesystem work.
	if b.entries == 0 {
		return fmt.Errorf("uv archive exceeds entry limit")
	}
	b.entries--

	// Reject known oversize entries early, but charge only actual bytes copied.
	return b.checkSize(size)
}

// checkSize reports whether a single file fits both byte limits without
// consuming the remaining archive budget.
func (b *uvArchiveBudget) checkSize(size int64) error {
	if size > b.fileBytes {
		return fmt.Errorf("uv archive exceeds file size limit")
	}

	if size > b.totalBytes {
		return fmt.Errorf("uv archive exceeds total size limit")
	}

	return nil
}

// copyFile bounds the bytes written to dst independently of the size declared
// in the archive header. It returns an error rather than silently truncating src.
func (b *uvArchiveBudget) copyFile(dst io.Writer, src io.Reader) error {
	// Never write the extra byte used to distinguish an exact fit from overflow.
	limit := min(b.fileBytes, b.totalBytes)
	n, err := io.Copy(dst, io.LimitReader(src, limit))
	if err != nil {
		return err
	}

	// Read through EOF for exact fits so archive integrity errors still surface.
	if n == limit {
		extra, err := io.Copy(io.Discard, io.LimitReader(src, 1))
		if err != nil {
			return err
		}

		if err := b.checkSize(n + extra); err != nil {
			return err
		}
	}

	// Charge only the bytes actually copied, excluding the overflow probe.
	b.totalBytes -= n

	return nil
}
