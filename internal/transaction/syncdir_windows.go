//go:build windows

package transaction

import "os"

// Windows directory handles do not provide a portable equivalent of POSIX
// fsync(directory) through os.File.Sync. File contents are still flushed;
// directory-entry durability is therefore best-effort on Windows.
func syncDirectory(string) error { return nil }

// syncDirFile is a documented no-op: Go's portable API cannot flush a Windows
// directory handle.
func syncDirFile(*os.File) error { return nil }
