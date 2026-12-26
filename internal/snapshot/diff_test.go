package snapshot

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func makeTree(t *testing.T) (string, string) {
	t.Helper()
	root := t.TempDir()
	before, after := filepath.Join(root, "before"), filepath.Join(root, "after")
	if err := os.Mkdir(before, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(after, 0o755); err != nil {
		t.Fatal(err)
	}
	return before, after
}

func TestDiffClassifiesAddedModifiedDeleted(t *testing.T) {
	before, after := makeTree(t)
	if err := os.WriteFile(filepath.Join(before, "edit.txt"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(before, "remove.txt"), []byte("gone"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(after, "edit.txt"), []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(after, "add.txt"), []byte("new file"), 0o600); err != nil {
		t.Fatal(err)
	}

	got, err := Diff(before, after)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("got %d changes, want 3: %#v", len(got), got)
	}
	want := map[string]ChangeKind{"add.txt": Added, "edit.txt": Modified, "remove.txt": Deleted}
	for _, change := range got {
		if want[change.Path] != change.Status {
			t.Errorf("%s: got %s", change.Path, change.Status)
		}
		if change.Status == Modified && change.Before.SHA256 == change.After.SHA256 {
			t.Errorf("modified file has identical hashes")
		}
	}
}

func TestDiffDetectsModeAndSymlinkChanges(t *testing.T) {
	before, after := makeTree(t)
	for _, dir := range []string{before, after} {
		if err := os.WriteFile(filepath.Join(dir, "mode.txt"), []byte("same"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("target-a", filepath.Join(dir, "link")); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}
	}
	if err := os.Chmod(filepath.Join(after, "mode.txt"), 0o600); err != nil {
		t.Fatal(err)
	}
	stamp := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, root := range []string{before, after} {
		if err := os.Chtimes(filepath.Join(root, "mode.txt"), stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Remove(filepath.Join(after, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("target-b", filepath.Join(after, "link")); err != nil {
		t.Fatal(err)
	}

	got, err := Diff(before, after)
	if err != nil {
		t.Fatal(err)
	}
	wantCount := 2
	if runtime.GOOS == "windows" {
		// Windows does not expose POSIX permission bits; chmod only toggles
		// the read-only attribute, so 0644 and 0600 may be indistinguishable.
		wantCount = 1
	}
	if len(got) != wantCount {
		t.Fatalf("got %d changes, want %d: %#v", len(got), wantCount, got)
	}
	for _, change := range got {
		if change.Status != Modified {
			t.Errorf("%s: got %s, want modified", change.Path, change.Status)
		}
	}
}

func TestDiffIgnoresControlDirectories(t *testing.T) {
	before, after := makeTree(t)
	for _, dir := range []string{before, after} {
		if err := os.Mkdir(filepath.Join(dir, ".git"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(after, ".git", "internal"), []byte("metadata"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := Diff(before, after)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("control directory appeared in diff: %#v", got)
	}
}

func TestDiffRejectsSymlinkRoot(t *testing.T) {
	root := t.TempDir()
	real := filepath.Join(root, "real")
	if err := os.Mkdir(real, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := Diff(real, link); err == nil {
		t.Fatal("expected symlink root to be rejected")
	}
}

func TestDiffIgnoresNestedControlDirectories(t *testing.T) {
	before, after := makeTree(t)
	for _, root := range []string{before, after} {
		if err := os.MkdirAll(filepath.Join(root, "nested", ".git"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "nested", ".git", "config"), []byte("same"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.RemoveAll(filepath.Join(after, "nested", ".git")); err != nil {
		t.Fatal(err)
	}
	stamp := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, root := range []string{before, after} {
		if err := os.Chtimes(filepath.Join(root, "nested"), stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	got, err := Diff(before, after)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("nested control directory appeared in diff: %#v", got)
	}
}

func TestDiffLargeTreeReturnsStableSortedChanges(t *testing.T) {
	before, after := makeTree(t)
	for i := 0; i < 300; i++ {
		name := fmt.Sprintf("nested/%03d/file-%03d.txt", i/30, i)
		for _, root := range []string{before, after} {
			path := filepath.Join(root, name)
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(fmt.Sprintf("content-%03d", i)), 0o600); err != nil {
				t.Fatal(err)
			}
			stamp := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
			if err := os.Chtimes(path, stamp, stamp); err != nil {
				t.Fatal(err)
			}
		}
	}
	// Normalize directory timestamps so this test isolates file content changes.
	dirStamp := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, root := range []string{before, after} {
		for _, name := range append([]string{"nested"}, func() []string {
			var names []string
			for i := 0; i < 10; i++ {
				names = append(names, fmt.Sprintf("nested/%03d", i))
			}
			return names
		}()...) {
			if err := os.Chtimes(filepath.Join(root, name), dirStamp, dirStamp); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := os.WriteFile(filepath.Join(after, "nested", "005", "file-155.txt"), []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	changes, err := Diff(before, after)
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) != 1 || changes[0].Path != "nested/005/file-155.txt" || changes[0].Status != Modified {
		t.Fatalf("unexpected large-tree diff: %#v", changes)
	}
}

func TestDiffDetectsModificationTimeChange(t *testing.T) {
	root := t.TempDir()
	before, after := filepath.Join(root, "before"), filepath.Join(root, "after")
	for _, dir := range []string{before, after} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	stampA := time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC)
	stampB := stampA.Add(2 * time.Hour)
	for dir, stamp := range map[string]time.Time{before: stampA, after: stampB} {
		path := filepath.Join(dir, "same.txt")
		if err := os.WriteFile(path, []byte("same bytes"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, stamp, stamp); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(dir, stampA, stampA); err != nil {
			t.Fatal(err)
		}
	}
	changes, err := Diff(before, after)
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) != 1 || changes[0].Path != "same.txt" {
		t.Fatalf("expected timestamp-only modification, got %#v", changes)
	}
}
