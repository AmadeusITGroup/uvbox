package archive

import (
	"crypto/rand"
	"errors"
	"io"
	"os"
	"path/filepath"
)

// writeFile replaces destination only after the archive and file are closed.
func writeFile(destination string, write func(io.Writer) error) error {
	dir := filepath.Dir(destination)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}

	// Stage beside the destination for a same-filesystem rename. Use the same
	// permissions as os.Create so the user's umask applies to the final artifact.
	path := filepath.Join(dir, ".uvbox-"+rand.Text()+".tmp")
	out, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0666)
	if err != nil {
		return err
	}

	writeErr := write(out)
	err = errors.Join(writeErr, out.Close())
	if err == nil {
		err = os.Rename(path, destination)
	}
	if err != nil {
		return errors.Join(err, os.Remove(path))
	}
	return nil
}
