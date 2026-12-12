package archive

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"os"
)

// WriteZip compresses source as a single entry without closing the destination.
func WriteZip(out io.Writer, source, entryName string) error {
	file, err := os.Open(source)
	if err != nil {
		return fmt.Errorf("failed to open source file: %w", err)
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return fmt.Errorf("failed to get file information: %w", err)
	}

	header, err := zip.FileInfoHeader(info)
	if err != nil {
		return fmt.Errorf("failed to create file info header: %w", err)
	}
	header.Name = entryName
	header.Method = zip.Deflate

	archive := zip.NewWriter(out)
	writer, err := archive.CreateHeader(header)
	if err != nil {
		return fmt.Errorf("failed to create file in archive: %w", err)
	}

	// Close flushes the ZIP directory. A successful copy alone does not
	// guarantee that the archive reached the destination.
	_, copyErr := io.Copy(writer, file)
	return errors.Join(copyErr, archive.Close())
}
