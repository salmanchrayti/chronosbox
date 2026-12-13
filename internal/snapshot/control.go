package snapshot

import (
	"path/filepath"
	"strings"
)

// isControlPath reports whether a relative path is inside a repository
// control directory at any depth.
func isControlPath(rel string) bool {
	for _, part := range strings.Split(filepath.ToSlash(rel), "/") {
		if part == ".git" || part == ".chronosbox" {
			return true
		}
	}
	return false
}
