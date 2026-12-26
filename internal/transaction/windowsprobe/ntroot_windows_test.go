//go:build windows

package windowsprobe

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestOpenRootAndNestedDirectory(t *testing.T) {
	base := t.TempDir()
	rootPath := filepath.Join(base, "root")
	nestedPath := filepath.Join(rootPath, "level1", "level2")

	if err := os.MkdirAll(nestedPath, 0700); err != nil {
		t.Fatal(err)
	}

	root, err := OpenRoot(rootPath)
	if err != nil {
		t.Fatalf("OpenRoot: %v", err)
	}
	defer root.Close()

	nested, err := root.OpenDir(filepath.Join("level1", "level2"))
	if err != nil {
		t.Fatalf("OpenDir: %v", err)
	}
	defer nested.Close()
}

func TestRejectJunction(t *testing.T) {
	base := t.TempDir()
	rootPath := filepath.Join(base, "root")
	targetPath := filepath.Join(base, "target")
	junctionPath := filepath.Join(rootPath, "pivot")

	if err := os.Mkdir(rootPath, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(targetPath, 0700); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command("cmd.exe", "/d", "/c", "mklink", "/J", junctionPath, targetPath)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Skipf("cannot create junction: %v: %s", err, output)
	}

	root, err := OpenRoot(rootPath)
	if err != nil {
		t.Fatalf("OpenRoot: %v", err)
	}
	defer root.Close()

	nested, err := root.OpenDir("pivot")
	if err == nil {
		_ = nested.Close()
		t.Fatal("OpenDir followed a junction; expected rejection")
	}
}

func TestRootCloseIsIdempotent(t *testing.T) {
	root, err := OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	if err := root.Close(); err != nil {
		t.Fatal(err)
	}
	if err := root.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
}

func TestRejectNonDirectoryAsRoot(t *testing.T) {
	file := filepath.Join(t.TempDir(), "ordinary-file")
	if err := os.WriteFile(file, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}

	_, err := OpenRoot(file)
	if err == nil {
		t.Fatal("OpenRoot accepted a regular file")
	}
}

func TestRetainedHandleSurvivesDirectoryReplacement(t *testing.T) {
	base := t.TempDir()
	rootPath := filepath.Join(base, "root")
	safePath := filepath.Join(rootPath, "safe")
	movedPath := filepath.Join(rootPath, "moved")

	if err := os.MkdirAll(filepath.Join(safePath, "original-only"), 0700); err != nil {
		t.Fatal(err)
	}

	root, err := OpenRoot(rootPath)
	if err != nil {
		t.Fatalf("OpenRoot: %v", err)
	}
	defer root.Close()

	retained, err := root.OpenDir("safe")
	if err != nil {
		t.Fatalf("OpenDir safe: %v", err)
	}
	defer retained.Close()

	if err := os.Rename(safePath, movedPath); err != nil {
		t.Fatalf("rename original directory: %v", err)
	}

	if err := os.MkdirAll(filepath.Join(safePath, "replacement-only"), 0700); err != nil {
		t.Fatalf("create replacement directory: %v", err)
	}

	original, err := retained.OpenDir("original-only")
	if err != nil {
		t.Fatalf("retained handle lost original directory: %v", err)
	}
	_ = original.Close()

	replacement, err := retained.OpenDir("replacement-only")
	if err == nil {
		_ = replacement.Close()
		t.Fatal("retained handle accessed replacement directory")
	}
}
