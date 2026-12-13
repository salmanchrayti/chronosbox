//go:build !linux

package transaction

import (
	"os"
	"time"
)

func anchoredSymlink(*os.File, string, string) error { return errAnchorUnsupported }

func anchoredChtimes(*os.File, time.Time) error { return errAnchorUnsupported }
