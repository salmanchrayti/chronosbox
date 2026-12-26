//go:build linux

package isolation

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

const (
	filesystemRootMount = "/workspace"
	rootMountOptions    = "mode=0755,size=256m"
)

// BuildFilesystemRoot mounts a fresh tmpfs at root, exposes worktree at
// /workspace as the only writable host-backed path, and bind-mounts each
// explicitly approved runtime path read-only. It must only be called from a
// dedicated child already running in a private mount namespace.
//
// EnterFilesystemRoot performs the separate pivot after this mount view is
// complete. Neither function installs Landlock or executes a workload. Callers
// must complete those steps before starting untrusted code. Any setup failure
// is returned without fallback.
func BuildFilesystemRoot(root, worktree string, readonlyPaths []string) error {
	if root == "" || !filepath.IsAbs(root) || worktree == "" || !filepath.IsAbs(worktree) {
		return fmt.Errorf("root and worktree must be non-empty absolute paths")
	}
	if len(readonlyPaths) == 0 {
		return fmt.Errorf("at least one explicit read-only runtime path is required")
	}
	root, err := canonicalExistingPath(root)
	if err != nil {
		return fmt.Errorf("resolve filesystem root: %w", err)
	}
	worktree, err = canonicalExistingPath(worktree)
	if err != nil {
		return fmt.Errorf("resolve worktree: %w", err)
	}
	if pathsOverlap(root, worktree) {
		return fmt.Errorf("filesystem root and worktree must not overlap")
	}
	info, err := os.Lstat(worktree)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("worktree must be an existing real directory")
	}
	rootInfo, err := os.Lstat(root)
	if err != nil || !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("filesystem root must be an existing real directory")
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return fmt.Errorf("inspect filesystem root: %w", err)
	}
	if len(entries) != 0 {
		return fmt.Errorf("filesystem root must be empty before setup")
	}

	approved := make([]string, 0, len(readonlyPaths))
	for _, path := range readonlyPaths {
		if path == "" || !filepath.IsAbs(path) || filepath.Clean(path) != path || path == "/" {
			return fmt.Errorf("invalid read-only runtime path %q", path)
		}
		canonical, err := canonicalExistingPath(path)
		if err != nil {
			return fmt.Errorf("resolve runtime path %q: %w", path, err)
		}
		if canonical == "/" {
			return fmt.Errorf("the host root cannot be exposed")
		}
		if err := validateRuntimeMountTarget(canonical); err != nil {
			return fmt.Errorf("invalid runtime mount target %q: %w", path, err)
		}
		fi, err := os.Lstat(canonical)
		if err != nil || (!fi.IsDir() && !fi.Mode().IsRegular()) {
			return fmt.Errorf("runtime path %q must be a regular file or directory", path)
		}
		if pathsOverlap(canonical, worktree) || pathsOverlap(canonical, root) {
			return fmt.Errorf("runtime path %q overlaps the writable worktree", path)
		}
		for _, prior := range approved {
			if pathsOverlap(prior, canonical) {
				return fmt.Errorf("runtime paths overlap: %q and %q", prior, canonical)
			}
		}
		approved = append(approved, canonical)
	}

	if err := syscall.Mount("", "/", "", syscall.MS_REC|syscall.MS_PRIVATE, ""); err != nil {
		return fmt.Errorf("make mount propagation private: %w", err)
	}
	if err := syscall.Mount("tmpfs", root, "tmpfs", syscall.MS_NOSUID|syscall.MS_NODEV, rootMountOptions); err != nil {
		return fmt.Errorf("mount temporary filesystem root: %w", err)
	}
	mounted := true
	defer func() {
		// A failed, partially built root is never left mounted for reuse.
		if mounted {
			_ = syscall.Unmount(root, syscall.MNT_DETACH)
		}
	}()

	workspaceTarget := filepath.Join(root, strings.TrimPrefix(filesystemRootMount, string(filepath.Separator)))
	if err := os.MkdirAll(workspaceTarget, 0o755); err != nil {
		return fmt.Errorf("create workspace mountpoint: %w", err)
	}
	if err := bindMount(worktree, workspaceTarget, false); err != nil {
		return fmt.Errorf("bind writable worktree: %w", err)
	}

	for _, source := range approved {
		target := filepath.Join(root, strings.TrimPrefix(source, string(filepath.Separator)))
		fi, err := os.Stat(source)
		if err != nil {
			return fmt.Errorf("inspect runtime path %q: %w", source, err)
		}
		if fi.IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return fmt.Errorf("create runtime directory mountpoint %q: %w", source, err)
			}
		} else {
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return fmt.Errorf("create runtime file parent for %q: %w", source, err)
			}
			file, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o444)
			if err != nil {
				return fmt.Errorf("create runtime file mountpoint %q: %w", source, err)
			}
			if err := file.Close(); err != nil {
				return fmt.Errorf("close runtime file mountpoint %q: %w", source, err)
			}
		}
		if err := bindMount(source, target, true); err != nil {
			return fmt.Errorf("bind read-only runtime path %q: %w", source, err)
		}
	}
	mounted = false
	return nil
}

