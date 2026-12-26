//go:build windows

package windowsprobe

import (
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func openTestRoot(t *testing.T) (*Root, string) {
	t.Helper()

	dir := t.TempDir()

	root, err := OpenRoot(dir)
	if err != nil {
		t.Fatalf("OpenRoot: %v", err)
	}

	t.Cleanup(func() {
		_ = root.Close()
	})

	return root, dir
}

func readHandle(t *testing.T, h windows.Handle) string {
	t.Helper()

	f := os.NewFile(uintptr(h), "chronosbox-test")
	if f == nil {
		t.Fatal("os.NewFile returned nil")
	}
	defer f.Close()

	data, err := io.ReadAll(f)
	if err != nil {
		t.Fatalf("read handle: %v", err)
	}

	return string(data)
}

func TestOpenFileRelativeToRoot(t *testing.T) {
	root, dir := openTestRoot(t)

	if err := os.Mkdir(filepath.Join(dir, "nested"), 0700); err != nil {
		t.Fatal(err)
	}

	want := "chronosbox-open-file-test"

	if err := os.WriteFile(
		filepath.Join(dir, "nested", "sample.txt"),
		[]byte(want),
		0600,
	); err != nil {
		t.Fatal(err)
	}

	h, err := root.OpenFile(`nested\sample.txt`, windows.GENERIC_READ)
	if err != nil {
		t.Fatalf("OpenFile: %v", err)
	}

	got := readHandle(t, h)

	if got != want {
		t.Fatalf("content mismatch: got %q, want %q", got, want)
	}
}

func TestSetMtimeThroughHandle(t *testing.T) {
	root, dir := openTestRoot(t)

	path := filepath.Join(dir, "mtime.txt")

	if err := os.WriteFile(path, []byte("mtime test"), 0600); err != nil {
		t.Fatal(err)
	}

	want := time.Date(
		2020, time.January, 2,
		3, 4, 6, 0,
		time.UTC,
	)

	if err := root.SetMtime("mtime.txt", want); err != nil {
		t.Fatalf("SetMtime: %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}

	if delta := info.ModTime().Sub(want); delta < -time.Second || delta > time.Second {
		t.Fatalf("mtime mismatch: got %v, want approximately %v", info.ModTime(), want)
	}
}

func TestDeleteByHandlePreservesReplacement(t *testing.T) {
	root, dir := openTestRoot(t)

	original := filepath.Join(dir, "target.txt")
	moved := filepath.Join(dir, "original-moved.txt")

	if err := os.WriteFile(original, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}

	h, err := root.OpenFile("target.txt", accessDelete)
	if err != nil {
		t.Fatalf("OpenFile: %v", err)
	}

	if err := os.Rename(original, moved); err != nil {
		_ = windows.CloseHandle(h)
		t.Fatalf("rename original: %v", err)
	}

	if err := os.WriteFile(original, []byte("replacement"), 0600); err != nil {
		_ = windows.CloseHandle(h)
		t.Fatalf("create replacement: %v", err)
	}

	if err := deleteByHandle(h); err != nil {
		_ = windows.CloseHandle(h)
		t.Fatalf("deleteByHandle: %v", err)
	}

	if err := windows.CloseHandle(h); err != nil {
		t.Fatalf("CloseHandle: %v", err)
	}

	got, err := os.ReadFile(original)
	if err != nil {
		t.Fatalf("read replacement: %v", err)
	}

	if string(got) != "replacement" {
		t.Fatalf("replacement was modified: got %q", got)
	}

	if _, err := os.Stat(moved); !os.IsNotExist(err) {
		t.Fatalf("original moved file should be deleted; stat error: %v", err)
	}
}

func TestRenameFilePreservesContent(t *testing.T) {
	root, dir := openTestRoot(t)

	oldPath := filepath.Join(dir, "old.txt")
	newPath := filepath.Join(dir, "new.txt")

	want := "rename-by-handle-content"

	if err := os.WriteFile(oldPath, []byte(want), 0600); err != nil {
		t.Fatal(err)
	}

	if err := root.RenameFile("old.txt", "new.txt"); err != nil {
		t.Fatalf("RenameFile: %v", err)
	}

	if _, err := os.Stat(oldPath); !os.IsNotExist(err) {
		t.Fatalf("old path should not exist; stat error: %v", err)
	}

	got, err := os.ReadFile(newPath)
	if err != nil {
		t.Fatalf("read renamed file: %v", err)
	}

	if string(got) != want {
		t.Fatalf("content mismatch: got %q, want %q", got, want)
	}
}

func TestRenameFileRefusesExistingDestination(t *testing.T) {
	root, dir := openTestRoot(t)

	oldPath := filepath.Join(dir, "old.txt")
	newPath := filepath.Join(dir, "new.txt")

	if err := os.WriteFile(oldPath, []byte("source"), 0600); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(newPath, []byte("destination"), 0600); err != nil {
		t.Fatal(err)
	}

	if err := root.RenameFile("old.txt", "new.txt"); err == nil {
		t.Fatal("RenameFile unexpectedly replaced an existing destination")
	}

	source, err := os.ReadFile(oldPath)
	if err != nil {
		t.Fatalf("source disappeared: %v", err)
	}

	if string(source) != "source" {
		t.Fatalf("source changed: %q", source)
	}

	destination, err := os.ReadFile(newPath)
	if err != nil {
		t.Fatalf("destination disappeared: %v", err)
	}

	if string(destination) != "destination" {
		t.Fatalf("destination changed: %q", destination)
	}
}

func TestRemoveFile(t *testing.T) {
	root, dir := openTestRoot(t)

	path := filepath.Join(dir, "remove.txt")

	if err := os.WriteFile(path, []byte("remove me"), 0600); err != nil {
		t.Fatal(err)
	}

	if err := root.RemoveFile("remove.txt"); err != nil {
		t.Fatalf("RemoveFile: %v", err)
	}

	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("file should have been removed; stat error: %v", err)
	}
}

func TestFileOperationsRejectInvalidPaths(t *testing.T) {
	root, _ := openTestRoot(t)

	invalid := []string{
		"",
		`..\outside.txt`,
		`nested\..\outside.txt`,
		`\absolute.txt`,
		`C:\outside.txt`,
		`nested\\file.txt`,
		`nested\.\file.txt`,
	}

	for _, path := range invalid {
		t.Run(path, func(t *testing.T) {
			if _, err := root.OpenFile(path, windows.GENERIC_READ); err == nil {
				t.Errorf("OpenFile accepted invalid path %q", path)
			}

			if err := root.RemoveFile(path); err == nil {
				t.Errorf("RemoveFile accepted invalid path %q", path)
			}

			if err := root.RenameFile(path, "destination.txt"); err == nil {
				t.Errorf("RenameFile accepted invalid source path %q", path)
			}
		})
	}
}

func TestSetMtimeAtDirectoryHandle(t *testing.T) {
	root, dir := openTestRoot(t)
	childPath := filepath.Join(dir, "directory")
	if err := os.Mkdir(childPath, 0700); err != nil {
		t.Fatal(err)
	}
	want := time.Date(2021, time.February, 3, 4, 5, 6, 0, time.UTC)
	if err := SetMtimeAt(root.handle, "directory", want); err != nil {
		t.Fatalf("SetMtimeAt directory: %v", err)
	}
	info, err := os.Stat(childPath)
	if err != nil {
		t.Fatal(err)
	}
	if delta := info.ModTime().Sub(want); delta < -time.Second || delta > time.Second {
		t.Fatalf("directory mtime mismatch: got %v, want approximately %v", info.ModTime(), want)
	}
}

func TestReadlinkAtDoesNotFollowFinalComponent(t *testing.T) {
	root, dir := openTestRoot(t)
	linkPath := filepath.Join(dir, "link")
	if err := os.Symlink(`relative-target`, linkPath); err != nil {
		t.Skipf("symbolic links unavailable: %v", err)
	}
	got, err := ReadlinkAt(root.handle, "link")
	if err != nil {
		t.Fatalf("ReadlinkAt: %v", err)
	}
	if got != `relative-target` {
		t.Fatalf("ReadlinkAt = %q, want %q", got, `relative-target`)
	}
}

func TestSymlinkAtCreatesRelativeLink(t *testing.T) {
	dir := t.TempDir()
	root, err := OpenRootForCreate(dir)
	if err != nil {
		t.Fatalf("OpenRootForCreate: %v", err)
	}
	defer root.Close()
	if err := SymlinkAt(root.handle, `target-file`, "created-link", false); err != nil {
		t.Skipf("symbolic link creation unavailable: %v", err)
	}
	info, err := os.Lstat(filepath.Join(dir, "created-link"))
	if err != nil {
		t.Fatalf("Lstat created link: %v", err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("created object is not a symlink: mode %v", info.Mode())
	}
	got, err := os.Readlink(filepath.Join(dir, "created-link"))
	if err != nil {
		t.Fatalf("Readlink created link: %v", err)
	}
	if got != `target-file` {
		t.Fatalf("created link target = %q, want %q", got, `target-file`)
	}
}

func TestRootSymlinkUsesNestedRetainedParent(t *testing.T) {
	root, dir := openTestRoot(t)
	if err := os.Mkdir(filepath.Join(dir, "nested"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := root.Symlink(`../target`, `nested/link`, false); err != nil {
		t.Skipf("symbolic link creation unavailable: %v", err)
	}
	got, err := os.Readlink(filepath.Join(dir, "nested", "link"))
	if err != nil {
		t.Fatalf("Readlink nested link: %v", err)
	}
	if got != `../target` {
		t.Fatalf("nested link target = %q, want %q", got, `../target`)
	}
}

func TestRootSameFile(t *testing.T) {
	root, dir := openTestRoot(t)
	f, err := os.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	same, err := root.SameFile(f)
	if err != nil {
		t.Fatalf("SameFile: %v", err)
	}
	if !same {
		t.Fatal("SameFile reported different handles for the same directory")
	}
}

func TestSetMtimeAtRegularFile(t *testing.T) {
	root, dir := openTestRoot(t)
	path := filepath.Join(dir, "mtime-at.txt")
	if err := os.WriteFile(path, []byte("mtime"), 0600); err != nil {
		t.Fatal(err)
	}
	want := time.Date(2023, time.April, 5, 6, 7, 8, 0, time.UTC)
	if err := SetMtimeAt(root.handle, "mtime-at.txt", want); err != nil {
		t.Fatalf("SetMtimeAt file: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if delta := info.ModTime().Sub(want); delta < -time.Second || delta > time.Second {
		t.Fatalf("file mtime mismatch: got %v, want approximately %v", info.ModTime(), want)
	}
}

func TestSymlinkAtCreatesDirectoryLink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, `target-directory`)
	if err := os.Mkdir(target, 0700); err != nil {
		t.Fatalf("create target directory: %v", err)
	}
	root, err := OpenRootForCreate(dir)
	if err != nil {
		t.Fatalf("OpenRootForCreate: %v", err)
	}
	defer root.Close()
	if err := SymlinkAt(root.handle, `target-directory`, "directory-link", true); err != nil {
		t.Skipf("directory symbolic link creation unavailable: %v", err)
	}
	info, err := os.Lstat(filepath.Join(dir, "directory-link"))
	if err != nil {
		t.Fatalf("Lstat directory link: %v", err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("created object is not a symbolic link: mode %v", info.Mode())
	}
	// On Windows, Go intentionally reports ModeSymlink without ModeDir for
	// directory symlinks. Verify directory-link behavior by following it.
	followed, err := os.Stat(filepath.Join(dir, "directory-link"))
	if err != nil {
		t.Fatalf("stat directory symlink target: %v", err)
	}
	if !followed.IsDir() {
		t.Fatalf("directory symlink does not resolve to a directory: mode %v", followed.Mode())
	}
	got, err := os.Readlink(filepath.Join(dir, "directory-link"))
	if err != nil {
		t.Fatalf("Readlink directory link: %v", err)
	}
	if got != `target-directory` {
		t.Fatalf("directory link target = %q, want %q", got, `target-directory`)
	}
}

func TestRootSymlinkPreservesDriveRootRelativeTarget(t *testing.T) {
	dir := t.TempDir()
	root, err := OpenRootForCreate(dir)
	if err != nil {
		t.Fatalf("OpenRootForCreate: %v", err)
	}
	defer root.Close()
	if err := root.Symlink(`\rooted-target`, "rooted-link", false); err != nil {
		t.Skipf("root-relative symbolic link creation unavailable: %v", err)
	}
	got, err := os.Readlink(filepath.Join(dir, "rooted-link"))
	if err != nil {
		t.Fatalf("Readlink rooted link: %v", err)
	}
	if got != `\rooted-target` {
		t.Fatalf("root-relative link target = %q, want %q", got, `\rooted-target`)
	}
}
