package snapshot

import (
	"fmt"
	"sort"
)

// Scan returns a stable, path-sorted description of a directory tree.
// It applies the root .chronosignore rules, excludes control directories,
// hashes regular-file contents, and rejects unsupported filesystem objects.
// The returned entries describe a point-in-time scan; this function does not
// lock the tree against concurrent modification.
func Scan(root string) ([]Entry, error) {
	rules, err := loadIgnoreRules(root)
	if err != nil {
		return nil, fmt.Errorf("load ignore rules: %w", err)
	}
	byPath, err := scanTree(root, rules)
	if err != nil {
		return nil, fmt.Errorf("scan tree: %w", err)
	}
	paths := make([]string, 0, len(byPath))
	for name := range byPath {
		paths = append(paths, name)
	}
	sort.Strings(paths)

	entries := make([]Entry, 0, len(paths))
	for _, name := range paths {
		entries = append(entries, byPath[name])
	}
	return entries, nil
}
