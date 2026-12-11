package transaction

import (
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, root, name, value string) {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil { t.Fatal(err) }
	if err := os.WriteFile(path, []byte(value), 0o644); err != nil { t.Fatal(err) }
}

func TestCommitAppliesAddedModifiedDeleted(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "project")
	workspace := filepath.Join(root, "tx")
	if err := os.Mkdir(source, 0o755); err != nil { t.Fatal(err) }
	write(t, source, "edit.txt", "before")
	write(t, source, "remove.txt", "remove")
	tx, err := Begin(source, workspace); if err != nil { t.Fatal(err) }
	write(t, tx.Worktree, "edit.txt", "after")
	write(t, tx.Worktree, "nested/new.txt", "added")
	if err := os.Remove(filepath.Join(tx.Worktree, "remove.txt")); err != nil { t.Fatal(err) }
	if err := tx.Commit(); err != nil { t.Fatal(err) }
	got, err := os.ReadFile(filepath.Join(source, "edit.txt")); if err != nil { t.Fatal(err) }
	if string(got) != "after" { t.Fatalf("edit = %q", got) }
	got, err = os.ReadFile(filepath.Join(source, "nested", "new.txt")); if err != nil { t.Fatal(err) }
	if string(got) != "added" { t.Fatalf("added = %q", got) }
	if _, err := os.Lstat(filepath.Join(source, "remove.txt")); !os.IsNotExist(err) { t.Fatalf("deleted path still exists: %v", err) }
}

func TestCommitRefusesSourceConflict(t *testing.T) {
	root := t.TempDir()
	source, workspace := filepath.Join(root, "project"), filepath.Join(root, "tx")
	if err := os.Mkdir(source, 0o755); err != nil { t.Fatal(err) }
	write(t, source, "file.txt", "baseline")
	tx, err := Begin(source, workspace); if err != nil { t.Fatal(err) }
	write(t, tx.Worktree, "file.txt", "staged")
	write(t, source, "file.txt", "external change")
	if err := tx.Commit(); err == nil { t.Fatal("expected source conflict") }
	got, err := os.ReadFile(filepath.Join(source, "file.txt")); if err != nil { t.Fatal(err) }
	if string(got) != "external change" { t.Fatalf("source was overwritten: %q", got) }
}

func TestRollbackDiscardsWorkspaceOnly(t *testing.T) {
	root := t.TempDir()
	source, workspace := filepath.Join(root, "project"), filepath.Join(root, "tx")
	if err := os.Mkdir(source, 0o755); err != nil { t.Fatal(err) }
	write(t, source, "file.txt", "original")
	tx, err := Begin(source, workspace); if err != nil { t.Fatal(err) }
	write(t, tx.Worktree, "file.txt", "staged")
	if err := tx.Rollback(); err != nil { t.Fatal(err) }
	if _, err := os.Lstat(workspace); !os.IsNotExist(err) { t.Fatalf("workspace remains: %v", err) }
	got, err := os.ReadFile(filepath.Join(source, "file.txt")); if err != nil { t.Fatal(err) }
	if string(got) != "original" { t.Fatalf("source changed: %q", got) }
}

func TestBeginRejectsNestedWorkspace(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "project")
	if err := os.Mkdir(source, 0o755); err != nil { t.Fatal(err) }
	if _, err := Begin(source, filepath.Join(source, ".chronosbox", "tx")); err == nil { t.Fatal("expected overlapping paths to be rejected") }
}

func TestCommitProtectsNestedGitDirectory(t *testing.T) {
	root := t.TempDir()
	source, workspace := filepath.Join(root, "project"), filepath.Join(root, "tx")
	if err := os.MkdirAll(filepath.Join(source, "nested", ".git"), 0o755); err != nil { t.Fatal(err) }
	write(t, source, "nested/.git/config", "keep")
	tx, err := Begin(source, workspace); if err != nil { t.Fatal(err) }
	if err := os.RemoveAll(filepath.Join(tx.Worktree, "nested")); err != nil { t.Fatal(err) }
	if err := tx.Commit(); err == nil { t.Fatal("expected protected nested .git directory to block commit") }
	if _, err := os.Stat(filepath.Join(source, "nested", ".git", "config")); err != nil { t.Fatalf("protected git data was lost: %v", err) }
}

func TestOpenAndDiffTransaction(t *testing.T) {
	root := t.TempDir()
	source, workspace := filepath.Join(root, "project"), filepath.Join(root, "tx")
	if err := os.Mkdir(source, 0o755); err != nil { t.Fatal(err) }
	tx, err := Begin(source, workspace); if err != nil { t.Fatal(err) }
	write(t, tx.Worktree, "new.txt", "staged")
	opened, err := Open(workspace); if err != nil { t.Fatal(err) }
	changes, err := opened.Diff(); if err != nil { t.Fatal(err) }
	if len(changes) != 1 || changes[0].Path != "new.txt" { t.Fatalf("unexpected transaction diff: %#v", changes) }
}
