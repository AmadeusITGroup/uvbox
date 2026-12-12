package targz

import (
	"errors"
	"io"
	"testing"
)

type headerOnlyWriter struct{ wroteHeader bool }

func (w *headerOnlyWriter) Write(p []byte) (int, error) {
	if w.wroteHeader {
		return 0, io.ErrShortWrite
	}
	w.wroteHeader = true
	return len(p), nil
}

func TestWriteReportsFlushFailure(t *testing.T) {
	// An empty tar fits in the compressor's buffer. Accept the gzip header,
	// then fail when Close flushes the compressed data.
	err := Write(t.Context(), &headerOnlyWriter{}, nil)
	if !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("expected a short write error, got %v", err)
	}
}
