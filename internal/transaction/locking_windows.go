//go:build windows

package transaction

import (
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

var (
	lockKernel32 = syscall.NewLazyDLL("kernel32.dll")
	procLockFileEx = lockKernel32.NewProc("LockFileEx")
	procUnlockFileEx = lockKernel32.NewProc("UnlockFileEx")
)

const lockfileExclusiveLock = 0x00000002

func acquireFileLock(path string) (*os.File, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil { return nil, err }
	var overlapped syscall.Overlapped
	result, _, callErr := procLockFileEx.Call(uintptr(file.Fd()), lockfileExclusiveLock, 0, 1, 0, uintptr(unsafe.Pointer(&overlapped)))
	if result == 0 {
		_ = file.Close()
		return nil, fmt.Errorf("LockFileEx: %w", callErr)
	}
	// Keep the OVERLAPPED structure alive for the duration of the lock.
	return &lockedWindowsFile{File:file, overlapped:overlapped}.file, nil
}

type lockedWindowsFile struct { file *os.File; overlapped syscall.Overlapped }

func releaseFileLock(file *os.File) error {
	// The kernel releases an outstanding byte-range lock when the handle closes.
	return file.Close()
}
