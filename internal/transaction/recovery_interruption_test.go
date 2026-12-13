package transaction

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/salmanchrayti/chronosbox/internal/snapshot"
)

func TestRecoverCanBeInterruptedAndRetried(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "project")
	workspace := filepath.Join(root, "tx")
	if err := os.Mkdir(source, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, source, "a.txt", "original-a")
	write(t, source, "b.txt", "original-b")

	tx, err := Begin(source, workspace)
	if err != nil {
		t.Fatal(err)
	}
	write(t, tx.Worktree, "a.txt", "staged-a")
	write(t, tx.Worktree, "b.txt", "staged-b")

	changes, err := snapshot.Diff(tx.Baseline, tx.Worktree)
	if err != nil {
		t.Fatal(err)
	}

	interruptedCommit := errors.New("simulated interruption during commit")
	err = applyChangesWithHook(source, tx.Worktree, tx.Root, changes, func(index int) error {
		if index == 1 {
			return interruptedCommit
		}
		return nil
	})
	if !errors.Is(err, interruptedCommit) {
		t.Fatalf("commit error = %v, want interruption", err)
	}

	opened, err := Open(workspace)
	if err != nil {
		t.Fatal(err)
	}
	interruptedRecovery := errors.New("simulated interruption during recovery")
	err = opened.recoverJournalWithHook(func(restored int) error {
		if restored == 1 {
			return interruptedRecovery
		}
		return nil
	})
	if !errors.Is(err, interruptedRecovery) {
		t.Fatalf("recovery error = %v, want interruption", err)
	}
	if !hasJournal(workspace) {
		t.Fatal("journal was removed after interrupted recovery")
	}
	if _, err := os.Stat(filepath.Join(workspace, backupDir)); err != nil {
		t.Fatalf("backups were not preserved after interrupted recovery: %v", err)
	}

	if err := Recover(workspace); err != nil {
		t.Fatalf("retry recovery: %v", err)
	}
	for name, want := range map[string]string{
		"a.txt": "original-a",
		"b.txt": "original-b",
	} {
		got, err := os.ReadFile(filepath.Join(source, name))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	if hasJournal(workspace) {
		t.Fatal("journal remains after successful retry")
	}
}
