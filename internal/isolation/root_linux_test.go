//go:build linux

package isolation

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBuildFilesystemRootRejectsUnsafeInputsBeforeMounting(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "root")
	worktree := filepath.Join(base, "worktree")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(worktree, 0700); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name     string
		root     string
		worktree string
		allow    []string
	}{
		{"relative root", "relative", worktree, []string{"/usr"}},
		{"relative worktree", root, "relative", []string{"/usr"}},
		{"empty allowlist", root, worktree, nil},
		{"host root", root, worktree, []string{"/"}},
		{"overlap with worktree", root, worktree, []string{worktree}},
		{"overlapping runtime paths", root, worktree, []string{"/usr", "/usr/bin"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := BuildFilesystemRoot(tt.root, tt.worktree, tt.allow); err == nil {
				t.Fatal("expected unsafe input to be rejected")
			}
			entries, err := os.ReadDir(root)
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) != 0 {
				t.Fatalf("root unexpectedly changed: %v", entries)
			}
		})
	}
}

func TestValidateRuntimeMountTargetRejectsReservedMountpoints(t *testing.T) {
	tests := []struct {
		path    string
		wantErr bool
	}{
		{"/workspace", true},
		{"/workspace/cache", true},
		{"/.oldroot", true},
		{"/.oldroot/proc", true},
		{"/usr", false},
		{"/var/lib", false},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			err := validateRuntimeMountTarget(tt.path)
			if (err != nil) != tt.wantErr {
				t.Fatalf("validateRuntimeMountTarget(%q) error = %v, wantErr %v", tt.path, err, tt.wantErr)
			}
		})
	}
}

func TestBuildFilesystemRootRequiresEmptyRealRoot(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "root")
	worktree := filepath.Join(base, "worktree")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(worktree, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "sentinel"), []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := BuildFilesystemRoot(root, worktree, []string{"/usr"}); err == nil {
		t.Fatal("expected non-empty root to be rejected")
	}
	if _, err := os.Stat(filepath.Join(root, "sentinel")); err != nil {
		t.Fatalf("sentinel was changed or removed: %v", err)
	}
}
