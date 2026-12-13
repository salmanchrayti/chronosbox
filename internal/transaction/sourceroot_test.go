package transaction

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func newSourceRootFixture(t *testing.T) (src *sourceRoot, dir, outside string) {
	t.Helper()
	base := t.TempDir()
	dir, outside = filepath.Join(base, "project"), filepath.Join(base, "outside")
	for _, d := range []string{dir, outside} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	src, err := openSourceRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { src.Close() })
	return src, dir, outside
}

func TestSourceRootRejectsSymlinkedRoot(t *testing.T) {
	base := t.TempDir()
	real := filepath.Join(base, "real")
	if err := os.Mkdir(real, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if _, err := openSourceRoot(link); err == nil {
		t.Fatal("openSourceRoot accepted a symlink as the source root")
	}
}

// A relative symlink that climbs out of the root passes a naive Lstat-per-
// component check on a directory chain but must not be followed by removal.
func TestSourceRootRemoveCannotEscapeViaRelativeSymlink(t *testing.T) {
	src, dir, outside := newSourceRootFixture(t)
	write(t, outside, "victim", "keep")
	if err := os.Symlink("../outside", filepath.Join(dir, "esc")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := src.removeAll("esc/victim"); err == nil {
		t.Fatal("removeAll followed a symlink out of the source root")
	}
	if got, err := os.ReadFile(filepath.Join(outside, "victim")); err != nil || string(got) != "keep" {
		t.Fatalf("outside file affected: %q, %v", got, err)
	}
}

func TestSourceRootRemoveAllDoesNotFollowSymlinkInTree(t *testing.T) {
	src, dir, outside := newSourceRootFixture(t)
	write(t, outside, "victim", "keep")
	if err := os.Mkdir(filepath.Join(dir, "tree"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, dir, "tree/file", "x")
	if err := os.Symlink(outside, filepath.Join(dir, "tree", "link")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := src.removeAll("tree"); err != nil {
		t.Fatalf("removeAll: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(dir, "tree")); !os.IsNotExist(err) {
		t.Fatalf("tree still exists: %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(outside, "victim")); err != nil || string(got) != "keep" {
		t.Fatalf("removal followed a symlink out of the tree: %q, %v", got, err)
	}
}

func TestSourceRootRemoveAllMissingIsNoop(t *testing.T) {
	src, _, _ := newSourceRootFixture(t)
	if err := src.removeAll("nothing/here"); err != nil {
		t.Fatalf("removeAll on a missing path: %v", err)
	}
}

func TestSourceRootCheckParents(t *testing.T) {
	src, dir, outside := newSourceRootFixture(t)
	if ok, err := src.checkParents("a/b/c", false); err != nil || ok {
		t.Fatalf("missing parents without create: ok=%v err=%v", ok, err)
	}
	if ok, err := src.checkParents("a/b/c", true); err != nil || !ok {
		t.Fatalf("create parents: ok=%v err=%v", ok, err)
	}
	if info, err := os.Lstat(filepath.Join(dir, "a", "b")); err != nil || !info.IsDir() {
		t.Fatalf("parents not created: %v", err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "s")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if _, err := src.checkParents("s/x", true); err == nil {
		t.Fatal("symlink parent accepted")
	}
	write(t, dir, "plain", "file")
	if _, err := src.checkParents("plain/x", true); err == nil {
		t.Fatal("non-directory parent accepted")
	}
}

func TestSourceRootRestoreObjectFidelity(t *testing.T) {
	src, dir, _ := newSourceRootFixture(t)
	backup := filepath.Join(t.TempDir(), "b")
	if err := os.MkdirAll(filepath.Join(backup, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	mtime := time.Date(2020, 1, 2, 3, 4, 5, 600, time.UTC)
	file := filepath.Join(backup, "sub", "exec.sh")
	if err := os.WriteFile(file, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(file, 0o751); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(file, mtime, mtime); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("exec.sh", filepath.Join(backup, "sub", "ln")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := os.Chmod(filepath.Join(backup, "sub"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(filepath.Join(backup, "sub"), mtime, mtime); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(backup)
	if err != nil {
		t.Fatal(err)
	}
	if err := src.restoreObject(backup, "restored", info); err != nil {
		t.Fatalf("restoreObject: %v", err)
	}
	got, err := os.Lstat(filepath.Join(dir, "restored", "sub", "exec.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if !got.ModTime().Equal(mtime) {
		t.Errorf("file mtime = %v, want instant %v", got.ModTime(), mtime)
	}
	// Windows exposes a reduced permission model through os.FileMode: chmod
	// does not preserve POSIX owner/group/other bits such as 0751. Validate
	// those bits only on platforms that can represent them.
	if runtime.GOOS != "windows" && got.Mode().Perm() != 0o751 {
		t.Errorf("file mode = %v, want 0751", got.Mode().Perm())
	}
	subInfo, err := os.Lstat(filepath.Join(dir, "restored", "sub"))
	if err != nil {
		t.Fatal(err)
	}
	if !subInfo.ModTime().Equal(mtime) {
		t.Errorf("dir mtime = %v, want instant %v", subInfo.ModTime(), mtime)
	}
	if runtime.GOOS != "windows" && subInfo.Mode().Perm() != 0o750 {
		t.Errorf("dir mode = %v, want 0750", subInfo.Mode().Perm())
	}
	if target, err := os.Readlink(filepath.Join(dir, "restored", "sub", "ln")); err != nil || target != "exec.sh" {
		t.Errorf("symlink target = %q, %v", target, err)
	}
}

func TestSourceRootRestoreRefusesExistingTarget(t *testing.T) {
	src, dir, _ := newSourceRootFixture(t)
	write(t, dir, "taken", "mine")
	bk := filepath.Join(t.TempDir(), "bk")
	if err := os.WriteFile(bk, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Lstat(bk)
	if err := src.restoreObject(bk, "taken", info); err == nil {
		t.Fatal("restore overwrote an existing target")
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "taken")); string(got) != "mine" {
		t.Fatalf("existing file clobbered: %q", got)
	}
}
