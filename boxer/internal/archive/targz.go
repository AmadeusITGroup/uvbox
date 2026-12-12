package archive

import (
	"context"
	"errors"
	"io"

	"github.com/mholt/archives"
)

// WriteTarGz closes the gzip stream explicitly because CompressedArchive discards
// errors from the final flush. The caller owns the underlying writer.
func WriteTarGz(ctx context.Context, out io.Writer, files []archives.FileInfo) error {
	gz, err := (archives.Gz{}).OpenWriter(out)
	if err != nil {
		return err
	}

	writeErr := (archives.Tar{}).Archive(ctx, gz, files)
	return errors.Join(writeErr, gz.Close())
}
