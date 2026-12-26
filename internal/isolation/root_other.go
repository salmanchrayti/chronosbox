//go:build !linux

package isolation

import "fmt"

// BuildFilesystemRoot is available only on Linux.
func BuildFilesystemRoot(string, string, []string) error {
	return fmt.Errorf("filesystem-root isolation is only available on Linux")
}
