//go:build !linux

package snapshot

import "os"

// tryCloneFile reports that native cloning is unavailable on this platform.
// CopyTree then uses its portable independent byte-copy implementation.
func tryCloneFile(src, dst string, mode os.FileMode) (bool, error) {
	return false, nil
}
