package snapshot

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCopyTreeAndDiffHonorChronosIgnore(t *testing.T) {
	root := t.TempDir()
	src, dst := filepath.Join(root, "src"), filepath.Join(root, "dst")
	if err := os.MkdirAll(filepath.Join(src, "build"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(src, "nested", "cache"), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, value string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(src, name), []byte(value), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(".chronosignore", "# generated files\n*.tmp\n!keep.tmp\nbuild/\nnested/cache/\n")
	write("drop.tmp", "ignored")
	write("keep.tmp", "kept")
	write("build/output.bin", "ignored")
	write("nested/cache/data", "ignored")
	write("visible.txt", "visible")

	if err := CopyTree(src, dst); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"drop.tmp", "build", "nested/cache"} {
		if _, err := os.Lstat(filepath.Join(dst, name)); !os.IsNotExist(err) {
			t.Errorf("ignored path %q was copied: %v", name, err)
		}
	}
	for _, name := range []string{".chronosignore", "keep.tmp", "visible.txt"} {
		if _, err := os.Lstat(filepath.Join(dst, name)); err != nil {
			t.Errorf("expected path %q to be copied: %v", name, err)
		}
	}

	changes, err := Diff(src, dst)
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) != 0 {
		t.Fatalf("ignored paths should not appear in diff: %#v", changes)
	}
}

func TestIgnoreRulesLastMatchWinsAndAnchoring(t *testing.T) {
	root := t.TempDir()
	content := "*.log\n!important.log\n/root-only.txt\ncache/\n"
	if err := os.WriteFile(filepath.Join(root, ignoreFileName), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	rules, err := loadIgnoreRules(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path      string
		dir, want bool
	}{
		{"app.log", false, true},
		{"important.log", false, false},
		{"nested/app.log", false, true},
		{"root-only.txt", false, true},
		{"nested/root-only.txt", false, false},
		{"cache", true, true},
		{"nested/cache", true, true},
		{"nested/cache", false, false},
	} {
		if got := rules.ignored(tc.path, tc.dir); got != tc.want {
			t.Errorf("ignored(%q, dir=%v) = %v, want %v", tc.path, tc.dir, got, tc.want)
		}
	}
}

func TestIgnoreFileMustBeRegularFile(t *testing.T) {
	root := t.TempDir()
	if err := os.Symlink("elsewhere", filepath.Join(root, ignoreFileName)); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := loadIgnoreRules(root); err == nil {
		t.Fatal("expected symlink ignore file to be rejected")
	}
}

func TestIgnoreInvalidPatternFailsClosed(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, ignoreFileName), []byte("[broken\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadIgnoreRules(root); err == nil {
		t.Fatal("expected malformed pattern to fail")
	}
}

func TestDiffUsesBeforeTreeIgnoreRulesOnBothSides(t *testing.T) {
	before, after := makeTree(t)
	if err := os.WriteFile(filepath.Join(before, ignoreFileName), []byte("*.tmp\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(after, ignoreFileName), []byte("!*.tmp\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(before, "ignored.tmp"), []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(after, "ignored.tmp"), []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(after, "new.tmp"), []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}

	changes, err := Diff(before, after)
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) != 1 || changes[0].Path != ignoreFileName || changes[0].Status != Modified {
		t.Fatalf("comparison did not consistently use before-tree ignore rules: %#v", changes)
	}
}
