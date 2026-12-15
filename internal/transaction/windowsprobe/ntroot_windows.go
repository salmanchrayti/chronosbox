//go:build windows

package windowsprobe

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	objCaseInsensitive = 0x00000040
	objDontReparse     = 0x00001000

	fileOpenReparsePoint = 0x00200000
	fileSynchronous      = 0x00000020
	fileAddFile          = 0x00000002
	fileAddSubdirectory  = 0x00000004
)

type attributeTagInfo struct {
	Attributes uint32
	ReparseTag uint32
}

type Root struct {
	handle windows.Handle
	volume string
}

func ntOpen(
	parent windows.Handle,
	name string,
	access uint32,
	options uint32,
) (windows.Handle, error) {
	u, err := windows.NewNTUnicodeString(name)
	if err != nil {
		return 0, err
	}

	oa := windows.OBJECT_ATTRIBUTES{
		Length:        uint32(unsafe.Sizeof(windows.OBJECT_ATTRIBUTES{})),
		RootDirectory: parent,
		ObjectName:    u,
		Attributes:    objCaseInsensitive | objDontReparse,
	}

	var (
		handle windows.Handle
		iosb   windows.IO_STATUS_BLOCK
	)

	err = windows.NtCreateFile(
		&handle,
		access,
		&oa,
		&iosb,
		nil,
		windows.FILE_ATTRIBUTE_NORMAL,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		windows.FILE_OPEN,
		options|fileOpenReparsePoint|fileSynchronous,
		0,
		0,
	)
	runtime.KeepAlive(u)

	if err != nil {
		return 0, fmt.Errorf("NtCreateFile %q: %w", name, err)
	}
	return handle, nil
}

func verifyDirectory(h windows.Handle) error {
	var info attributeTagInfo

	err := windows.GetFileInformationByHandleEx(
		h,
		windows.FileAttributeTagInfo,
		(*byte)(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	)
	if err != nil {
		return fmt.Errorf("query file attributes: %w", err)
	}

	if info.Attributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return fmt.Errorf(
			"reparse point rejected (tag 0x%08x)",
			info.ReparseTag,
		)
	}

	if info.Attributes&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
		return fmt.Errorf("path component is not a directory")
	}

	return nil
}

func OpenRoot(path string) (*Root, error) {
	return openRoot(path, false)
}

// OpenRootForCreate opens a root whose handle also has the rights needed to
// create file and directory entries directly beneath it.
func OpenRootForCreate(path string) (*Root, error) {
	return openRoot(path, true)
}

