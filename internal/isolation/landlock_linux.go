//go:build linux

package isolation

import (
	"fmt"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"
)

const (
	landlockCreateRuleset = 444
	landlockAddRule       = 445
	landlockRestrictSelf  = 446
	landlockCreateVersion = 1
	landlockPathBeneath   = 1
	landlockRestrictTSync = 1
	prSetNoNewPrivs       = 38

	oPath               = 0x200000
	resolveNoMagicLinks = 0x02
	resolveNoSymlinks   = 0x04
)

const (
	accessExecute    uint64 = 1 << 0
	accessWriteFile  uint64 = 1 << 1
	accessReadFile   uint64 = 1 << 2
	accessReadDir    uint64 = 1 << 3
	accessRemoveDir  uint64 = 1 << 4
	accessRemoveFile uint64 = 1 << 5
	accessMakeChar   uint64 = 1 << 6
	accessMakeDir    uint64 = 1 << 7
	accessMakeReg    uint64 = 1 << 8
	accessMakeSock   uint64 = 1 << 9
	accessMakeFIFO   uint64 = 1 << 10
	accessMakeBlock  uint64 = 1 << 11
	accessMakeSym    uint64 = 1 << 12
	accessRefer      uint64 = 1 << 13
	accessTruncate   uint64 = 1 << 14
	accessIoctlDev   uint64 = 1 << 15
)

type landlockRulesetAttr struct {
	HandledAccessFS uint64
}

type landlockPathBeneathAttr struct {
	AllowedAccess uint64
	ParentFD      int32
	Reserved      uint32
}

type openHow struct {
	Flags   uint64
	Mode    uint64
	Resolve uint64
}

// LandlockABI returns the Landlock ABI version supported by the running kernel.
func LandlockABI() (int, error) {
	if runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" {
		return 0, fmt.Errorf("Landlock syscall numbers are not validated for %s", runtime.GOARCH)
	}
	version, _, errno := syscall.Syscall(landlockCreateRuleset, 0, 0, landlockCreateVersion)
	if errno != 0 {
		return 0, fmt.Errorf("query Landlock ABI: %w", errno)
	}
	if version == 0 {
		return 0, fmt.Errorf("kernel returned an invalid Landlock ABI version")
	}
	return int(version), nil
}

// RestrictToDirectory applies a Landlock policy that grants all handled
// filesystem rights beneath root and denies those rights everywhere else.
// It synchronizes the restriction across all calling-process threads. It
// permanently restricts the process and must only be used in a dedicated child.
func RestrictToDirectory(root string) error {
	abi, err := LandlockABI()
	if err != nil {
		return err
	}
	if abi < 2 {
		return fmt.Errorf("Landlock ABI %d lacks thread-synchronized restriction; ABI 2 or newer is required", abi)
	}

	root, err = filepath.Abs(root)
	if err != nil {
		return fmt.Errorf("resolve allowed directory: %w", err)
	}
	rootFD, err := openDirectoryWithoutSymlinks(root)
	if err != nil {
		return fmt.Errorf("open allowed directory without following symlinks: %w", err)
	}
	defer syscall.Close(rootFD)

	handled := uint64(accessExecute | accessWriteFile | accessReadFile | accessReadDir |
		accessRemoveDir | accessRemoveFile | accessMakeChar | accessMakeDir |
		accessMakeReg | accessMakeSock | accessMakeFIFO | accessMakeBlock | accessMakeSym)
	if abi >= 2 {
		handled |= accessRefer
	}
	if abi >= 3 {
		handled |= accessTruncate
	}
	if abi >= 5 {
		handled |= accessIoctlDev
	}

	rulesetAttr := landlockRulesetAttr{HandledAccessFS: handled}
	rulesetFD, _, errno := syscall.Syscall(
		landlockCreateRuleset,
		uintptr(unsafe.Pointer(&rulesetAttr)),
		unsafe.Sizeof(rulesetAttr),
		0,
	)
	runtime.KeepAlive(&rulesetAttr)
	if errno != 0 {
		return fmt.Errorf("create Landlock ruleset: %w", errno)
	}
	defer syscall.Close(int(rulesetFD))

	rule := landlockPathBeneathAttr{
		AllowedAccess: handled,
		ParentFD:      int32(rootFD),
	}
	_, _, errno = syscall.Syscall6(
		landlockAddRule,
		rulesetFD,
		landlockPathBeneath,
		uintptr(unsafe.Pointer(&rule)),
		0,
		0,
		0,
	)
	runtime.KeepAlive(&rule)
	if errno != 0 {
		return fmt.Errorf("add Landlock directory rule: %w", errno)
	}

	_, _, errno = syscall.Syscall6(syscall.SYS_PRCTL, prSetNoNewPrivs, 1, 0, 0, 0, 0)
	if errno != 0 {
		return fmt.Errorf("set no_new_privs: %w", errno)
	}
	_, _, errno = syscall.Syscall(landlockRestrictSelf, rulesetFD, landlockRestrictTSync, 0)
	if errno != 0 {
		return fmt.Errorf("enforce thread-synchronized Landlock ruleset: %w", errno)
	}
	return nil
}

func openDirectoryWithoutSymlinks(path string) (int, error) {
	pathBytes, err := syscall.BytePtrFromString(path)
	if err != nil {
		return -1, err
	}
	how := openHow{
		Flags:   uint64(oPath | syscall.O_CLOEXEC | syscall.O_DIRECTORY),
		Resolve: resolveNoMagicLinks | resolveNoSymlinks,
	}
	fd, _, errno := syscall.Syscall6(
		437, // openat2
		^uintptr(99), // AT_FDCWD (-100)
		uintptr(unsafe.Pointer(pathBytes)),
		uintptr(unsafe.Pointer(&how)),
		unsafe.Sizeof(how),
		0,
		0,
	)
	runtime.KeepAlive(pathBytes)
	runtime.KeepAlive(&how)
	if errno != 0 {
		return -1, errno
	}
	return int(fd), nil
}
