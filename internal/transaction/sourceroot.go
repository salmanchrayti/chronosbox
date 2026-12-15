package transaction

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// errAnchorUnsupported is returned by platform helpers that cannot perform an
// operation relative to an already-open directory. Callers may fall back to a
// path-based operation on platforms where that fallback is permitted.
var errAnchorUnsupported = errors.New("descriptor-anchored operation unsupported on this platform")

// sourceRoot performs commit and recovery mutations of the source tree through an os.Root
// opened once on the source directory. The kernel (or, on Windows, the handle
// API) then guarantees that no operation can resolve outside the source root,
// even if a non-cooperating process replaces a directory with a symlink after
// the recovery preflight has run.
//
// Guarantees and limits:
//   - Confinement: no operation reaches outside the root. This holds for
//     removal, directory creation, regular-file creation, permission changes,
//     and the platform-specific anchored symlink and modification-time paths.
//   - Hygiene: every parent component is additionally checked with Lstat and
//     rejected if it is a symlink or non-directory. A swap that lands between
//     that check and the use can at worst redirect an operation to another
//     location inside the same source root; it cannot escape the root.
//   - On Windows, modification times and symbolic links use NT operations
//     relative to retained directory handles. Unsupported operations fail
//     closed and never fall back to path-based mutations.
//   - On platforms other than Linux and Windows, symlink creation and
//     modification-time updates may use path-based fallbacks.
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
	if err := validateSourcePath(rel); err != nil {
		return false, err
	}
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
	info, err := s.root.Lstat(rel)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if info.IsDir() && info.Mode()&os.ModeSymlink == 0 {
		if err := rejectControlDirectoriesAt(s.root, rel, info); err != nil {
			return err
		}
	}
	return removeTree(s.root, rel)
}

