//go:build !linux && !windows

package transaction

import (
	"os"
	"time"
)

func anchoredSymlink(*os.File, string, string, bool) error {
	return errAnchorUnsupported
}

func anchoredSymlinkAt(_ *os.Root, _ string, _ string, dir *os.File, target, name string, isDir bool) error {
	return anchoredSymlink(dir, target, name, isDir)
}

func anchoredChtimes(*os.File, time.Time) error {
	return errAnchorUnsupported
}

func anchoredChtimesAt(_ *os.Root, _ string, _ string, f *os.File, mtime time.Time) error {
	return anchoredChtimes(f, mtime)
}

func anchoredReadlink(*os.File, string) (string, error) {
	return "", errAnchorUnsupported
}

func anchoredReadlinkAt(_ *os.Root, _ string, _ string, dir *os.File, name string) (string, error) {
	return anchoredReadlink(dir, name)
}

func isDirectorySymlink(os.FileInfo) bool { return false }

func createBackupSymlink(target, dst string, _ bool) error {
	return os.Symlink(target, dst)
}
