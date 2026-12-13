//go:build !windows && !darwin && !dragonfly && !freebsd && !linux && !netbsd && !openbsd

package transaction

import "fmt"

func acquireFileLock(string) (lockHandle, error) {
	return nil, fmt.Errorf("cooperative transaction locks are not supported on this operating system")
}
