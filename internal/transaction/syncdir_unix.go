//go:build !windows

package transaction

import (
	"fmt"
	"os"
)

// syncDirectory makes directory-entry updates durable on platforms that
// support syncing directory file descriptors.
func syncDirectory(path string) error {
	directory, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open directory for sync: %w", err)
	}
	defer directory.Close()
	if err := directory.Sync(); err != nil {
		return fmt.Errorf("sync directory: %w", err)
	}
	return nil
}

// syncDirFile flushes an already-open directory handle.
func syncDirFile(dir *os.File) error { return dir.Sync() }