func openRoot(path string, createChildren bool) (*Root, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}

	volume := filepath.VolumeName(abs)
	if volume == "" || strings.HasPrefix(volume, `\\`) {
		return nil, fmt.Errorf("only local drive paths are supported: %q", path)
	}

	volumeRoot := volume + `\`
	rel, err := filepath.Rel(volumeRoot, abs)
	if err != nil {
		return nil, err
	}

	volumeAccess := uint32(windows.FILE_LIST_DIRECTORY |
		windows.FILE_TRAVERSE |
		windows.FILE_READ_ATTRIBUTES |
		windows.SYNCHRONIZE)
	if createChildren && rel == "." {
		volumeAccess |= fileAddFile | fileAddSubdirectory
	}
	h, err := ntOpen(
		0,
		`\??\`+volumeRoot,
		volumeAccess,
		windows.FILE_DIRECTORY_FILE,
	)
	if err != nil {
		return nil, fmt.Errorf("open volume root: %w", err)
	}

	if err := verifyDirectory(h); err != nil {
		_ = windows.CloseHandle(h)
		return nil, err
	}

	root := &Root{handle: h, volume: volume}

	if rel == "." {
		return root, nil
	}

	parts := strings.FieldsFunc(rel, func(r rune) bool {
		return r == '\\' || r == '/'
	})

	for i, part := range parts {
		if part == "" || part == "." || part == ".." {
			_ = root.Close()
			return nil, fmt.Errorf("invalid path component %q", part)
		}

		access := uint32(windows.FILE_LIST_DIRECTORY |
			windows.FILE_TRAVERSE |
			windows.FILE_READ_ATTRIBUTES |
			windows.SYNCHRONIZE)
		if createChildren && i == len(parts)-1 {
			access |= fileAddFile | fileAddSubdirectory
		}
		child, err := ntOpen(
			root.handle,
			part,
			access,
			windows.FILE_DIRECTORY_FILE,
		)
		if err != nil {
			_ = root.Close()
			return nil, err
		}

		if err := verifyDirectory(child); err != nil {
			_ = windows.CloseHandle(child)
			_ = root.Close()
			return nil, err
		}

		_ = windows.CloseHandle(root.handle)
		root.handle = child
	}

	return root, nil
}

func (r *Root) OpenDir(rel string) (*Root, error) {
	return r.openDir(rel, false)
}

// OpenDirForCreate opens a directory with the rights needed to create child
// files and directories inside it.
func (r *Root) OpenDirForCreate(rel string) (*Root, error) {
	return r.openDir(rel, true)
}

func (r *Root) openDir(rel string, createChildren bool) (*Root, error) {
	if r == nil || r.handle == 0 {
		return nil, fmt.Errorf("root is closed")
	}

	parts := strings.FieldsFunc(rel, func(c rune) bool {
		return c == '\\' || c == '/'
	})
	if len(parts) == 0 {
		return nil, fmt.Errorf("empty relative path")
	}

	parent := r.handle
	var owned windows.Handle

	for i, part := range parts {
		if part == "" || part == "." || part == ".." {
			if owned != 0 {
				_ = windows.CloseHandle(owned)
			}
			return nil, fmt.Errorf("invalid path component %q", part)
		}

		access := uint32(windows.FILE_LIST_DIRECTORY |
			windows.FILE_TRAVERSE |
			windows.FILE_READ_ATTRIBUTES |
			windows.SYNCHRONIZE)
		if createChildren && i == len(parts)-1 {
			access |= fileAddFile | fileAddSubdirectory
		}
		child, err := ntOpen(
			parent,
			part,
			access,
			windows.FILE_DIRECTORY_FILE,
		)
		if err != nil {
			if owned != 0 {
				_ = windows.CloseHandle(owned)
			}
			return nil, err
		}

		if err := verifyDirectory(child); err != nil {
			_ = windows.CloseHandle(child)
			if owned != 0 {
				_ = windows.CloseHandle(owned)
			}
			return nil, err
		}

		if owned != 0 {
			_ = windows.CloseHandle(owned)
		}
		owned = child
		parent = child
	}

	return &Root{handle: owned, volume: r.volume}, nil
}

func (r *Root) Close() error {
	if r == nil || r.handle == 0 {
		return nil
	}

	h := r.handle
	r.handle = 0
	return windows.CloseHandle(h)
}

// SetMtimeAt changes a non-reparse file or directory relative to this root.
func (r *Root) SetMtimeAt(rel string, mtime time.Time) error {
	if r == nil || r.handle == 0 {
		return fmt.Errorf("root is closed")
	}
	parts, err := splitRelativeFilePath(rel)
	if err != nil {
		return err
	}
	parent := r.handle
	var owned *Root
	if len(parts) > 1 {
		parentPath := strings.Join(parts[:len(parts)-1], `\`)
		owned, err = r.OpenDir(parentPath)
		if err != nil {
			return err
		}
		defer owned.Close()
		parent = owned.handle
	}
	return SetMtimeAt(parent, parts[len(parts)-1], mtime)
}

// Readlink reads a symbolic-link reparse point relative to this root.
func (r *Root) Readlink(rel string) (string, error) {
	if r == nil || r.handle == 0 {
		return "", fmt.Errorf("root is closed")
	}
	parts, err := splitRelativeFilePath(rel)
	if err != nil {
		return "", err
	}
	parent := r.handle
	var owned *Root
	if len(parts) > 1 {
		parentPath := strings.Join(parts[:len(parts)-1], `\`)
		owned, err = r.OpenDir(parentPath)
		if err != nil {
			return "", err
		}
		defer owned.Close()
		parent = owned.handle
	}
	return ReadlinkAt(parent, parts[len(parts)-1])
}

// SameFile reports whether r refers to the same filesystem object as f.
// It compares the volume serial and 64-bit file ID obtained from the handles.
func (r *Root) SameFile(f *os.File) (bool, error) {
	if r == nil || r.handle == 0 || f == nil {
		return false, fmt.Errorf("invalid handle for identity comparison")
	}
	var rootInfo, fileInfo windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(r.handle, &rootInfo); err != nil {
		return false, fmt.Errorf("query retained root identity: %w", err)
	}
	if err := windows.GetFileInformationByHandle(windows.Handle(f.Fd()), &fileInfo); err != nil {
		return false, fmt.Errorf("query os.Root identity: %w", err)
	}
	runtime.KeepAlive(f)
	return rootInfo.VolumeSerialNumber == fileInfo.VolumeSerialNumber &&
		rootInfo.FileIndexHigh == fileInfo.FileIndexHigh &&
		rootInfo.FileIndexLow == fileInfo.FileIndexLow, nil
}

// Symlink creates a symbolic link relative to this retained root. Parent
// directories are opened with the specific add-file/add-subdirectory rights
// needed by NtCreateFile; intermediate components remain traversal-only.
func (r *Root) Symlink(rel, target string, isDir bool) error {
	if r == nil || r.handle == 0 {
		return fmt.Errorf("root is closed")
	}
	parts, err := splitRelativeFilePath(rel)
	if err != nil {
		return err
	}
	parent := r.handle
	var owned *Root
	if len(parts) > 1 {
		parentPath := strings.Join(parts[:len(parts)-1], `\`)
		owned, err = r.OpenDirForCreate(parentPath)
		if err != nil {
			return err
		}
		defer owned.Close()
		parent = owned.handle
	}
	return symlinkAtWithVolume(parent, target, parts[len(parts)-1], isDir, r.volume)
}
