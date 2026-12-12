//go:build windows

package transaction

import (
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

var (
	lockKernel32     = syscall.NewLazyDLL("kernel32.dll")
	procLockFileEx   = lockKernel32.NewProc("LockFileEx")
	procUnlockFileEx = lockKernel32.NewProc("UnlockFileEx")
)

const lockfileExclusiveLock = 0x00000002

type platformLock struct {
	file       *os.File
	overlapped syscall.Overlapped
}

func acquireFileLock(path string) (lockHandle, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	lock := &platformLock{file: file}
	result, _, callErr := procLockFileEx.Call(
		uintptr(file.Fd()),
		lockfileExclusiveLock,
		0,
		1,
		0,
		uintptr(unsafe.Pointer(&lock.overlapped)),
	)
	if result == 0 {
		_ = file.Close()
		return nil, fmt.Errorf("LockFileEx: %w", callErr)
	}
	return lock, nil
}

func (l *platformLock) close() error {
	result, _, callErr := procUnlockFileEx.Call(
		uintptr(l.file.Fd()),
		0,
		1,
		0,
		uintptr(unsafe.Pointer(&l.overlapped)),
	)
	closeErr := l.file.Close()
	if result == 0 {
		return fmt.Errorf("UnlockFileEx: %w", callErr)
	}
	return closeErr
}
