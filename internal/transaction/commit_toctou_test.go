package transaction

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/salmanchrayti/chronosbox/internal/snapshot"
)

func TestCommitParentSwapCannotMutateOutsideSourceRoot(t *testing.T) {
	base := t.TempDir()
	source := filepath.Join(base, "project")
	outside := filepath.Join(base, "outside")
	workspace := filepath.Join(base, "tx")
	for _, dir := range []string{source, outside} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(t, source, "a.txt", "before-a")
	write(t, source, "d/f.txt", "before-f")
	write(t, outside, "f.txt", "outside-victim")

	tx, err := Begin(source, workspace)
	if err != nil {
		t.Fatal(err)
	}
	write(t, tx.Worktree, "a.txt", "after-a")
	write(t, tx.Worktree, "d/f.txt", "after-f")
	changes, err := snapshot.Diff(tx.Baseline, tx.Worktree)
	if err != nil {
		t.Fatal(err)
	}

	err = applyChangesWithHook(source, tx.Worktree, tx.Root, changes, func(index int) error {
		if index == 0 {
			swapParentForSymlink(t, source, outside)
		}
		return nil
	})
	if err == nil {
		t.Fatal("commit unexpectedly succeeded after a source parent was replaced by a symlink")
	}
	if got, readErr := os.ReadFile(filepath.Join(outside, "f.txt")); readErr != nil || string(got) != "outside-victim" {
		t.Fatalf("commit modified a file outside the source root: %q, %v", got, readErr)
	}
}

func TestInProcessRollbackCannotRestoreThroughSwappedParent(t *testing.T) {
	base := t.TempDir()
	source := filepath.Join(base, "project")
	outside := filepath.Join(base, "outside")
	workspace := filepath.Join(base, "tx")
	for _, dir := range []string{source, outside} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(t, source, "d/f.txt", "before-f")
	write(t, source, "z.txt", "before-z")
	write(t, outside, "f.txt", "outside-victim")

	tx, err := Begin(source, workspace)
	if err != nil {
		t.Fatal(err)
	}
	write(t, tx.Worktree, "d/f.txt", "after-f")
	write(t, tx.Worktree, "z.txt", "after-z")
	changes, err := snapshot.Diff(tx.Baseline, tx.Worktree)
	if err != nil {
		t.Fatal(err)
	}
	injected := errors.New("force rollback after parent swap")
	err = applyChangesWithHook(source, tx.Worktree, tx.Root, changes, func(index int) error {
		if index == 0 {
			swapParentForSymlink(t, source, outside)
			return nil
		}
		return injected
	})
	if !errors.Is(err, injected) {
		t.Fatalf("commit error = %v, want injected failure", err)
	}
	if got, readErr := os.ReadFile(filepath.Join(outside, "f.txt")); readErr != nil || string(got) != "outside-victim" {
		t.Fatalf("in-process rollback modified a file outside the source root: %q, %v", got, readErr)
	}
	if !hasJournal(workspace) {
		t.Fatal("journal evidence was removed after rollback could not safely restore through a swapped parent")
	}
	if _, statErr := os.Stat(filepath.Join(workspace, backupDir)); statErr != nil {
		t.Fatalf("backup evidence was not preserved: %v", statErr)
	}
}