func removeTree(root *os.Root, name string) error {
	for _, part := range strings.Split(filepath.ToSlash(name), "/") {
		if strings.EqualFold(part, ".git") || strings.EqualFold(part, ".chronosbox") {
			return fmt.Errorf("refusing to remove protected control directory %q", name)
		}
	}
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
		opened, statErr := sub.Stat(".")
		if statErr != nil || !os.SameFile(info, opened) {
			_ = sub.Close()
			return fmt.Errorf("directory changed while removing %q", name)
		}
		if err := rejectControlDirectoriesAt(sub, ".", opened); err != nil {
			_ = sub.Close()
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
	parentsExist, err := s.checkParents(rel, false)
	if err != nil {
		return err
	}
	if !parentsExist {
		return fmt.Errorf("parent directory missing while restoring %q", rel)
	}
	switch {
	case info.Mode()&os.ModeSymlink != 0:
		link, err := os.Readlink(backupPath)
		if err != nil {
			return err
		}
		return s.symlink(link, rel, info.Mode()&os.ModeDir != 0 || isDirectorySymlink(info))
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

func (s *sourceRoot) symlink(target, rel string, isDir bool) error {
	parent := filepath.ToSlash(filepath.Dir(filepath.FromSlash(rel)))
	dir, err := s.root.Open(parent)
	if err != nil {
		return err
	}
	defer dir.Close()

	err = anchoredSymlinkAt(s.root, s.dir, rel, dir, target, filepath.Base(filepath.FromSlash(rel)), isDir)
	if errors.Is(err, errAnchorUnsupported) {
		if runtime.GOOS == "windows" {
			return err
		}
		return os.Symlink(target, filepath.Join(s.dir, filepath.FromSlash(rel)))
	}
	return err
}

func (s *sourceRoot) setTimes(f *os.File, rel string, mtime time.Time) error {
	err := anchoredChtimesAt(s.root, s.dir, rel, f, mtime)
	if errors.Is(err, errAnchorUnsupported) {
		if runtime.GOOS == "windows" {
			return err
		}
		return os.Chtimes(filepath.Join(s.dir, filepath.FromSlash(rel)), mtime, mtime)
	}
	return err
}

// backupObject copies an object from the source root into the private
// transaction workspace. Every source lookup is rooted at the already-open
// directory; identity checks detect replacement between Lstat and open.
func (s *sourceRoot) backupObject(rel, dst string, info os.FileInfo) error {
	fallbackPath := filepath.Join(s.dir, filepath.FromSlash(rel))
	return backupObjectAt(s.root, s.dir, rel, dst, info, fallbackPath)
}

func backupObjectAt(root *os.Root, rootPath, rel, dst string, info os.FileInfo, fallbackPath string) error {
	switch {
	case info.Mode()&os.ModeSymlink != 0:
		link, err := readlinkAtRoot(root, rootPath, rel, fallbackPath)
		if err != nil {
			return err
		}
		current, err := root.Lstat(rel)
		if err != nil || !os.SameFile(info, current) {
			return fmt.Errorf("source object changed while backing up %q", rel)
		}
		return createBackupSymlink(link, dst, info.Mode()&os.ModeDir != 0 || isDirectorySymlink(info))

	case info.IsDir():
		sub, err := root.OpenRoot(rel)
		if err != nil {
			return err
		}
		defer sub.Close()
		opened, err := sub.Stat(".")
		if err != nil || !os.SameFile(info, opened) {
			return fmt.Errorf("source directory changed while backing up %q", rel)
		}
		if err := os.Mkdir(dst, 0o700); err != nil {
			return err
		}
		dir, err := sub.Open(".")
		if err != nil {
			return err
		}
		entries, readErr := dir.ReadDir(-1)
		closeErr := dir.Close()
		if readErr != nil {
			return readErr
		}
		if closeErr != nil {
			return closeErr
		}
		for _, entry := range entries {
			name := entry.Name()
			childInfo, err := sub.Lstat(name)
			if err != nil {
				return err
			}
			if err := backupObjectAt(sub, filepath.Join(rootPath, filepath.FromSlash(rel)), name, filepath.Join(dst, name), childInfo, filepath.Join(fallbackPath, name)); err != nil {
				return err
			}
		}
		if err := os.Chmod(dst, info.Mode().Perm()); err != nil {
			return err
		}
		return os.Chtimes(dst, info.ModTime(), info.ModTime())

	case info.Mode().IsRegular():
		in, err := root.Open(rel)
		if err != nil {
			return err
		}
		opened, statErr := in.Stat()
		if statErr != nil || !os.SameFile(info, opened) || !opened.Mode().IsRegular() {
			_ = in.Close()
			return fmt.Errorf("source file changed while backing up %q", rel)
		}
		out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm())
		if err != nil {
			_ = in.Close()
			return err
		}
		_, copyErr := io.Copy(out, in)
		inCloseErr := in.Close()
		outCloseErr := out.Close()
		if copyErr != nil {
			_ = os.Remove(dst)
			return copyErr
		}
		if inCloseErr != nil {
			_ = os.Remove(dst)
			return inCloseErr
		}
		if outCloseErr != nil {
			_ = os.Remove(dst)
			return outCloseErr
		}
		if err := os.Chmod(dst, info.Mode().Perm()); err != nil {
			_ = os.Remove(dst)
			return err
		}
		if err := os.Chtimes(dst, info.ModTime(), info.ModTime()); err != nil {
			_ = os.Remove(dst)
			return err
		}
		return nil

	default:
		return fmt.Errorf("unsupported source object at %s: %s", rel, info.Mode())
	}
}

// readlinkAtRoot reads a symlink without following its final path component.
// Windows uses an NT reparse-point query on the final component. Other
// unsupported platforms retain their documented path-based fallback.
func readlinkAtRoot(root *os.Root, rootPath, rel, fallbackPath string) (string, error) {
	parent := filepath.ToSlash(filepath.Dir(filepath.FromSlash(rel)))
	dir, err := root.Open(parent)
	if err != nil {
		return "", err
	}
	link, readErr := anchoredReadlinkAt(root, rootPath, rel, dir, filepath.Base(filepath.FromSlash(rel)))
	closeErr := dir.Close()
	if errors.Is(readErr, errAnchorUnsupported) {
		if runtime.GOOS == "windows" {
			return "", readErr
		}
		return os.Readlink(fallbackPath)
	}
	if readErr != nil {
		return "", readErr
	}
	if closeErr != nil {
		return "", closeErr
	}
	return link, nil
}

// rejectControlDirectories checks a directory tree without resolving paths
// outside the already-open source root and without following symbolic links.
func (s *sourceRoot) rejectControlDirectories(rel string) error {
	info, err := s.root.Lstat(rel)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil
	}
	return rejectControlDirectoriesAt(s.root, rel, info)
}

func rejectControlDirectoriesAt(root *os.Root, rel string, info os.FileInfo) error {
	sub, err := root.OpenRoot(rel)
	if err != nil {
		return err
	}
	defer sub.Close()
	opened, err := sub.Stat(".")
	if err != nil || !os.SameFile(info, opened) {
		return fmt.Errorf("directory changed during protected-directory check: %q", rel)
	}
	dir, err := sub.Open(".")
	if err != nil {
		return err
	}
	entries, readErr := dir.ReadDir(-1)
	closeErr := dir.Close()
	if readErr != nil {
		return readErr
	}
	if closeErr != nil {
		return closeErr
	}
	for _, entry := range entries {
		name := entry.Name()
		childRel := rel + "/" + name
		if strings.EqualFold(name, ".git") || strings.EqualFold(name, ".chronosbox") {
			return fmt.Errorf("refusing to replace directory containing protected control directory %q", childRel)
		}
		childInfo, err := sub.Lstat(name)
		if err != nil {
			return err
		}
		if childInfo.IsDir() && childInfo.Mode()&os.ModeSymlink == 0 {
			if err := rejectControlDirectoriesAt(sub, name, childInfo); err != nil {
				return err
			}
		}
	}
	return nil
}

// setDirectoryMetadata applies metadata through an opened directory handle.
func (s *sourceRoot) setDirectoryMetadata(rel string, mode os.FileMode, mtime time.Time) error {
	if _, err := s.checkParents(rel, false); err != nil {
		return err
	}
	info, err := s.root.Lstat(rel)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("expected real directory at %q", rel)
	}
	dir, err := s.root.Open(rel)
	if err != nil {
		return err
	}
	defer dir.Close()
	opened, err := dir.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return fmt.Errorf("directory changed while applying metadata: %q", rel)
	}
	if err := dir.Chmod(mode); err != nil {
		return err
	}
	return s.setTimes(dir, rel, mtime)
}
