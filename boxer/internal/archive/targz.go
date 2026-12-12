package archive

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/mholt/archives"
)

// WriteTarGz writes a tar.gz stream without closing the destination.
func WriteTarGz(ctx context.Context, out io.Writer, files []archives.FileInfo) error {
	gz, err := (archives.Gz{}).OpenWriter(out)
	if err != nil {
		return fmt.Errorf("start gzip: %w", err)
	}

	// Finalize tar before gzip. Either layer can fail while flushing buffered data.
	tw := tar.NewWriter(gz)
	var writeErr error
	for _, file := range files {
		if writeErr = ctx.Err(); writeErr != nil {
			break
		}
		if err := writeEntry(tw, file); err != nil {
			writeErr = fmt.Errorf("archive %q: %w", file.NameInArchive, err)
			break
		}
	}
	// An incomplete entry also makes tar.Close report missing bytes.
	// Keep the original error explaining why the entry was incomplete.
	if closeErr := tw.Close(); writeErr == nil {
		writeErr = closeErr
	}
	return errors.Join(writeErr, gz.Close())
}

func writeEntry(tw *tar.Writer, file archives.FileInfo) error {
	header, err := tar.FileInfoHeader(file, file.LinkTarget)
	if err != nil {
		return err
	}
	if file.NameInArchive != "" {
		header.Name = file.NameInArchive
	}
	if err := tw.WriteHeader(header); err != nil {
		return err
	}

	// Directories and symlinks are fully described by their headers.
	if header.Typeflag != tar.TypeReg {
		return nil
	}
	src, err := file.Open()
	if err != nil {
		return err
	}
	defer src.Close()

	// Never accept a short read, even on the last entry where there is no
	// subsequent header to detect a mismatch with the advertised size.
	_, err = io.CopyN(tw, src, header.Size)
	if err == io.EOF {
		return io.ErrUnexpectedEOF
	}
	return err
}

// CreateTarGz archives a file or directory under entryName.
func CreateTarGz(ctx context.Context, source, destination, entryName string) error {
	files, err := archives.FilesFromDisk(ctx, nil, map[string]string{source: entryName})
	if err != nil {
		return fmt.Errorf("prepare tar.gz archive %q: %w", destination, err)
	}

	err = writeFile(destination, func(out io.Writer) error {
		return WriteTarGz(ctx, out, files)
	})
	if err != nil {
		return fmt.Errorf("create tar.gz archive %q: %w", destination, err)
	}
	return nil
}
