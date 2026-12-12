//go:build !windows && !darwin && !dragonfly && !freebsd && !linux && !netbsd && !openbsd

package transaction

import (
	"fmt"
	"os"
)

type platformLock struct{}

func acquireFileLock(string) (lockHandle, error) {
	return nil, fmt.Errorf("cooperative transaction locks are not supported on this operating system")
}

func (l *platformLock) close() error { return nil }
