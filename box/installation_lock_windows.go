package main

import (
	"os"

	"golang.org/x/sys/windows"
)

// lockFile waits for exclusive access to the first byte of file. Every launcher
// locks the same range, so one byte is enough even when the file is empty.
func lockFile(file *os.File) error {
	// LockFileEx takes the length as two halves of a 64-bit byte count.
	const (
		reserved        = 0
		bytesToLockLow  = 1
		bytesToLockHigh = 0
	)

	// A zero offset starts the locked range at the beginning of the file.
	offset := windows.Overlapped{}
	return windows.LockFileEx(
		windows.Handle(file.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK,
		reserved, bytesToLockLow, bytesToLockHigh, &offset,
	)
}
