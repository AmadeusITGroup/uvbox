//go:build darwin || linux

package main

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

// lockFile passes the open lock file's descriptor to flock. LOCK_EX requests
// exclusive access and, without LOCK_NB, waits for the current owner to finish.
// Retry only if a signal interrupted the wait (EINTR).
func lockFile(file *os.File) error {
	for {
		err := unix.Flock(int(file.Fd()), unix.LOCK_EX)
		if !errors.Is(err, unix.EINTR) {
			return err
		}
	}
}
