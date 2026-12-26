//go:build windows

package transaction

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/salmanchrayti/chronosbox/internal/transaction/windowsprobe"
)

// openMatchingNativeRoot obtains a handle-relative NT root and verifies that
// it is the same filesystem object already anchored by os.Root.
func openMatchingNativeRoot(root *os.Root, rootPath string, forCreate bool) (*windowsprobe.Root, error) {
	if root == nil {
		return nil, fmt.Errorf("nil source root")
	}
	var nativeRoot *windowsprobe.Root
	var err error
	if forCreate {
		nativeRoot, err = windowsprobe.OpenRootForCreate(rootPath)
	} else {
		nativeRoot, err = windowsprobe.OpenRoot(rootPath)
	}
	if err != nil {
		return nil, fmt.Errorf("open native source root: %w", err)
	}
	rootFile, err := root.Open(".")
	if err != nil {
		_ = nativeRoot.Close()
		return nil, fmt.Errorf("open os.Root identity handle: %w", err)
	}
	same, identityErr := nativeRoot.SameFile(rootFile)
	closeErr := rootFile.Close()
	if identityErr != nil || closeErr != nil || !same {
		_ = nativeRoot.Close()
		if identityErr != nil {
			return nil, identityErr
		}
		if closeErr != nil {
			return nil, closeErr
		}
		return nil, fmt.Errorf("source root changed while opening native directory handle")
	}
	return nativeRoot, nil
}

// anchoredChtimesAt opens the final component relative to a retained NT root
// with FILE_WRITE_ATTRIBUTES. It does not depend on the access rights of the
// os.File handle passed by the generic implementation.
func anchoredChtimesAt(root *os.Root, rootPath, rel string, _ *os.File, mtime time.Time) error {
	nativeRoot, err := openMatchingNativeRoot(root, rootPath, false)
	if err != nil {
		return err
	}
	defer nativeRoot.Close()
	if err := nativeRoot.SetMtimeAt(rel, mtime); err != nil {
		return fmt.Errorf("set modification time through anchored handle: %w", err)
	}
	return nil
}

// anchoredSymlinkAt creates a symbolic-link reparse point relative to a
// retained native root with the directory-entry creation rights requested.
func anchoredSymlinkAt(root *os.Root, rootPath, rel string, _ *os.File, target, _ string, isDir bool) error {
	nativeRoot, err := openMatchingNativeRoot(root, rootPath, true)
	if err != nil {
		return err
	}
	defer nativeRoot.Close()
	if err := nativeRoot.Symlink(rel, target, isDir); err != nil {
		return fmt.Errorf("create anchored symbolic link: %w", err)
	}
	return nil
}

// anchoredReadlinkAt reads a symbolic-link reparse point relative to a
// retained native root without following the final component.
func anchoredReadlinkAt(root *os.Root, rootPath, rel string, _ *os.File, _ string) (string, error) {
	nativeRoot, err := openMatchingNativeRoot(root, rootPath, false)
	if err != nil {
		return "", err
	}
	defer nativeRoot.Close()
	target, err := nativeRoot.Readlink(rel)
	if err != nil {
		return "", fmt.Errorf("read anchored symbolic link: %w", err)
	}
	return target, nil
}

// isDirectorySymlink reads the directory attribute retained by os.Lstat for
// a Windows symbolic-link reparse point. Go intentionally omits ModeDir for
// name-surrogate reparse points, so Mode() alone cannot distinguish file and
// directory symlinks.
func isDirectorySymlink(info os.FileInfo) bool {
	data, ok := info.Sys().(*syscall.Win32FileAttributeData)
	return ok && data.FileAttributes&syscall.FILE_ATTRIBUTE_DIRECTORY != 0
}

// createBackupSymlink writes into the private transaction workspace. The
// workspace is outside the hostile source-tree model, but the native helper
// preserves the file-versus-directory symlink type explicitly.
func createBackupSymlink(target, dst string, isDir bool) error {
	root, err := windowsprobe.OpenRootForCreate(filepath.Dir(dst))
	if err != nil {
		return fmt.Errorf("open backup directory for symbolic link: %w", err)
	}
	defer root.Close()
	return root.Symlink(filepath.Base(dst), target, isDir)
}
