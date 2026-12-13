// Package snapshot provides filesystem primitives for isolated working copies.
// It does not provide operating-system sandboxing.
package snapshot

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// CopyTree copies src into dst without hard links and without following symlinks.
// dst must not exist. Special files are rejected rather than silently skipped.
func CopyTree(src, dst string) error {
	srcAbs, err := filepath.Abs(src)
	if err != nil {
		return fmt.Errorf("resolve source: %w", err)
	}
	dstAbs, err := filepath.Abs(dst)
	if err != nil {
		return fmt.Errorf("resolve destination: %w", err)
	}
	if srcAbs == dstAbs {
		return fmt.Errorf("source and destination are identical")
	}
	if _, err := os.Lstat(dstAbs); !os.IsNotExist(err) {
		if err == nil {
			return fmt.Errorf("destination already exists: %s", dstAbs)
		}
		return fmt.Errorf("inspect destination: %w", err)
	}

	rootInfo, err := os.Lstat(srcAbs)
	if err != nil {
		return fmt.Errorf("inspect source: %w", err)
	}
	if !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("source must be a real directory")
	}
	rules, err := loadIgnoreRules(srcAbs)
	if err != nil {
		return fmt.Errorf("load ignore rules: %w", err)
	}
	if err := os.Mkdir(dstAbs, 0o700); err != nil {
		return fmt.Errorf("create destination: %w", err)
	}
	ok := false
	defer func() {
		if !ok {
			_ = os.RemoveAll(dstAbs)
		}
	}()

	var directories []struct {
		source, target string
		modTime        time.Time
		mode           fs.FileMode
	}
	err = filepath.WalkDir(srcAbs, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == srcAbs {
			return nil
		}
		rel, err := filepath.Rel(srcAbs, path)
		if err != nil {
			return err
		}
		if isControlPath(rel) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		relSlash := filepath.ToSlash(rel)
		if relSlash != ignoreFileName && rules.ignored(relSlash, info.IsDir()) {
			if info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		target := filepath.Join(dstAbs, rel)
		switch {
		case info.Mode()&os.ModeSymlink != 0:
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}
			return os.Symlink(link, target)
		case info.IsDir():
			if err := os.Mkdir(target, 0o700); err != nil {
				return err
			}
			directories = append(directories, struct {
				source, target string
				modTime        time.Time
				mode           fs.FileMode
			}{path, target, info.ModTime(), info.Mode().Perm()})
			return nil
		case info.Mode().IsRegular():
			cloned, err := tryCloneFile(path, target, info.Mode().Perm())
			if err != nil {
				return err
			}
			if cloned {
				if err := os.Chmod(target, info.Mode().Perm()); err != nil {
					return err
				}
				return os.Chtimes(target, info.ModTime(), info.ModTime())
			}
			if err := copyFile(path, target, info.Mode().Perm()); err != nil {
				return err
			}
			return os.Chtimes(target, info.ModTime(), info.ModTime())
		default:
			return fmt.Errorf("unsupported file type at %q: %s", rel, info.Mode())
		}
	})
	if err != nil {
		return fmt.Errorf("copy tree: %w", err)
	}
	// Restore directory timestamps after children have been created.
	for i := len(directories) - 1; i >= 0; i-- {
		item := directories[i]
		if err := os.Chmod(item.target, item.mode); err != nil {
			return fmt.Errorf("preserve directory mode %q: %w", item.source, err)
		}
		if err := os.Chtimes(item.target, item.modTime, item.modTime); err != nil {
			return fmt.Errorf("preserve directory timestamp %q: %w", item.source, err)
		}
	}
	if err := os.Chmod(dstAbs, rootInfo.Mode().Perm()); err != nil {
		return fmt.Errorf("preserve root mode: %w", err)
	}
	if err := os.Chtimes(dstAbs, rootInfo.ModTime(), rootInfo.ModTime()); err != nil {
		return fmt.Errorf("preserve root timestamp: %w", err)
	}
	ok = true
	return nil
}

func copyFile(src, dst string, mode fs.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		_ = os.Remove(dst)
		return copyErr
	}
	if closeErr != nil {
		_ = os.Remove(dst)
		return closeErr
	}
	if err := os.Chmod(dst, mode); err != nil {
		_ = os.Remove(dst)
		return err
	}
	return nil
}
