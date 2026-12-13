package transaction

import (
	"os"
	"path/filepath"
	"testing"
)

// toctouFixture builds a source tree, an "outside" directory that recovery must
// never touch, and a workspace with an empty journal and backup directory.
func toctouFixture(t *testing.T) (source, outside, workspace string) {
	t.Helper()
	root := t.TempDir()
	source = filepath.Join(root, "project")
	outside = filepath.Join(root, "outside")
	workspace = filepath.Join(root, "tx")
	for _, dir := range []string{source, outside} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(t, source, "z", "source-z")
	if err := os.Mkdir(filepath.Join(source, "d"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, source, "d/f", "partially-applied")
	if _, err := Begin(source, workspace); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(workspace, backupDir), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, journalFile), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	return source, outside, workspace
}

// swapParentForSymlink replaces source/d with a symlink to outside. It models a
// non-cooperating process winning the race between recovery preflight and use.
func swapParentForSymlink(t *testing.T, source, outside string) {
	t.Helper()
	if err := os.RemoveAll(filepath.Join(source, "d")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(source, "d")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
}

// Recovery removes "d/f" (which did not exist before the commit). If the
// parent "d" is swapped for a symlink after preflight, a path-based RemoveAll
// would delete outside/f.
func TestRecoverParentSwappedAfterPreflightDoesNotRemoveOutside(t *testing.T) {
	source, outside, workspace := toctouFixture(t)
	write(t, outside, "f", "victim")
	for _, rec := range []journalRecord{
		{Type: "operation", Path: "d/f"},
		{Type: "operation", Path: "z"},
	} {
		if err := appendJournal(workspace, rec); err != nil {
			t.Fatal(err)
		}
	}
	tx, err := Open(workspace)
	if err != nil {
		t.Fatal(err)
	}
	err = tx.recoverJournalWithHook(func(restored int) error {
		if restored == 1 {
			swapParentForSymlink(t, source, outside)
		}
		return nil
	})
	if err == nil {
		t.Fatal("recovery succeeded although a parent became a symlink mid-recovery")
	}
	got, readErr := os.ReadFile(filepath.Join(outside, "f"))
	if readErr != nil || string(got) != "victim" {
		t.Fatalf("outside file was modified or removed by recovery: %q, %v", got, readErr)
	}
	if !hasJournal(workspace) {
		t.Fatal("journal evidence was removed after a refused recovery")
	}
}

// Restoring "d/f" must not write through a swapped parent into outside.
func TestRecoverParentSwappedAfterPreflightDoesNotWriteOutside(t *testing.T) {
	source, outside, workspace := toctouFixture(t)
	if err := os.WriteFile(filepath.Join(workspace, backupDir, "000000"), []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, rec := range []journalRecord{
		{Type: "operation", Path: "d/f", Backup: backupDir + "/000000", Existed: true},
		{Type: "operation", Path: "z"},
	} {
		if err := appendJournal(workspace, rec); err != nil {
			t.Fatal(err)
		}
	}
	tx, err := Open(workspace)
	if err != nil {
		t.Fatal(err)
	}
	err = tx.recoverJournalWithHook(func(restored int) error {
		if restored == 1 {
			swapParentForSymlink(t, source, outside)
		}
		return nil
	})
	if err == nil {
		t.Fatal("recovery succeeded although a parent became a symlink mid-recovery")
	}
	if _, statErr := os.Lstat(filepath.Join(outside, "f")); !os.IsNotExist(statErr) {
		t.Fatalf("recovery created a file outside the source root: %v", statErr)
	}
	if !hasJournal(workspace) {
		t.Fatal("journal evidence was removed after a refused recovery")
	}
}
