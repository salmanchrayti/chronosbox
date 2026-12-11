package snapshot

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCopyTreeMakesIndependentCopy(t *testing.T) {
	root := t.TempDir()
	src, dst := filepath.Join(root, "src"), filepath.Join(root, "dst")
	if err := os.Mkdir(src, 0o755); err != nil { t.Fatal(err) }
	original := filepath.Join(src, "hello.txt")
	if err := os.WriteFile(original, []byte("before"), 0o600); err != nil { t.Fatal(err) }
	if err := CopyTree(src, dst); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(dst, "hello.txt"), []byte("after!"), 0o600); err != nil { t.Fatal(err) }
	got, err := os.ReadFile(original)
	if err != nil { t.Fatal(err) }
	if string(got) != "before" { t.Fatalf("source changed through staged copy: %q", got) }
}

func TestCopyTreePreservesSymlink(t *testing.T) {
	root := t.TempDir()
	src, dst := filepath.Join(root, "src"), filepath.Join(root, "dst")
	if err := os.Mkdir(src, 0o755); err != nil { t.Fatal(err) }
	if err := os.Symlink("missing-target", filepath.Join(src, "link")); err != nil { t.Skipf("symlink unavailable: %v", err) }
	if err := CopyTree(src, dst); err != nil { t.Fatal(err) }
	got, err := os.Readlink(filepath.Join(dst, "link"))
	if err != nil { t.Fatal(err) }
	if got != "missing-target" { t.Fatalf("link target = %q", got) }
}

func TestCopyTreeRejectsExistingDestination(t *testing.T) {
	root := t.TempDir()
	src, dst := filepath.Join(root, "src"), filepath.Join(root, "dst")
	if err := os.Mkdir(src, 0o755); err != nil { t.Fatal(err) }
	if err := os.Mkdir(dst, 0o755); err != nil { t.Fatal(err) }
	if err := CopyTree(src, dst); err == nil { t.Fatal("expected destination conflict") }
}


func TestCopyTreeExcludesNestedControlDirectories(t *testing.T) {
	root := t.TempDir()
	src, dst := filepath.Join(root, "src"), filepath.Join(root, "dst")
	if err := os.MkdirAll(filepath.Join(src, "nested", ".git"), 0o755); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(src, "nested", ".git", "config"), []byte("private"), 0o600); err != nil { t.Fatal(err) }
	if err := os.MkdirAll(filepath.Join(src, "nested", ".chronosbox"), 0o755); err != nil { t.Fatal(err) }
	if err := CopyTree(src, dst); err != nil { t.Fatal(err) }
	for _, path := range []string{
		filepath.Join(dst, "nested", ".git"),
		filepath.Join(dst, "nested", ".chronosbox"),
	} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) { t.Fatalf("control path was copied: %s (%v)", path, err) }
	}
}

func TestTryCloneFileFallsBackWithoutLeavingPartialDestination(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "source")
	dst := filepath.Join(root, "clone")
	content := []byte("copy-on-write candidate")
	if err := os.WriteFile(src, content, 0o600); err != nil {
		t.Fatal(err)
	}

	cloned, err := tryCloneFile(src, dst, 0o600)
	if err != nil {
		t.Fatalf("tryCloneFile() error = %v", err)
	}
	if cloned {
		got, err := os.ReadFile(dst)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != string(content) {
			t.Fatalf("cloned content = %q, want %q", got, content)
		}
		if err := os.WriteFile(dst, []byte("changed"), 0o600); err != nil {
			t.Fatal(err)
		}
		got, err = os.ReadFile(src)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != string(content) {
			t.Fatalf("writing clone changed source: %q", got)
		}
		return
	}
	if _, err := os.Lstat(dst); !os.IsNotExist(err) {
		t.Fatalf("unsupported clone left destination behind: %v", err)
	}
}
