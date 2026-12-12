//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd

package transaction

import (
	"fmt"
	"os"
	"syscall"
)

type platformLock struct {
	file *os.File
}

func acquireFileLock(path string) (lockHandle, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX); err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("acquire operating-system lock: %w", err)
	}
	return &platformLock{file: file}, nil
}

func (l *platformLock) close() error {
	unlockErr := syscall.Flock(int(l.file.Fd()), syscall.LOCK_UN)
	closeErr := l.file.Close()
	if unlockErr != nil {
		return unlockErr
	}
	return closeErr
}
