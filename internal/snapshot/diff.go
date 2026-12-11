// Package snapshot provides filesystem staging and comparison primitives.
// It does not provide operating-system sandboxing.
package snapshot

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
)

type EntryKind string

const (
	RegularFile EntryKind = "file"
	Directory   EntryKind = "directory"
	Symlink     EntryKind = "symlink"
)

type ChangeKind string

const (
	Added    ChangeKind = "added"
	Modified ChangeKind = "modified"
	Deleted  ChangeKind = "deleted"
)

// Entry is a stable, path-relative description of one filesystem object.
// Hash is populated for regular files; symlink targets are recorded separately.
type Entry struct {
	Path       string     `json:"path"`
	Kind       EntryKind  `json:"kind"`
	Mode       fs.FileMode `json:"mode"`
	SHA256     string     `json:"sha256,omitempty"`
	LinkTarget string     `json:"link_target,omitempty"`
}

// Change describes the transition from a before tree to an after tree.
// Before and After are nil when the object is absent on that side.
type Change struct {
	Path   string     `json:"path"`
	Status ChangeKind `json:"status"`
	Before *Entry     `json:"before,omitempty"`
	After  *Entry     `json:"after,omitempty"`
}

// Diff compares two directory trees without following symlinks. Control
// directories (.git and .chronosbox) are excluded from both trees.
// Unsupported filesystem objects cause an error rather than being ignored.
func Diff(beforeRoot, afterRoot string) ([]Change, error) {
	before, err := scanTree(beforeRoot)
	if err != nil {
		return nil, fmt.Errorf("scan before tree: %w", err)
	}
	after, err := scanTree(afterRoot)
	if err != nil {
		return nil, fmt.Errorf("scan after tree: %w", err)
	}

	paths := make(map[string]struct{}, len(before)+len(after))
	for path := range before {
		paths[path] = struct{}{}
	}
	for path := range after {
		paths[path] = struct{}{}
	}

	ordered := make([]string, 0, len(paths))
	for path := range paths {
		ordered = append(ordered, path)
	}
	sort.Strings(ordered)

	changes := make([]Change, 0)
	for _, path := range ordered {
		b, bok := before[path]
		a, aok := after[path]
		switch {
		case !bok:
			entry := a
			changes = append(changes, Change{Path: path, Status: Added, After: &entry})
		case !aok:
			entry := b
			changes = append(changes, Change{Path: path, Status: Deleted, Before: &entry})
		case !entriesEqual(b, a):
			beforeEntry, afterEntry := b, a
			changes = append(changes, Change{Path: path, Status: Modified, Before: &beforeEntry, After: &afterEntry})
		}
	}
	return changes, nil
}

func scanTree(root string) (map[string]Entry, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	info, err := os.Lstat(abs)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("root must be a real directory: %s", root)
	}

	entries := make(map[string]Entry)
	err = filepath.WalkDir(abs, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == abs {
			return nil
		}
		rel, err := filepath.Rel(abs, path)
		if err != nil {
			return err
		}
		if isControlPath(rel) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel = filepath.ToSlash(rel)
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}

		entry := Entry{Path: rel, Mode: info.Mode().Perm()}
		switch {
		case info.Mode()&os.ModeSymlink != 0:
			entry.Kind = Symlink
			entry.LinkTarget, err = os.Readlink(path)
			if err != nil {
				return err
			}
		case info.IsDir():
			entry.Kind = Directory
		case info.Mode().IsRegular():
			entry.Kind = RegularFile
			entry.SHA256, err = hashFile(path)
			if err != nil {
				return err
			}
		default:
			return fmt.Errorf("unsupported file type at %q: %s", rel, info.Mode())
		}
		entries[rel] = entry
		return nil
	})
	if err != nil {
		return nil, err
	}
	return entries, nil
}

func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func entriesEqual(a, b Entry) bool {
	return a.Kind == b.Kind && a.Mode == b.Mode &&
		a.SHA256 == b.SHA256 && a.LinkTarget == b.LinkTarget
}
