package transaction

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

type lockHandle interface {
	close() error
}

type heldLocks struct {
	files []lockHandle
}

func (h *heldLocks) Close() error {
	var first error
	for i := len(h.files) - 1; i >= 0; i-- {
		if err := h.files[i].close(); err != nil && first == nil {
			first = err
		}
	}
	h.files = nil
	return first
}

func resourceIdentity(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	real, err := filepath.EvalSymlinks(abs)
	if err == nil {
		abs = real
	} else if os.IsNotExist(err) {
		// Resolve the nearest existing ancestor, then append the missing path
		// components. This also supports workspaces with new parent directories.
		cursor := abs
		var suffix []string
		for {
			parent := filepath.Dir(cursor)
			if parent == cursor {
				return "", fmt.Errorf("cannot canonicalize lock resource %q", path)
			}
			suffix = append([]string{filepath.Base(cursor)}, suffix...)
			cursor = parent
			resolved, resolveErr := filepath.EvalSymlinks(cursor)
			if resolveErr == nil {
				abs = filepath.Join(append([]string{resolved}, suffix...)...)
				break
			}
			if !os.IsNotExist(resolveErr) {
				return "", fmt.Errorf("canonicalize lock resource parent: %w", resolveErr)
			}
		}
	} else {
		return "", fmt.Errorf("canonicalize lock resource: %w", err)
	}
	abs = filepath.Clean(abs)
	if runtime.GOOS == "windows" {
		abs = strings.ToLower(abs)
	}
	return abs, nil
}

func acquireResourceLock(resource string) (lockHandle, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return nil, fmt.Errorf("locate lock storage: %w", err)
	}
	dir := filepath.Join(cache, "chronosbox", "locks")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create lock storage: %w", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return nil, fmt.Errorf("secure lock storage: %w", err)
	}
	identity, err := resourceIdentity(resource)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256([]byte(identity))
	lock, err := acquireFileLock(filepath.Join(dir, fmt.Sprintf("%x.lock", sum)))
	if err != nil {
		return nil, fmt.Errorf("lock %s: %w", resource, err)
	}
	return lock, nil
}

func acquireTransactionLocks(source, workspace string) (*heldLocks, error) {
	sourceIdentity, err := resourceIdentity(source)
	if err != nil {
		return nil, fmt.Errorf("canonicalize source lock: %w", err)
	}
	workspaceIdentity, err := resourceIdentity(workspace)
	if err != nil {
		return nil, fmt.Errorf("canonicalize workspace lock: %w", err)
	}
	if pathsOverlap(sourceIdentity, workspaceIdentity) {
		return nil, fmt.Errorf("source and workspace lock resources must not overlap")
	}
	held := &heldLocks{}
	for _, resource := range []string{source, workspace} {
		lock, err := acquireResourceLock(resource)
		if err != nil {
			_ = held.Close()
			return nil, err
		}
		held.files = append(held.files, lock)
	}
	return held, nil
}
