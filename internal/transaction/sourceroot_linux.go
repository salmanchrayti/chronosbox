//go:build linux

package transaction

import (
	"fmt"
	"os"
	"time"
)

// anchoredSymlink creates name as a symlink inside the directory referred to
// by dir. The /proc/self/fd path resolves through the open descriptor, not
// through the directory's name, so renaming or replacing the directory's path
// after it was opened cannot redirect the operation. symlink(2) does not follow
// the final component. If /proc is unavailable the caller falls back.
func anchoredSymlink(dir *os.File, target, name string) error {
	anchor := fmt.Sprintf("/proc/self/fd/%d", dir.Fd())
	if _, err := os.Stat(anchor); err != nil {
		return errAnchorUnsupported
	}
	return os.Symlink(target, anchor+"/"+name)
}

// anchoredChtimes sets the modification time of the open file or directory
// itself; the /proc/self/fd magic link resolves to the open inode.
func anchoredChtimes(f *os.File, mtime time.Time) error {
	anchor := fmt.Sprintf("/proc/self/fd/%d", f.Fd())
	if _, err := os.Stat(anchor); err != nil {
		return errAnchorUnsupported
	}
	return os.Chtimes(anchor, mtime, mtime)
}
