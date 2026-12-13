//go:build linux

package snapshot

import (
	"fmt"
	"os"
	"syscall"
)

const fsIOCloNer = 0x40049409 // FICLONE

// tryCloneFile attempts a Linux reflink. Unsupported filesystems return
// (false, nil), allowing the caller to use the independent byte-copy path.
func tryCloneFile(src, dst string, mode os.FileMode) (bool, error) {
	in, err := os.Open(src)
	if err != nil {
		return false, fmt.Errorf("open clone source: %w", err)
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return false, fmt.Errorf("create clone destination: %w", err)
	}

	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, out.Fd(), uintptr(fsIOCloNer), in.Fd())
	closeErr := out.Close()
	if errno == 0 {
		if closeErr != nil {
			_ = os.Remove(dst)
			return false, fmt.Errorf("close cloned destination: %w", closeErr)
		}
		return true, nil
	}
	if closeErr != nil {
		_ = os.Remove(dst)
		return false, fmt.Errorf("close failed clone destination: %w", closeErr)
	}
	if err := os.Remove(dst); err != nil {
		return false, fmt.Errorf("remove incomplete clone destination: %w", err)
	}
	if cloneUnsupported(errno) {
		return false, nil
	}
	return false, fmt.Errorf("reflink %q: %w", src, errno)
}

func cloneUnsupported(err syscall.Errno) bool {
	return err == syscall.EOPNOTSUPP ||
		err == syscall.ENOTTY ||
		err == syscall.EXDEV ||
		err == syscall.EINVAL ||
		err == syscall.ENOSYS
}
