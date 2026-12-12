//go:build !linux

package isolation

import (
	"fmt"
	"runtime"
)

// LandlockABI reports that Landlock is a Linux-only kernel facility.
func LandlockABI() (int, error) {
	return 0, fmt.Errorf("Landlock is only available on Linux (current platform: %s)", runtime.GOOS)
}

// RestrictToDirectory is unavailable outside Linux.
func RestrictToDirectory(string) error {
	_, err := LandlockABI()
	return err
}
