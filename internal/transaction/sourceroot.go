package transaction

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// errAnchorUnsupported is returned by platform helpers that cannot perform an
// operation relative to an already-open directory. Callers fall back to a
// path-based operation that is documented as weaker (see docs/RECOVERY_JOURNAL.md).
var errAnchorUnsupported = errors.New("descriptor-anchored operation unsupported on this platform")

// sourceRoot performs commit, in-process rollback, and recovery mutations of the source tree through an os.Root
// opened once on the source directory. The kernel (or, on Windows, the handle
// API) then guarantees that no operation can resolve outside the source root,
// even if a non-cooperating process replaces a directory with a symlink after
// the recovery preflight has run.
//
// Guarantees and limits:
//   - Confinement: no operation reaches outside the root. This holds for
//     removal, directory creation, regular-file creation, permission changes
//     and, on Linux, symlink creation and modification times.
//   - Hygiene: every parent component is additionally checked with Lstat and
//     rejected if it is a symlink or non-directory. A swap that lands between
//     that check and the use can at worst redirect an operation to another
//     location inside the same source root; it cannot escape the root.
//   - On non-Linux platforms symlink creation and modification-time updates
//     fall back to path-based calls after the parent check (residual TOCTOU
//     for those two operations only).
type sourceRoot struct {
	dir  string
	root *os.Root
}

func openSourceRoot(dir string) (*sourceRoot, error) {
	before, err := os.Lstat(dir)
	if err != nil {
		return nil, fmt.Errorf("inspect source root: %w", err)
	}
	if !before.IsDir() || before.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("source root is not a real directory")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("open source root: %w", err)
	}
	opened, err := root.Stat(".")
	if err != nil || !os.SameFile(before, opened) {
		_ = root.Close()
		return nil, fmt.Errorf("source root changed while being opened")
	}
	return &sourceRoot{dir: dir, root: root}, nil
}

func (s *sourceRoot) Close() error { return s.root.Close() }

// checkParents verifies every parent component of rel. When create is true a
// missing component is created with mode 0700; otherwise a missing component
// is reported by exists == false (the target then cannot exist either).
func (s *sourceRoot) checkParents(rel string, create bool) (exists bool, err error) {
	parts := strings.Split(filepath.ToSlash(rel), "/")
	current := ""
	for _, part := range parts[:len(parts)-1] {
		if current == "" {
			current = part
		} else {
			current += "/" + part
		}
		info, err := s.root.Lstat(current)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				return false, err
			}
			if !create {
				return false, nil
			}
			if err := s.root.Mkdir(current, 0o700); err != nil {
				return false, err
			}
			continue
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return false, fmt.Errorf("unsafe parent directory %q while recovering %q", current, rel)
		}
	}
	return true, nil
}

// removeAll removes rel (a file, symlink, or directory tree) without following
// symlinks. A missing target is not an error.
func (s *sourceRoot) removeAll(rel string) error {
	return removeTree(s.root, rel)
}

func removeTree(root *os.Root, name string) error {
	info, err := root.Lstat(name)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if info.IsDir() && info.Mode()&os.ModeSymlink == 0 {
		sub, err := root.OpenRoot(name)
		if err != nil {
			return err
		}
		dirFile, err := sub.Open(".")
		if err != nil {
			_ = sub.Close()
			return err
		}
		names, err := dirFile.Readdirnames(-1)
		_ = dirFile.Close()
		if err != nil {
			_ = sub.Close()
			return err
		}
		for _, child := range names {
			if err := removeTree(sub, child); err != nil {
				_ = sub.Close()
				return err
			}
		}
		if err := sub.Close(); err != nil {
			return err
		}
	}
	if err := root.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// syncParent flushes the directory containing rel.
func (s *sourceRoot) syncParent(rel string) error {
	parent := filepath.ToSlash(filepath.Dir(filepath.FromSlash(rel)))
	dir, err := s.root.Open(parent)
	if err != nil {
		return fmt.Errorf("open directory for sync: %w", err)
	}
	defer dir.Close()
	if err := syncDirFile(dir); err != nil {
		return fmt.Errorf("sync directory: %w", err)
	}
	return nil
}

// restoreObject copies the backed-up object at backupPath (a path inside the
// ChronosBox-private workspace, which is outside the hostile-writer model)
// into the source root at rel. rel must not already exist.
func (s *sourceRoot) restoreObject(backupPath, rel string, info os.FileInfo) error {
	switch {
	case info.Mode()&os.ModeSymlink != 0:
		link, err := os.Readlink(backupPath)
		if err != nil {
			return err
		}
		return s.symlink(link, rel)
	case info.IsDir():
		if err := s.root.Mkdir(rel, 0o700); err != nil {
			return err
		}
		entries, err := os.ReadDir(backupPath)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			from := filepath.Join(backupPath, entry.Name())
			childInfo, err := os.Lstat(from)
			if err != nil {
				return err
			}
			if err := s.restoreObject(from, rel+"/"+entry.Name(), childInfo); err != nil {
				return err
			}
		}
		dir, err := s.root.Open(rel)
		if err != nil {
			return err
		}
		defer dir.Close()
		if err := dir.Chmod(info.Mode().Perm()); err != nil {
			return err
		}
		return s.setTimes(dir, rel, info.ModTime())
	case info.Mode().IsRegular():
		in, err := os.Open(backupPath)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := s.root.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm())
		if err != nil {
			return err
		}
		fail := func(cause error) error {
			_ = out.Close()
			_ = s.root.Remove(rel)
			return cause
		}
		if _, err := io.Copy(out, in); err != nil {
			return fail(err)
		}
		if err := out.Chmod(info.Mode().Perm()); err != nil {
			return fail(err)
		}
		if err := s.setTimes(out, rel, info.ModTime()); err != nil {
			return fail(err)
		}
		if err := out.Close(); err != nil {
			_ = s.root.Remove(rel)
			return err
		}
		return nil
	default:
		return fmt.Errorf("unsupported file type at %s: %s", backupPath, info.Mode())
	}
}

func (s *sourceRoot) symlink(target, rel string) error {
	parent := filepath.ToSlash(filepath.Dir(filepath.FromSlash(rel)))
	dir, err := s.root.Open(parent)
	if err != nil {
		return err
	}
	defer dir.Close()
	err = anchoredSymlink(dir, target, filepath.Base(filepath.FromSlash(rel)))
	if errors.Is(err, errAnchorUnsupported) {
		// Documented fallback: parents were verified by checkParents.
		return os.Symlink(target, filepath.Join(s.dir, filepath.FromSlash(rel)))
	}
	return err
}

func (s *sourceRoot) setTimes(f *os.File, rel string, mtime time.Time) error {
	err := anchoredChtimes(f, mtime)
	if errors.Is(err, errAnchorUnsupported) {
		return os.Chtimes(filepath.Join(s.dir, filepath.FromSlash(rel)), mtime, mtime)
	}
	return err
}
