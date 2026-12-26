package transaction

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/salmanchrayti/chronosbox/internal/snapshot"
)

func write(t *testing.T, root, name, value string) {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(value), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCommitAppliesAddedModifiedDeleted(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "project")
	workspace := filepath.Join(root, "tx")
	if err := os.Mkdir(source, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, source, "edit.txt", "before")
	write(t, source, "remove.txt", "remove")
	tx, err := Begin(source, workspace)
	if err != nil {
		t.Fatal(err)
	}
	write(t, tx.Worktree, "edit.txt", "after")
	write(t, tx.Worktree, "nested/new.txt", "added")
	if err := os.Remove(filepath.Join(tx.Worktree, "remove.txt")); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(source, "edit.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "after" {
		t.Fatalf("edit = %q", got)
	}
	got, err = os.ReadFile(filepath.Join(source, "nested", "new.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "added" {
		t.Fatalf("added = %q", got)
	}
	if _, err := os.Lstat(filepath.Join(source, "remove.txt")); !os.IsNotExist(err) {
		t.Fatalf("deleted path still exists: %v", err)
	}
}

func TestCommitRefusesSourceConflict(t *testing.T) {
	root := t.TempDir()
	source, workspace := filepath.Join(root, "project"), filepath.Join(root, "tx")
	if err := os.Mkdir(source, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, source, "file.txt", "baseline")
	tx, err := Begin(source, workspace)
	if err != nil {
		t.Fatal(err)
	}
	write(t, tx.Worktree, "file.txt", "staged")
	write(t, source, "file.txt", "external change")
	if err := tx.Commit(); err == nil {
		t.Fatal("expected source conflict")
	}
	got, err := os.ReadFile(filepath.Join(source, "file.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "external change" {
		t.Fatalf("source was overwritten: %q", got)
	}
}

func TestRollbackDiscardsWorkspaceOnly(t *testing.T) {
	root := t.TempDir()
	source, workspace := filepath.Join(root, "project"), filepath.Join(root, "tx")
	if err := os.Mkdir(source, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, source, "file.txt", "original")
	tx, err := Begin(source, workspace)
	if err != nil {
		t.Fatal(err)
	}
	write(t, tx.Worktree, "file.txt", "staged")
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(workspace); !os.IsNotExist(err) {
		t.Fatalf("workspace remains: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(source, "file.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "original" {
		t.Fatalf("source changed: %q", got)
	}
}

func TestBeginRejectsNestedWorkspace(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "project")
	if err := os.Mkdir(source, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Begin(source, filepath.Join(source, ".chronosbox", "tx")); err == nil {
		t.Fatal("expected overlapping paths to be rejected")
	}
}

func TestCommitProtectsNestedGitDirectory(t *testing.T) {
	root := t.TempDir()
	source, workspace := filepath.Join(root, "project"), filepath.Join(root, "tx")
	if err := os.MkdirAll(filepath.Join(source, "nested", ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, source, "nested/.git/config", "keep")
	tx, err := Begin(source, workspace)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(tx.Worktree, "nested")); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err == nil {
		t.Fatal("expected protected nested .git directory to block commit")
	}
	if _, err := os.Stat(filepath.Join(source, "nested", ".git", "config")); err != nil {
		t.Fatalf("protected git data was lost: %v", err)
	}
}

func TestOpenAndDiffTransaction(t *testing.T) {
	root := t.TempDir()
	source, workspace := filepath.Join(root, "project"), filepath.Join(root, "tx")
	if err := os.Mkdir(source, 0o755); err != nil {
		t.Fatal(err)
	}
	tx, err := Begin(source, workspace)
	if err != nil {
		t.Fatal(err)
	}
	write(t, tx.Worktree, "new.txt", "staged")
	opened, err := Open(workspace)
	if err != nil {
		t.Fatal(err)
	}
	changes, err := opened.Diff()
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) != 1 || changes[0].Path != "new.txt" {
		t.Fatalf("unexpected transaction diff: %#v", changes)
	}
}

func TestCommandRunnerHelper(t *testing.T) {
	if os.Getenv("CHRONOSBOX_TEST_HELPER") != "1" {
		return
	}
	if err := os.WriteFile("runner-output.txt", []byte("ran in worktree"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestRunExecutesInsideWorktree(t *testing.T) {
	root := t.TempDir()
	source, workspace := filepath.Join(root, "project"), filepath.Join(root, "tx")
	if err := os.Mkdir(source, 0o755); err != nil {
		t.Fatal(err)
	}
	tx, err := Begin(source, workspace)
	if err != nil {
		t.Fatal(err)
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("CHRONOSBOX_TEST_HELPER", "1")
	command := []string{executable, "-test.run=^TestCommandRunnerHelper$"}
	if err := tx.Run(context.Background(), command, false); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(tx.Worktree, "runner-output.txt"))
	if err != nil {
		t.Fatalf("command did not write in worktree: %v", err)
	}
	if string(got) != "ran in worktree" {
		t.Fatalf("unexpected helper output: %q", got)
	}
	if _, err := os.Stat(filepath.Join(source, "runner-output.txt")); !os.IsNotExist(err) {
		t.Fatalf("command wrote outside worktree: %v", err)
	}
}

func TestCleanEnvironmentAllowlist(t *testing.T) {
	got := cleanEnvironment([]string{
		"PATH=/bin", "HOME=/home/test", "SECRET_TOKEN=do-not-pass",
		"TMP=/tmp", "SystemRoot=C:\\Windows",
	})
	joined := strings.Join(got, "|")
	if strings.Contains(joined, "SECRET_TOKEN") {
		t.Fatalf("secret variable survived clean environment: %q", joined)
	}
	for _, expected := range []string{"PATH=/bin", "HOME=/home/test", "TMP=/tmp", "SystemRoot=C:\\Windows"} {
		if !strings.Contains(joined, expected) {
			t.Fatalf("expected %q in %q", expected, joined)
		}
	}
}

func TestRunRejectsMissingCommand(t *testing.T) {
	root := t.TempDir()
	source, workspace := filepath.Join(root, "project"), filepath.Join(root, "tx")
	if err := os.Mkdir(source, 0o755); err != nil {
		t.Fatal(err)
	}
	tx, err := Begin(source, workspace)
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.Run(context.Background(), nil, false); err == nil {
		t.Fatal("expected empty command to be rejected")
	}
}

func TestCommandRunnerSleepHelper(t *testing.T) {
	if os.Getenv("CHRONOSBOX_TEST_SLEEP") == "1" {
		time.Sleep(30 * time.Second)
	}
}

func TestRunCancellationStopsChild(t *testing.T) {
	root := t.TempDir()
	source, workspace := filepath.Join(root, "project"), filepath.Join(root, "tx")
	if err := os.Mkdir(source, 0o755); err != nil {
		t.Fatal(err)
	}
	tx, err := Begin(source, workspace)
	if err != nil {
		t.Fatal(err)
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("CHRONOSBOX_TEST_SLEEP", "1")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- tx.Run(ctx, []string{executable, "-test.run=^TestCommandRunnerSleepHelper$"}, false)
	}()
	time.Sleep(150 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected cancellation error")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("command did not stop after cancellation")
	}
}

func TestRecoverRollsBackInterruptedCommit(t *testing.T) {
	root := t.TempDir()
	source, workspace := filepath.Join(root, "project"), filepath.Join(root, "tx")
	if err := os.Mkdir(source, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, source, "edit.txt", "before")
	tx, err := Begin(source, workspace)
	if err != nil {
		t.Fatal(err)
	}
	write(t, tx.Worktree, "edit.txt", "after")
	write(t, tx.Worktree, "new.txt", "new")
	changes, err := snapshot.Diff(tx.Baseline, tx.Worktree)
	if err != nil {
		t.Fatal(err)
	}

	crash := fmt.Errorf("simulated process interruption")
	err = applyChangesWithHook(source, tx.Worktree, tx.Root, changes, func(index int) error {
		if index == 0 {
			return crash
		}
		return nil
	})
	if !errors.Is(err, crash) {
		t.Fatalf("got %v, want simulated interruption", err)
	}
	got, err := os.ReadFile(filepath.Join(source, "edit.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "after" {
		t.Fatalf("expected partially applied source before recovery, got %q", got)
	}

	if err := Recover(workspace); err != nil {
		t.Fatal(err)
	}
	got, err = os.ReadFile(filepath.Join(source, "edit.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "before" {
		t.Fatalf("recovered edit = %q, want before", got)
	}
	if _, err := os.Lstat(filepath.Join(source, "new.txt")); !os.IsNotExist(err) {
		t.Fatalf("recovery left added file behind: %v", err)
	}
	if hasJournal(workspace) {
		t.Fatal("recovery journal was not cleaned up")
	}
}

func TestRecoverFinalizesDurableCommitMarker(t *testing.T) {
	root := t.TempDir()
	source, workspace := filepath.Join(root, "project"), filepath.Join(root, "tx")
	if err := os.Mkdir(source, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, source, "file.txt", "before")
	tx, err := Begin(source, workspace)
	if err != nil {
		t.Fatal(err)
	}
	write(t, tx.Worktree, "file.txt", "after")
	changes, err := snapshot.Diff(tx.Baseline, tx.Worktree)
	if err != nil {
		t.Fatal(err)
	}
	if err := applyChanges(source, tx.Worktree, tx.Root, changes); err != nil {
		t.Fatal(err)
	}

	if err := Recover(workspace); err != nil {
		t.Fatal(err)
	}
	opened, err := Open(workspace)
	if err != nil {
		t.Fatal(err)
	}
	if opened.Metadata.State != committed {
		t.Fatalf("state = %q, want committed", opened.Metadata.State)
	}
	if hasJournal(workspace) {
		t.Fatal("committed journal was not cleaned up")
	}
}

func TestRollbackRecoversPendingCommitBeforeDiscard(t *testing.T) {
	root := t.TempDir()
	source, workspace := filepath.Join(root, "project"), filepath.Join(root, "tx")
	if err := os.Mkdir(source, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, source, "file.txt", "before")
	tx, err := Begin(source, workspace)
	if err != nil {
		t.Fatal(err)
	}
	write(t, tx.Worktree, "file.txt", "after")
	changes, err := snapshot.Diff(tx.Baseline, tx.Worktree)
	if err != nil {
		t.Fatal(err)
	}
	err = applyChangesWithHook(source, tx.Worktree, tx.Root, changes, func(int) error {
		return fmt.Errorf("simulated interruption")
	})
	if err == nil {
		t.Fatal("expected simulated interruption")
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(source, "file.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "before" {
		t.Fatalf("rollback left source as %q", got)
	}
	if _, err := os.Lstat(workspace); !os.IsNotExist(err) {
		t.Fatalf("workspace still exists: %v", err)
	}
}

func TestCommitPreservesStagedFileAndDirectoryModificationTimes(t *testing.T) {
	root := t.TempDir()
	source, workspace := filepath.Join(root, "project"), filepath.Join(root, "tx")
	if err := os.MkdirAll(filepath.Join(source, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, source, "nested/file.txt", "before")
	tx, err := Begin(source, workspace)
	if err != nil {
		t.Fatal(err)
	}
	fileStamp := time.Date(2022, 3, 4, 5, 6, 7, 0, time.UTC)
	dirStamp := fileStamp.Add(3 * time.Hour)
	stagedFile := filepath.Join(tx.Worktree, "nested", "file.txt")
	if err := os.WriteFile(stagedFile, []byte("after"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(stagedFile, fileStamp, fileStamp); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(filepath.Join(tx.Worktree, "nested"), dirStamp, dirStamp); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2]string{{stagedFile, filepath.Join(source, "nested", "file.txt")}, {filepath.Join(tx.Worktree, "nested"), filepath.Join(source, "nested")}} {
		want, err := os.Stat(pair[0])
		if err != nil {
			t.Fatal(err)
		}
		got, err := os.Stat(pair[1])
		if err != nil {
			t.Fatal(err)
		}
		if !got.ModTime().Equal(want.ModTime()) {
			t.Errorf("%s modtime = %s, want %s", pair[1], got.ModTime(), want.ModTime())
		}
	}
}

func TestCommitFailureInjectionAcrossDurableBoundaries(t *testing.T) {
	tests := []struct {
		name      string
		hooks     func(error) *commitHooks
		want      string
		wantState string
	}{
		{
			name: "after journal creation",
			hooks: func(stop error) *commitHooks {
				return &commitHooks{afterJournalCreate: func() error { return stop }}
			},
			want: "before", wantState: active,
		},
		{
			name: "after backup sync before operation record",
			hooks: func(stop error) *commitHooks {
				return &commitHooks{afterBackupSync: func(int) error { return stop }}
			},
			want: "before", wantState: active,
		},
		{
			name: "after operation record before source mutation",
			hooks: func(stop error) *commitHooks {
				return &commitHooks{afterOperationRecord: func(int) error { return stop }}
			},
			want: "before", wantState: active,
		},
		{
			name: "after source mutation before commit marker",
			hooks: func(stop error) *commitHooks {
				return &commitHooks{afterSourceMutation: func(int) error { return stop }}
			},
			want: "before", wantState: active,
		},
		{
			name: "after committed marker before metadata save",
			hooks: func(stop error) *commitHooks {
				return &commitHooks{afterCommittedMarker: func() error { return stop }}
			},
			want: "after", wantState: committed,
		},
		{
			name: "after metadata save before cleanup",
			hooks: func(stop error) *commitHooks {
				return &commitHooks{afterMetadataSave: func() error { return stop }}
			},
			want: "after", wantState: committed,
		},
		{
			name: "after backup cleanup before journal removal",
			hooks: func(stop error) *commitHooks {
				return &commitHooks{afterBackupCleanup: func() error { return stop }}
			},
			want: "after", wantState: committed,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			source, workspace := filepath.Join(root, "project"), filepath.Join(root, "tx")
			if err := os.Mkdir(source, 0o755); err != nil {
				t.Fatal(err)
			}
			write(t, source, "file.txt", "before")
			tx, err := Begin(source, workspace)
			if err != nil {
				t.Fatal(err)
			}
			write(t, tx.Worktree, "file.txt", "after")

			interrupted := errors.New("simulated abrupt process interruption")
			if err := tx.commitWithHooks(test.hooks(interrupted)); !errors.Is(err, interrupted) {
				t.Fatalf("commit error = %v, want interruption", err)
			}
			if !hasJournal(workspace) {
				t.Fatal("interruption did not preserve recovery journal")
			}
			if err := Recover(workspace); err != nil {
				t.Fatalf("recovery after interruption: %v", err)
			}
			got, err := os.ReadFile(filepath.Join(source, "file.txt"))
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != test.want {
				t.Fatalf("source content = %q, want %q", got, test.want)
			}
			opened, err := Open(workspace)
			if err != nil {
				t.Fatal(err)
			}
			if opened.Metadata.State != test.wantState {
				t.Fatalf("transaction state = %q, want %q", opened.Metadata.State, test.wantState)
			}
			if hasJournal(workspace) {
				t.Fatal("recovery journal remains after successful recovery")
			}
			if _, err := os.Stat(filepath.Join(workspace, backupDir)); !os.IsNotExist(err) {
				t.Fatalf("backup directory remains after successful recovery: %v", err)
			}
		})
	}
}

func TestCleanupJournalPreservesDecisionRecordUntilBackupsRemoved(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, backupDir), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, journalFile), []byte("{\"type\":\"committed\"}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	stop := errors.New("interrupted between backup and journal cleanup")
	err := cleanupJournalWithHook(root, func() error {
		if !hasJournal(root) {
			t.Fatal("journal was removed before backup cleanup completed")
		}
		if _, statErr := os.Stat(filepath.Join(root, backupDir)); !os.IsNotExist(statErr) {
			t.Fatalf("backup directory still exists at cleanup boundary: %v", statErr)
		}
		return stop
	})
	if !errors.Is(err, stop) {
		t.Fatalf("cleanup error = %v, want interruption", err)
	}
	if !hasJournal(root) {
		t.Fatal("journal evidence was lost at cleanup interruption")
	}
	if err := cleanupJournal(root); err != nil {
		t.Fatal(err)
	}
	if hasJournal(root) {
		t.Fatal("journal was not removed after cleanup retry")
	}
}

func TestValidateSourcePathProtectsControlDirectories(t *testing.T) {
	tests := []struct {
		name    string
		path    string
		wantErr bool
	}{
		{name: "ordinary file", path: "file.txt"},
		{name: "ordinary nested file", path: "src/main.go"},
		{name: "git directory", path: ".git", wantErr: true},
		{name: "git file", path: ".git/config", wantErr: true},
		{name: "nested git directory", path: "nested/.git/config", wantErr: true},
		{name: "case insensitive git", path: "nested/.GIT/config", wantErr: true},
		{name: "chronosbox directory", path: ".chronosbox", wantErr: true},
		{name: "chronosbox file", path: ".chronosbox/state", wantErr: true},
		{name: "nested chronosbox directory", path: "nested/.chronosbox/state", wantErr: true},
		{name: "case insensitive chronosbox", path: "nested/.ChronosBox/state", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateSourcePath(tt.path)
			if (err != nil) != tt.wantErr {
				t.Fatalf("validateSourcePath(%q) error = %v, wantErr %v", tt.path, err, tt.wantErr)
			}
		})
	}
}

func TestApplyChangesRejectsProtectedPathBeforeAnySourceMutation(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "project")
	workspace := filepath.Join(root, "tx")

	if err := os.MkdirAll(filepath.Join(source, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, source, ".git/config", "original-config")

	tx, err := Begin(source, workspace)
	if err != nil {
		t.Fatal(err)
	}

	write(t, tx.Worktree, "a.txt", "staged-content")

	changes := []snapshot.Change{
		{
			Path:   "a.txt",
			Status: snapshot.Added,
			After: &snapshot.Entry{
				Path: "a.txt",
				Kind: snapshot.RegularFile,
				Mode: 0o644,
			},
		},
		{
			Path:   "z/.git/config",
			Status: snapshot.Added,
			After: &snapshot.Entry{
				Path: "z/.git/config",
				Kind: snapshot.RegularFile,
				Mode: 0o644,
			},
		},
	}

	err = applyChanges(source, tx.Worktree, tx.Root, changes)
	if err == nil {
		t.Fatal("expected protected path to be rejected")
	}

	if _, statErr := os.Lstat(filepath.Join(source, "a.txt")); !os.IsNotExist(statErr) {
		t.Fatalf("ordinary file was modified before protected path rejection: %v", statErr)
	}

	got, readErr := os.ReadFile(filepath.Join(source, ".git", "config"))
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(got) != "original-config" {
		t.Fatalf("protected file changed: got %q", got)
	}
}

type metadataSaveFaultFile struct {
	*os.File
	stage string
	err   error
	wrote bool
}

func (f *metadataSaveFaultFile) Chmod(mode os.FileMode) error {
	if f.stage == "chmod" {
		return f.err
	}
	return f.File.Chmod(mode)
}

func (f *metadataSaveFaultFile) Write(data []byte) (int, error) {
	switch f.stage {
	case "write":
		return 0, f.err
	case "short-write":
		if !f.wrote {
			f.wrote = true
			return 1, nil
		}
		return 0, nil
	default:
		return f.File.Write(data)
	}
}

func (f *metadataSaveFaultFile) Sync() error {
	if f.stage == "sync" {
		return f.err
	}
	return f.File.Sync()
}

func (f *metadataSaveFaultFile) Close() error {
	err := f.File.Close()
	if f.stage == "close" {
		return f.err
	}
	return err
}

func TestSaveInjectsMetadataPersistenceFailures(t *testing.T) {
	tests := []struct {
		name          string
		stage         string
		wantNewOnDisk bool
	}{
		{name: "create temp", stage: "create"},
		{name: "chmod", stage: "chmod"},
		{name: "write", stage: "write"},
		{name: "short write", stage: "short-write"},
		{name: "file sync", stage: "sync"},
		{name: "close", stage: "close"},
		{name: "atomic replace", stage: "rename"},
		// Rename has already committed the replacement when directory sync fails.
		{name: "directory sync after replacement", stage: "directory-sync", wantNewOnDisk: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			source := filepath.Join(root, "source")
			workspace := filepath.Join(root, "workspace")
			if err := os.Mkdir(source, 0o755); err != nil {
				t.Fatal(err)
			}
			tx, err := Begin(source, workspace)
			if err != nil {
				t.Fatal(err)
			}

			metadataPath := filepath.Join(workspace, stateFile)
			oldData := []byte("previous metadata contents")
			if err := os.WriteFile(metadataPath, oldData, 0o600); err != nil {
				t.Fatal(err)
			}
			tx.Metadata.UpdatedAt = tx.Metadata.UpdatedAt.Add(time.Second)

			injected := errors.New("injected metadata persistence failure")
			ops := defaultMetadataSaveOps()
			ops.createTemp = func(dir, pattern string) (metadataSaveFile, error) {
				if tt.stage == "create" {
					return nil, injected
				}
				file, createErr := os.CreateTemp(dir, pattern)
				if createErr != nil {
					return nil, createErr
				}
				return &metadataSaveFaultFile{File: file, stage: tt.stage, err: injected}, nil
			}
			if tt.stage == "rename" {
				ops.rename = func(string, string) error { return injected }
			}
			if tt.stage == "directory-sync" {
				ops.syncDir = func(string) error { return injected }
			}

			saveErr := tx.saveWithOps(ops)
			if tt.stage == "short-write" {
				if !errors.Is(saveErr, io.ErrShortWrite) {
					t.Fatalf("saveWithOps error = %v, want %v", saveErr, io.ErrShortWrite)
				}
			} else if !errors.Is(saveErr, injected) {
				t.Fatalf("saveWithOps error = %v, want injected error", saveErr)
			}

			got, readErr := os.ReadFile(metadataPath)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if tt.wantNewOnDisk {
				if string(got) == string(oldData) {
					t.Fatal("metadata replacement did not occur before directory sync failure")
				}
				var persisted Metadata
				if err := json.Unmarshal(got, &persisted); err != nil {
					t.Fatalf("replacement metadata is invalid: %v", err)
				}
				if persisted.ID != tx.Metadata.ID {
					t.Fatalf("persisted metadata ID = %q, want %q", persisted.ID, tx.Metadata.ID)
				}
			} else if string(got) != string(oldData) {
				t.Fatalf("metadata changed despite pre-replacement failure: %q", got)
			}

			matches, globErr := filepath.Glob(filepath.Join(workspace, stateFile+".tmp-*"))
			if globErr != nil {
				t.Fatal(globErr)
			}
			if len(matches) != 0 {
				t.Fatalf("temporary metadata files were not cleaned up: %v", matches)
			}
		})
	}
}
