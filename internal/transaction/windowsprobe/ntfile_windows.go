//go:build windows

package windowsprobe

import (
	"encoding/binary"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	accessDelete          = 0x00010000
	accessReadAttributes  = 0x00000080
	accessWriteAttributes = 0x00000100
	accessSynchronize     = 0x00100000

	fileNonDirectory = 0x00000040

	fileRenameInformation      = 10
	fileDispositionInformation = 13
)

type dispositionInfo struct {
	DeleteFile uint8
}

func splitRelativeFilePath(rel string) ([]string, error) {
	if rel == "" ||
		strings.HasPrefix(rel, `\`) ||
		strings.HasPrefix(rel, `/`) ||
		strings.Contains(rel, ":") {
		return nil, fmt.Errorf("invalid relative path %q", rel)
	}

	normalized := strings.ReplaceAll(rel, "/", `\`)
	parts := strings.Split(normalized, `\`)

	for _, part := range parts {
		if part == "" || part == "." || part == ".." {
			return nil, fmt.Errorf("invalid path component %q", part)
		}
	}

	return parts, nil
}

func openRelativeFile(
	parent windows.Handle,
	name string,
	access uint32,
) (windows.Handle, error) {
	if parent == 0 {
		return 0, fmt.Errorf("invalid parent directory handle")
	}

	if name == "" ||
		name == "." ||
		name == ".." ||
		strings.ContainsAny(name, `\/:`) {
		return 0, fmt.Errorf("invalid file name %q", name)
	}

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
		access|accessSynchronize|accessReadAttributes,
		&oa,
		&iosb,
		nil,
		windows.FILE_ATTRIBUTE_NORMAL,
		windows.FILE_SHARE_READ|
			windows.FILE_SHARE_WRITE|
			windows.FILE_SHARE_DELETE,
		windows.FILE_OPEN,
		fileNonDirectory|fileOpenReparsePoint|fileSynchronous,
		0,
		0,
	)
	runtime.KeepAlive(u)

	if err != nil {
		return 0, fmt.Errorf("open file %q: %w", name, err)
	}

	if err := verifyRegularFile(handle); err != nil {
		_ = windows.CloseHandle(handle)
		return 0, err
	}

	return handle, nil
}

// ntOpenReparseLeaf opens exactly one final path component without asking
// the Object Manager to reject the final reparse point. The parent is already
// a retained directory handle, so there are no intermediate components to
// traverse through a reparse point.
func ntOpenReparseLeaf(parent windows.Handle, name string, access uint32) (windows.Handle, error) {
	if parent == 0 {
		return 0, fmt.Errorf("invalid parent directory handle")
	}
	if err := validateLeafName(name); err != nil {
		return 0, err
	}
	u, err := windows.NewNTUnicodeString(name)
	if err != nil {
		return 0, err
	}
	oa := windows.OBJECT_ATTRIBUTES{
		Length:        uint32(unsafe.Sizeof(windows.OBJECT_ATTRIBUTES{})),
		RootDirectory: parent,
		ObjectName:    u,
		Attributes:    objCaseInsensitive,
	}
	var handle windows.Handle
	var iosb windows.IO_STATUS_BLOCK
	err = windows.NtCreateFile(
		&handle,
		access|accessSynchronize|accessReadAttributes,
		&oa,
		&iosb,
		nil,
		windows.FILE_ATTRIBUTE_NORMAL,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		windows.FILE_OPEN,
		fileOpenReparsePoint|fileSynchronous,
		0,
		0,
	)
	runtime.KeepAlive(u)
	if err != nil {
		return 0, fmt.Errorf("open reparse-point leaf %q: %w", name, err)
	}
	return handle, nil
}

func verifyRegularFile(h windows.Handle) error {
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

	if info.Attributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0 {
		return fmt.Errorf("directory rejected where regular file expected")
	}

	return nil
}

// OpenFile opens a regular file relative to the retained root handle.
// The caller must close the returned handle.
func (r *Root) OpenFile(rel string, access uint32) (windows.Handle, error) {
	if r == nil || r.handle == 0 {
		return 0, fmt.Errorf("root is closed")
	}

	parts, err := splitRelativeFilePath(rel)
	if err != nil {
		return 0, err
	}

	parent := r.handle
	var owned *Root

	if len(parts) > 1 {
		parentPath := strings.Join(parts[:len(parts)-1], `\`)

		owned, err = r.OpenDir(parentPath)
		if err != nil {
			return 0, err
		}
		defer owned.Close()

		parent = owned.handle
	}

	return openRelativeFile(parent, parts[len(parts)-1], access)
}

func setMtimeHandle(h windows.Handle, mtime time.Time) error {
	ft := windows.NsecToFiletime(mtime.UnixNano())

	if err := windows.SetFileTime(h, nil, nil, &ft); err != nil {
		return fmt.Errorf("SetFileTime: %w", err)
	}

	return nil
}

// SetMtime changes the modification time through an opened file handle.
func (r *Root) SetMtime(rel string, mtime time.Time) error {
	h, err := r.OpenFile(rel, accessWriteAttributes)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)

	return setMtimeHandle(h, mtime)
}

func deleteByHandle(h windows.Handle) error {
	if h == 0 {
		return fmt.Errorf("invalid file handle")
	}

	info := dispositionInfo{DeleteFile: 1}
	var iosb windows.IO_STATUS_BLOCK

	err := windows.NtSetInformationFile(
		h,
		&iosb,
		(*byte)(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
		fileDispositionInformation,
	)
	runtime.KeepAlive(&info)

	if err != nil {
		return fmt.Errorf("delete by handle: %w", err)
	}

	return nil
}

// RemoveFile deletes a regular file using its opened handle.
func (r *Root) RemoveFile(rel string) error {
	h, err := r.OpenFile(rel, accessDelete)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)

	return deleteByHandle(h)
}

func renameByHandle(
	source windows.Handle,
	destinationParent windows.Handle,
	destinationName string,
) error {
	if source == 0 || destinationParent == 0 {
		return fmt.Errorf("invalid rename handle")
	}

	if destinationName == "" ||
		strings.ContainsAny(destinationName, `\/:`) ||
		destinationName == "." ||
		destinationName == ".." {
		return fmt.Errorf("invalid destination name %q", destinationName)
	}

	units := utf16.Encode([]rune(destinationName))
	if len(units) == 0 || len(units) > 32760 {
		return fmt.Errorf("invalid destination name length")
	}

	ptrSize := int(unsafe.Sizeof(uintptr(0)))
	rootOffset := (1 + ptrSize - 1) &^ (ptrSize - 1)
	lengthOffset := rootOffset + ptrSize
	nameOffset := lengthOffset + 4

	buf := make([]byte, nameOffset+len(units)*2)

	// ReplaceIfExists = FALSE.
	buf[0] = 0

	if ptrSize == 8 {
		binary.LittleEndian.PutUint64(
			buf[rootOffset:],
			uint64(destinationParent),
		)
	} else {
		binary.LittleEndian.PutUint32(
			buf[rootOffset:],
			uint32(destinationParent),
		)
	}

	binary.LittleEndian.PutUint32(
		buf[lengthOffset:],
		uint32(len(units)*2),
	)

	for i, unit := range units {
		binary.LittleEndian.PutUint16(
			buf[nameOffset+i*2:],
			unit,
		)
	}

	var iosb windows.IO_STATUS_BLOCK

	err := windows.NtSetInformationFile(
		source,
		&iosb,
		&buf[0],
		uint32(len(buf)),
		fileRenameInformation,
	)
	runtime.KeepAlive(buf)

	if err != nil {
		return fmt.Errorf("rename by handle: %w", err)
	}

	return nil
}

// RenameFile renames a regular file relative to retained directory handles.
// It refuses to replace an existing destination.
func (r *Root) RenameFile(oldRel, newRel string) error {
	if r == nil || r.handle == 0 {
		return fmt.Errorf("root is closed")
	}

	if _, err := splitRelativeFilePath(oldRel); err != nil {
		return err
	}

	newParts, err := splitRelativeFilePath(newRel)
	if err != nil {
		return err
	}

	source, err := r.OpenFile(oldRel, accessDelete)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(source)

	var destinationParent windows.Handle
	var owned *Root

	if len(newParts) == 1 {
		destinationParent = r.handle
	} else {
		parentPath := strings.Join(newParts[:len(newParts)-1], `\`)

		owned, err = r.OpenDir(parentPath)
		if err != nil {
			return err
		}
		defer owned.Close()

		destinationParent = owned.handle
	}

	return renameByHandle(
		source,
		destinationParent,
		newParts[len(newParts)-1],
	)
}

// SetMtimeAt changes the modification time of a non-reparse file or directory
// relative to an already-open directory handle. Unlike os.File handles opened
// for ordinary reads, this handle explicitly requests FILE_WRITE_ATTRIBUTES.
func SetMtimeAt(parent windows.Handle, name string, mtime time.Time) error {
	if parent == 0 {
		return fmt.Errorf("invalid parent directory handle")
	}
	if err := validateLeafName(name); err != nil {
		return err
	}
	h, err := ntOpen(parent, name, accessWriteAttributes|accessReadAttributes|accessSynchronize, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)

	var info attributeTagInfo
	if err := windows.GetFileInformationByHandleEx(
		h,
		windows.FileAttributeTagInfo,
		(*byte)(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	); err != nil {
		return fmt.Errorf("query target attributes: %w", err)
	}
	if info.Attributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return fmt.Errorf("refusing to change time of reparse point")
	}
	return setMtimeHandle(h, mtime)
}

const (
	fsctlSetReparsePoint = 0x000900A4
	fsctlGetReparsePoint = 0x000900A8
	iOReparseTagSymlink  = 0xA000000C
	fileCreate           = 2
	symlinkFlagRelative  = 1
)

func validateLeafName(name string) error {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `\/:`) {
		return fmt.Errorf("invalid file name %q", name)
	}
	return nil
}

func ntSymlinkSubstituteName(target, volume string) (string, bool, error) {
	if target == "" || strings.IndexByte(target, 0) >= 0 {
		return "", false, fmt.Errorf("invalid symbolic link target")
	}
	target = strings.ReplaceAll(target, "/", `\`)
	if !filepath.IsAbs(target) {
		if strings.Contains(target, ":") {
			return "", false, fmt.Errorf("drive-relative symbolic link targets are not supported: %q", target)
		}
		if strings.HasPrefix(target, `\`) {
			if volume == "" || strings.HasPrefix(volume, `\`) {
				return "", false, fmt.Errorf("root-relative symbolic link target requires a local drive root: %q", target)
			}
			return `\??\` + volume + target, false, nil
		}
		return target, true, nil
	}
	if strings.HasPrefix(target, `\\?\UNC\`) {
		return `\??\UNC\` + strings.TrimPrefix(target, `\\?\UNC\`), false, nil
	}
	if strings.HasPrefix(target, `\\?\`) {
		return `\??\` + strings.TrimPrefix(target, `\\?\`), false, nil
	}
	if strings.HasPrefix(target, `\\`) {
		return `\??\UNC\` + strings.TrimLeft(target, `\`), false, nil
	}
	if len(target) >= 3 && target[1] == ':' && target[2] == '\\' {
		return `\??\` + target, false, nil
	}
	return "", false, fmt.Errorf("unsupported absolute symbolic link target %q", target)
}

func createReparsePoint(parent windows.Handle, name string, isDir bool) (windows.Handle, error) {
	if parent == 0 {
		return 0, fmt.Errorf("invalid parent directory handle")
	}
	if err := validateLeafName(name); err != nil {
		return 0, err
	}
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
	options := uint32(fileOpenReparsePoint | fileSynchronous)
	attributes := uint32(windows.FILE_ATTRIBUTE_NORMAL)
	if isDir {
		options |= windows.FILE_DIRECTORY_FILE
		attributes = windows.FILE_ATTRIBUTE_DIRECTORY
	} else {
		options |= fileNonDirectory
	}
	var handle windows.Handle
	var iosb windows.IO_STATUS_BLOCK
	err = windows.NtCreateFile(
		&handle,
		windows.GENERIC_WRITE|accessDelete|accessReadAttributes|accessSynchronize,
		&oa,
		&iosb,
		nil,
		attributes,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		fileCreate,
		options,
		0,
		0,
	)
	runtime.KeepAlive(u)
	if err != nil {
		return 0, fmt.Errorf("create symbolic link %q: %w", name, err)
	}
	return handle, nil
}

// SymlinkAt creates a symbolic-link reparse point relative to parent. The
// parent handle is retained by the caller; the final component is never
// resolved through a path-based lookup.
func SymlinkAt(parent windows.Handle, target, name string, isDir bool) error {
	return symlinkAtWithVolume(parent, target, name, isDir, "")
}

func symlinkAtWithVolume(parent windows.Handle, target, name string, isDir bool, volume string) error {
	substitute, relative, err := ntSymlinkSubstituteName(target, volume)
	if err != nil {
		return err
	}
	subUnits := utf16.Encode([]rune(substitute))
	printUnits := utf16.Encode([]rune(target))
	if len(subUnits) == 0 || len(subUnits) > 32760 || len(printUnits) > 32760 {
		return fmt.Errorf("symbolic link target is too long")
	}

	const pathBufferOffset = 20
	pathBytes := (len(subUnits) + len(printUnits)) * 2
	if pathBufferOffset+pathBytes > 16*1024 || 12+pathBytes > 0xFFFF {
		return fmt.Errorf("symbolic link target exceeds the Windows reparse-point limit")
	}
	buf := make([]byte, pathBufferOffset+pathBytes)
	binary.LittleEndian.PutUint32(buf[0:4], iOReparseTagSymlink)
	binary.LittleEndian.PutUint16(buf[4:6], uint16(12+pathBytes))
	binary.LittleEndian.PutUint16(buf[8:10], 0)
	binary.LittleEndian.PutUint16(buf[10:12], uint16(len(subUnits)*2))
	binary.LittleEndian.PutUint16(buf[12:14], uint16(len(subUnits)*2))
	binary.LittleEndian.PutUint16(buf[14:16], uint16(len(printUnits)*2))
	flags := uint32(0)
	if relative {
		flags = symlinkFlagRelative
	}
	binary.LittleEndian.PutUint32(buf[16:20], flags)
	for i, unit := range append(subUnits, printUnits...) {
		binary.LittleEndian.PutUint16(buf[pathBufferOffset+i*2:], unit)
	}

	h, err := createReparsePoint(parent, name, isDir)
	if err != nil {
		return err
	}
	var returned uint32
	err = windows.DeviceIoControl(
		h,
		fsctlSetReparsePoint,
		&buf[0],
		uint32(len(buf)),
		nil,
		0,
		&returned,
		nil,
	)
	runtime.KeepAlive(buf)
	if err != nil {
		cleanupErr := deleteByHandle(h)
		closeErr := windows.CloseHandle(h)
		if cleanupErr != nil || closeErr != nil {
			return fmt.Errorf("set symbolic link reparse data: %w (cleanup delete: %v; close: %v)", err, cleanupErr, closeErr)
		}
		return fmt.Errorf("set symbolic link reparse data: %w", err)
	}
	return windows.CloseHandle(h)
}

// ReadlinkAt reads a symbolic-link reparse point relative to parent without
// following it. The print name preserves the original target spelling.
func ReadlinkAt(parent windows.Handle, name string) (string, error) {
	if parent == 0 {
		return "", fmt.Errorf("invalid parent directory handle")
	}
	if err := validateLeafName(name); err != nil {
		return "", err
	}
	h, err := ntOpenReparseLeaf(parent, name, windows.GENERIC_READ)
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(h)

	var info attributeTagInfo
	if err := windows.GetFileInformationByHandleEx(
		h,
		windows.FileAttributeTagInfo,
		(*byte)(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	); err != nil {
		return "", fmt.Errorf("query symbolic link attributes: %w", err)
	}
	if info.Attributes&windows.FILE_ATTRIBUTE_REPARSE_POINT == 0 || info.ReparseTag != iOReparseTagSymlink {
		return "", fmt.Errorf("target is not a symbolic link")
	}

	buf := make([]byte, 16*1024)
	var returned uint32
	if err := windows.DeviceIoControl(
		h,
		fsctlGetReparsePoint,
		nil,
		0,
		&buf[0],
		uint32(len(buf)),
		&returned,
		nil,
	); err != nil {
		return "", fmt.Errorf("get symbolic link reparse data: %w", err)
	}
	runtime.KeepAlive(buf)
	if returned < 20 || binary.LittleEndian.Uint32(buf[:4]) != iOReparseTagSymlink {
		return "", fmt.Errorf("invalid symbolic link reparse data")
	}
	dataLength := int(binary.LittleEndian.Uint16(buf[4:6]))
	if dataLength < 12 || 8+dataLength > int(returned) {
		return "", fmt.Errorf("invalid symbolic link reparse data length")
	}
	subOffset := int(binary.LittleEndian.Uint16(buf[8:10]))
	subLength := int(binary.LittleEndian.Uint16(buf[10:12]))
	printOffset := int(binary.LittleEndian.Uint16(buf[12:14]))
	printLength := int(binary.LittleEndian.Uint16(buf[14:16]))
	pathStart := 20
	pathEnd := 8 + dataLength
	decode := func(offset, length int) (string, error) {
		start, end := pathStart+offset, pathStart+offset+length
		if offset < 0 || length < 0 || offset%2 != 0 || length%2 != 0 || start < pathStart || end > pathEnd {
			return "", fmt.Errorf("invalid symbolic link name offsets")
		}
		units := make([]uint16, length/2)
		for i := range units {
			units[i] = binary.LittleEndian.Uint16(buf[start+i*2:])
		}
		return string(utf16.Decode(units)), nil
	}
	if printLength != 0 {
		return decode(printOffset, printLength)
	}
	target, err := decode(subOffset, subLength)
	if err != nil {
		return "", err
	}
	if strings.HasPrefix(target, `\??\UNC\`) {
		return `\\` + strings.TrimPrefix(target, `\??\UNC\`), nil
	}
	if strings.HasPrefix(target, `\??\`) {
		return strings.TrimPrefix(target, `\??\`), nil
	}
	return target, nil
}
