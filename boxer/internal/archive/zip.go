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
		return err
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return err
	}

	header, err := zip.FileInfoHeader(info)
	if err != nil {
		return fmt.Errorf("prepare ZIP entry %q: %w", entryName, err)
	}
	header.Name = entryName
	header.Method = zip.Deflate

	archive := zip.NewWriter(out)
	writer, err := archive.CreateHeader(header)
	if err != nil {
		return fmt.Errorf("create ZIP entry %q: %w", entryName, err)
	}

	// Close flushes the ZIP directory. A successful copy alone does not
	// guarantee that the archive reached the destination.
	_, copyErr := io.Copy(writer, file)
	return errors.Join(copyErr, archive.Close())
}

// CreateZip archives a single file under entryName.
func CreateZip(source, destination, entryName string) error {
	err := writeFile(destination, func(out io.Writer) error {
		return WriteZip(out, source, entryName)
	})
	if err != nil {
		return fmt.Errorf("create ZIP archive %q: %w", destination, err)
	}
	return nil
}