func bindMount(source, target string, readOnly bool) error {
	if err := syscall.Mount(source, target, "", syscall.MS_BIND|syscall.MS_REC, ""); err != nil {
		return err
	}
	if !readOnly {
		return nil
	}
	// Recursive bind remount is required so nested mounts cannot remain
	// writable beneath an otherwise read-only runtime directory.
	if err := syscall.Mount("", target, "", syscall.MS_BIND|syscall.MS_REMOUNT|syscall.MS_RDONLY|syscall.MS_REC|syscall.MS_NOSUID|syscall.MS_NODEV, ""); err != nil {
		_ = syscall.Unmount(target, syscall.MNT_DETACH)
		return err
	}
	return nil
}

func canonicalExistingPath(path string) (string, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	return filepath.Abs(resolved)
}

func validateRuntimeMountTarget(path string) error {
	if pathContainsOrEquals(filesystemRootMount, path) {
		return fmt.Errorf("runtime path collides with the writable workspace mount")
	}
	if pathContainsOrEquals("/.oldroot", path) {
		return fmt.Errorf("runtime path collides with the reserved old-root mountpoint")
	}
	return nil
}

func pathsOverlap(a, b string) bool {
	return pathContainsOrEquals(a, b) || pathContainsOrEquals(b, a)
}

func pathContainsOrEquals(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	return err == nil && (rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)))
}

// EnterFilesystemRoot pivots the calling child into a root prepared by
// BuildFilesystemRoot and detaches the previous host root. It is irreversible
// for the calling process and must run only in a dedicated, private mount
// namespace after every required bind mount has been installed.
func EnterFilesystemRoot(root string) error {
	root, err := canonicalExistingPath(root)
	if err != nil {
		return fmt.Errorf("resolve new filesystem root: %w", err)
	}
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("new filesystem root must be an existing directory")
	}
	putOld := filepath.Join(root, ".oldroot")
	if err := os.Mkdir(putOld, 0700); err != nil {
		return fmt.Errorf("create old-root mountpoint: %w", err)
	}
	rootBytes, err := syscall.BytePtrFromString(root)
	if err != nil {
		return err
	}
	oldBytes, err := syscall.BytePtrFromString(putOld)
	if err != nil {
		return err
	}
	number, err := pivotRootSyscallNumber()
	if err != nil {
		return err
	}
	_, _, errno := syscall.RawSyscall(number, uintptr(unsafe.Pointer(rootBytes)), uintptr(unsafe.Pointer(oldBytes)), 0)
	runtime.KeepAlive(rootBytes)
	runtime.KeepAlive(oldBytes)
	if errno != 0 {
		return fmt.Errorf("pivot into filesystem root: %w", errno)
	}
	if err := os.Chdir("/"); err != nil {
		return fmt.Errorf("change to new filesystem root: %w", err)
	}
	if err := syscall.Unmount("/.oldroot", syscall.MNT_DETACH); err != nil {
		return fmt.Errorf("detach previous host root: %w", err)
	}
	if err := os.Remove("/.oldroot"); err != nil {
		return fmt.Errorf("remove old-root mountpoint: %w", err)
	}
	return nil
}

func pivotRootSyscallNumber() (uintptr, error) {
	switch runtime.GOARCH {
	case "amd64":
		return 155, nil
	case "arm64":
		return 41, nil
	default:
		return 0, fmt.Errorf("pivot_root syscall number is not validated for %s", runtime.GOARCH)
	}
}
