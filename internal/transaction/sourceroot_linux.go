//go:build linux

package transaction

import (
	"fmt"
	"os"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

// anchoredSymlink creates name as a symlink inside the directory referred to
// by dir. The /proc/self/fd path resolves through the open descriptor, not
// through the directory's name, so renaming or replacing the directory's path
// after it was opened cannot redirect the operation. symlink(2) does not follow
// the final component. If /proc is unavailable the caller falls back.
func anchoredSymlink(dir *os.File, target, name string, _ bool) error {
	anchor := fmt.Sprintf("/proc/self/fd/%d", dir.Fd())
	if _, err := os.Stat(anchor); err != nil {
		return errAnchorUnsupported
	}
	return os.Symlink(target, anchor+"/"+name)
}

func anchoredSymlinkAt(_ *os.Root, _ string, _ string, dir *os.File, target, name string, isDir bool) error {
	return anchoredSymlink(dir, target, name, isDir)
}

// anchoredChtimes sets the modification time of the open file or directory
// itself; the /proc/self/fd magic link resolves to the open inode.
func anchoredChtimesAt(_ *os.Root, _ string, _ string, f *os.File, mtime time.Time) error {
	return anchoredChtimes(f, mtime)
}

func anchoredChtimes(f *os.File, mtime time.Time) error {
	anchor := fmt.Sprintf("/proc/self/fd/%d", f.Fd())
	if _, err := os.Stat(anchor); err != nil {
		return errAnchorUnsupported
	}
	return os.Chtimes(anchor, mtime, mtime)
}

// anchoredReadlink reads the final symlink component relative to an open
// directory descriptor, avoiding a path lookup through the directory name.
func anchoredReadlinkAt(_ *os.Root, _ string, _ string, dir *os.File, name string) (string, error) {
	return anchoredReadlink(dir, name)
}

func anchoredReadlink(dir *os.File, name string) (string, error) {
	namePtr, err := syscall.BytePtrFromString(name)
	if err != nil {
		return "", err
	}
	for size := 256; size <= 1<<20; size *= 2 {
		buf := make([]byte, size)
		n, _, errno := syscall.Syscall6(
			syscall.SYS_READLINKAT,
			dir.Fd(),
			uintptr(unsafe.Pointer(namePtr)),
			uintptr(unsafe.Pointer(&buf[0])),
			uintptr(len(buf)),
			0,
			0,
		)
		runtime.KeepAlive(namePtr)
		runtime.KeepAlive(dir)

		if errno != 0 {
			return "", errno
		}
		if int(n) < len(buf) {
			return string(buf[:n]), nil
		}
	}
	return "", fmt.Errorf("symbolic link target exceeds 1 MiB")
}

func isDirectorySymlink(os.FileInfo) bool { return false }

func createBackupSymlink(target, dst string, _ bool) error {
	return os.Symlink(target, dst)
}
