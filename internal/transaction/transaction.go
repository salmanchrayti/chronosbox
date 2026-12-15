package transaction

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/salmanchrayti/chronosbox/internal/snapshot"
)

const (
	stateFile = "transaction.json"
	active    = "active"
	committed = "committed"
)

type Metadata struct {
	Version     int        `json:"version"`
	ID          string     `json:"id"`
	Source      string     `json:"source"`
	State       string     `json:"state"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
	CommittedAt *time.Time `json:"committed_at,omitempty"`
}

type Transaction struct {
	Root     string
	Metadata Metadata
	Baseline string
	Worktree string
}

// Begin creates an immutable baseline and an independent working copy.
// The workspace must be separate from the source tree.
func Begin(source, workspace string) (*Transaction, error) {
	src, err := filepath.Abs(source)
	if err != nil {
		return nil, fmt.Errorf("resolve source: %w", err)
	}
	root, err := filepath.Abs(workspace)
	if err != nil {
		return nil, fmt.Errorf("resolve workspace: %w", err)
	}
	sourceInfo, err := os.Lstat(src)
	if err != nil {
		return nil, fmt.Errorf("inspect source: %w", err)
	}
	if !sourceInfo.IsDir() || sourceInfo.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("source must be a real directory")
	}
	if _, err := os.Lstat(root); !os.IsNotExist(err) {
		if err == nil {
			return nil, fmt.Errorf("workspace already exists: %s", root)
		}
		return nil, fmt.Errorf("inspect workspace: %w", err)
	}
	src, err = resourceIdentity(src)
	if err != nil {
		return nil, fmt.Errorf("resolve canonical source: %w", err)
	}
	root, err = resourceIdentity(root)
	if err != nil {
		return nil, fmt.Errorf("resolve canonical workspace: %w", err)
	}
	if pathsOverlap(src, root) {
		return nil, fmt.Errorf("workspace and source must not contain one another")
	}
	locks, err := acquireTransactionLocks(src, root)
	if err != nil {
		return nil, fmt.Errorf("acquire transaction locks: %w", err)
	}
	defer locks.Close()
	info, err := os.Lstat(src)
	if err != nil {
		return nil, fmt.Errorf("inspect source: %w", err)
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("source must be a real directory")
	}
	if _, err := os.Lstat(root); !os.IsNotExist(err) {
		if err == nil {
			return nil, fmt.Errorf("workspace already exists: %s", root)
		}
		return nil, fmt.Errorf("inspect workspace: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(root), 0o755); err != nil {
		return nil, err
	}
	if err := os.Mkdir(root, 0o700); err != nil {
		return nil, fmt.Errorf("create workspace: %w", err)
	}
	ok := false
	defer func() {
		if !ok {
			_ = os.RemoveAll(root)
		}
	}()
	baseline := filepath.Join(root, "baseline")
	worktree := filepath.Join(root, "worktree")
	if err := snapshot.CopyTree(src, baseline); err != nil {
		return nil, fmt.Errorf("create baseline: %w", err)
	}
	if err := snapshot.CopyTree(src, worktree); err != nil {
		return nil, fmt.Errorf("create worktree: %w", err)
	}
	id, err := newTransactionID()
	if err != nil {
		return nil, fmt.Errorf("generate transaction ID: %w", err)
	}
	now := time.Now().UTC()
	tx := &Transaction{Root: root, Metadata: Metadata{
		Version: metadataVersion, ID: id, Source: src, State: active,
		CreatedAt: now, UpdatedAt: now,
	}, Baseline: baseline, Worktree: worktree}
	if err := tx.save(); err != nil {
		return nil, err
	}
	ok = true
	return tx, nil
}

func Open(workspace string) (*Transaction, error) {
	root, err := filepath.Abs(workspace)
	if err != nil {
		return nil, err
	}
	lock, err := acquireResourceLock(root)
	if err != nil {
		return nil, fmt.Errorf("acquire workspace lock: %w", err)
	}
	defer lock.close()
	return openUnlocked(workspace)
}

func (tx *Transaction) refreshLocked() error {
	fresh, err := openUnlocked(tx.Root)
	if err != nil {
		return err
	}
	if fresh.Metadata.ID != tx.Metadata.ID || fresh.Metadata.Source != tx.Metadata.Source {
		return fmt.Errorf("transaction identity changed while waiting for its lock")
	}
	tx.Metadata = fresh.Metadata
	return nil
}

func openUnlocked(workspace string) (*Transaction, error) {
	root, err := filepath.Abs(workspace)
	if err != nil {
		return nil, err
	}
	info, err := os.Lstat(root)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("workspace must be a real directory")
	}
	metadataPath := filepath.Join(root, stateFile)
	data, err := os.ReadFile(metadataPath)
	if err != nil {
		return nil, fmt.Errorf("read transaction metadata: %w", err)
	}
	metadataInfo, err := os.Stat(metadataPath)
	if err != nil {
		return nil, fmt.Errorf("inspect transaction metadata: %w", err)
	}
	var meta Metadata
	if err := json.Unmarshal(data, &meta); err != nil {
		return nil, fmt.Errorf("decode transaction metadata: %w", err)
	}
	if meta.Source == "" || (meta.State != active && meta.State != committed) {
		return nil, fmt.Errorf("invalid transaction metadata")
	}
	if meta.Version > metadataVersion || meta.Version < 0 {
		return nil, fmt.Errorf("unsupported transaction metadata version %d", meta.Version)
	}
	tx := &Transaction{Root: root, Metadata: meta, Baseline: filepath.Join(root, "baseline"), Worktree: filepath.Join(root, "worktree")}
	if meta.Version == 0 {
		// Legacy metadata did not record identity or timestamps. Use the metadata
		// file's modification time as the best available creation-time estimate.
		now := time.Now().UTC()
		created := metadataInfo.ModTime().UTC()
		if created.IsZero() {
			created = now
		}
		id, err := newTransactionID()
		if err != nil {
			return nil, fmt.Errorf("migrate legacy transaction ID: %w", err)
		}
		tx.Metadata.Version = metadataVersion
		tx.Metadata.ID = id
		tx.Metadata.CreatedAt = created
		tx.Metadata.UpdatedAt = now
		if tx.Metadata.State == committed {
			committedAt := now
			tx.Metadata.CommittedAt = &committedAt
		}
		if err := tx.save(); err != nil {
			return nil, fmt.Errorf("migrate legacy transaction metadata: %w", err)
		}
	}
	if err := validateMetadata(tx.Metadata); err != nil {
		return nil, err
	}
	return tx, nil
}

// metadataSaveFile is the small file surface used by saveWithOps. Keeping this
// interface narrow makes every metadata persistence boundary deterministic in tests.
type metadataSaveFile interface {
	io.Writer
	Name() string
	Chmod(os.FileMode) error
	Sync() error
	Close() error
}

type metadataSaveOps struct {
	createTemp func(string, string) (metadataSaveFile, error)
	remove     func(string) error
	rename     func(string, string) error
	syncDir    func(string) error
}

func defaultMetadataSaveOps() metadataSaveOps {
	return metadataSaveOps{
		createTemp: func(dir, pattern string) (metadataSaveFile, error) {
			return os.CreateTemp(dir, pattern)
		},
		remove:  os.Remove,
		rename:  os.Rename,
		syncDir: syncDirectory,
	}
}

func (tx *Transaction) save() error {
	return tx.saveWithOps(defaultMetadataSaveOps())
}

func (tx *Transaction) saveWithOps(ops metadataSaveOps) error {
	if ops.createTemp == nil || ops.remove == nil || ops.rename == nil || ops.syncDir == nil {
		return fmt.Errorf("incomplete metadata save operations")
	}

	now := time.Now().UTC()
	if tx.Metadata.Version == 0 {
		tx.Metadata.Version = metadataVersion
	}
	if tx.Metadata.ID == "" {
		id, err := newTransactionID()
		if err != nil {
			return fmt.Errorf("generate transaction ID: %w", err)
		}
		tx.Metadata.ID = id
	}
	if tx.Metadata.CreatedAt.IsZero() {
		tx.Metadata.CreatedAt = now
	}
	tx.Metadata.UpdatedAt = now
	if tx.Metadata.State == committed && tx.Metadata.CommittedAt == nil {
		committedAt := now
		tx.Metadata.CommittedAt = &committedAt
	}
	if err := validateMetadata(tx.Metadata); err != nil {
		return err
	}
	data, err := json.MarshalIndent(tx.Metadata, "", "  ")
	if err != nil {
		return err
	}
	tmpFile, err := ops.createTemp(tx.Root, stateFile+".tmp-*")
	if err != nil {
		return fmt.Errorf("create temporary transaction metadata: %w", err)
	}
	tmp := tmpFile.Name()
	keepTemp := false
	defer func() {
		if !keepTemp {
			_ = ops.remove(tmp)
		}
	}()
	if err := tmpFile.Chmod(0o600); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("set temporary transaction metadata permissions: %w", err)
	}
	if err := writeAll(tmpFile, data); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("write temporary transaction metadata: %w", err)
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("sync temporary transaction metadata: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("close temporary transaction metadata: %w", err)
	}
	if err := ops.rename(tmp, filepath.Join(tx.Root, stateFile)); err != nil {
		return fmt.Errorf("replace transaction metadata: %w", err)
	}
	keepTemp = true
	if err := ops.syncDir(tx.Root); err != nil {
		return fmt.Errorf("sync transaction workspace after metadata replacement: %w", err)
	}
	return nil
}

func (tx *Transaction) Diff() ([]snapshot.Change, error) {
	if tx.Metadata.State != active {
		return nil, fmt.Errorf("transaction is %s", tx.Metadata.State)
	}
	lock, err := acquireResourceLock(tx.Root)
	if err != nil {
		return nil, fmt.Errorf("acquire workspace lock: %w", err)
	}
	defer lock.close()
	return snapshot.Diff(tx.Baseline, tx.Worktree)
}

// Commit applies staged changes after checking that the source still matches
// the baseline. Each filesystem operation is recoverable on an ordinary
// returned error, but the whole-tree update is not crash-atomic.
func (tx *Transaction) Commit() error {
	return tx.commitWithHooks(nil)
}

// commitHooks expose durable transition boundaries to deterministic tests.
// Hooks model abrupt process interruption: their errors deliberately bypass
// ordinary in-process rollback and leave persistent artifacts for Recover.
type commitHooks struct {
	afterJournalCreate   func() error
	afterBackupSync      func(int) error
	afterOperationRecord func(int) error
	afterSourceMutation  func(int) error
	afterCommittedMarker func() error
	afterMetadataSave    func() error
	afterBackupCleanup   func() error
}

func (tx *Transaction) commitWithHooks(hooks *commitHooks) error {
	if tx.Metadata.State != active {
		return fmt.Errorf("transaction is %s", tx.Metadata.State)
	}
	locks, err := acquireTransactionLocks(tx.Metadata.Source, tx.Root)
	if err != nil {
		return fmt.Errorf("acquire transaction locks: %w", err)
	}
	defer locks.Close()
	if err := tx.refreshLocked(); err != nil {
		return fmt.Errorf("refresh transaction after locking: %w", err)
	}
	if tx.Metadata.State != active {
		return fmt.Errorf("transaction is %s", tx.Metadata.State)
	}
	if hasJournal(tx.Root) {
		return fmt.Errorf("transaction has a pending recovery journal; run chronos recover before retrying")
	}
	conflicts, err := snapshot.Diff(tx.Baseline, tx.Metadata.Source)
	if err != nil {
		return fmt.Errorf("check source conflicts: %w", err)
	}
	if len(conflicts) != 0 {
		return fmt.Errorf("source changed since transaction began (%d conflicting paths); commit refused", len(conflicts))
	}
	changes, err := snapshot.Diff(tx.Baseline, tx.Worktree)
	if err != nil {
		return fmt.Errorf("inspect staged changes: %w", err)
	}
	if err := applyChangesWithHooks(tx.Metadata.Source, tx.Worktree, tx.Root, changes, hooks); err != nil {
		return fmt.Errorf("commit failed (applied operations were rolled back where possible): %w", err)
	}
	tx.Metadata.State = committed
	if err := tx.save(); err != nil {
		return fmt.Errorf("changes were applied and journaled as committed, but transaction state could not be saved: %w", err)
	}
	if hooks != nil && hooks.afterMetadataSave != nil {
		if err := hooks.afterMetadataSave(); err != nil {
			return fmt.Errorf("simulated interruption after transaction metadata save: %w", err)
		}
	}
	if err := cleanupJournalWithHook(tx.Root, func() error {
		if hooks != nil && hooks.afterBackupCleanup != nil {
			return hooks.afterBackupCleanup()
		}
		return nil
	}); err != nil {
		return fmt.Errorf("transaction committed but recovery journal cleanup failed: %w", err)
	}
	return nil
}

// Rollback discards the workspace. It never modifies the source tree.
func (tx *Transaction) Rollback() error {
	if tx.Metadata.State != active {
		return fmt.Errorf("transaction is %s", tx.Metadata.State)
	}
	locks, err := acquireTransactionLocks(tx.Metadata.Source, tx.Root)
	if err != nil {
		return fmt.Errorf("acquire transaction locks: %w", err)
	}
	defer locks.Close()
	if err := tx.refreshLocked(); err != nil {
		return fmt.Errorf("refresh transaction after locking: %w", err)
	}
	if tx.Metadata.State != active {
		return fmt.Errorf("transaction is %s", tx.Metadata.State)
	}
	if hasJournal(tx.Root) {
		if err := tx.recoverJournal(); err != nil {
			return fmt.Errorf("recover interrupted commit before discarding transaction: %w", err)
		}
		if tx.Metadata.State != active {
			return fmt.Errorf("transaction is %s after recovery", tx.Metadata.State)
		}
	}
	return os.RemoveAll(tx.Root)
}

type undo struct {
	path, backup string
	existed      bool
	mode         os.FileMode
}

func applyChanges(source, staged, workspace string, changes []snapshot.Change) error {
	return applyChangesWithHooks(source, staged, workspace, changes, nil)
}

// applyChangesWithHook preserves the original test seam for interruptions after
// each source path has been changed.
func applyChangesWithHook(source, staged, workspace string, changes []snapshot.Change, afterApply func(int) error) error {
	return applyChangesWithHooks(source, staged, workspace, changes, &commitHooks{afterSourceMutation: afterApply})
}

// applyChangesWithHooks exposes persistence boundaries to deterministic tests.
// Hook errors deliberately bypass ordinary rollback, as if the process stopped.
func applyChangesWithHooks(source, staged, workspace string, changes []snapshot.Change, hooks *commitHooks) error {
	journalPath := filepath.Join(workspace, journalFile)
	journal, err := os.OpenFile(journalPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("create recovery journal: %w", err)
	}
	if err := journal.Sync(); err != nil {
		_ = journal.Close()
		return err
	}
	if err := journal.Close(); err != nil {
		return err
	}
	if hooks != nil && hooks.afterJournalCreate != nil {
		if err := hooks.afterJournalCreate(); err != nil {
			return err
		}
	}

	sourceTree, err := openSourceRoot(source)
	if err != nil {
		return rollbackWithJournal(source, workspace, nil, err)
	}
	defer sourceTree.Close()

	fail := func(log []undo, cause error) error {
		return rollbackWithJournalRoot(sourceTree, workspace, log, cause)
	}

	ordered := append([]snapshot.Change(nil), changes...)
	sort.SliceStable(ordered, func(i, j int) bool {
		a, b := ordered[i], ordered[j]
		if a.Status == snapshot.Deleted && b.Status != snapshot.Deleted {
			return true
		}
		if b.Status == snapshot.Deleted && a.Status != snapshot.Deleted {
			return false
		}
		if a.Status == snapshot.Deleted && b.Status == snapshot.Deleted {
			return depth(a.Path) > depth(b.Path)
		}
		if a.After != nil && a.After.Kind == snapshot.Directory && (b.After == nil || b.After.Kind != snapshot.Directory) {
			return true
		}
		if b.After != nil && b.After.Kind == snapshot.Directory && (a.After == nil || a.After.Kind != snapshot.Directory) {
			return false
		}
		return a.Path < b.Path
	})

	for _, change := range ordered {
		if err := validateSourcePath(change.Path); err != nil {
			return fail(nil, err)
		}
	}
	// Preflight protected directory removals before changing any source path.
	for _, change := range ordered {
		if change.Before == nil || change.Before.Kind != snapshot.Directory ||
			(change.After != nil && change.After.Kind == snapshot.Directory) {
			continue
		}
		if err := validateSourcePath(change.Path); err != nil {
			return fail(nil, err)
		}
		parentsExist, err := sourceTree.checkParents(change.Path, false)
		if err != nil {
			return fail(nil, err)
		}
		if !parentsExist {
			continue
		}
		info, err := sourceTree.root.Lstat(change.Path)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return fail(nil, err)
		}
		if info.IsDir() && info.Mode()&os.ModeSymlink == 0 {
			if err := sourceTree.rejectControlDirectories(change.Path); err != nil {
				return fail(nil, err)
			}
		}
	}

	undoLog := make([]undo, 0, len(ordered))
	type pendingMode struct {
		path    string
		mode    os.FileMode
		modTime int64
		depth   int
		index   int
	}
	var modes []pendingMode
	backupRoot := filepath.Join(workspace, backupDir)
	if err := os.Mkdir(backupRoot, 0o700); err != nil {
		return fail(undoLog, err)
	}
	if err := syncDirectory(workspace); err != nil {
		return fail(undoLog, fmt.Errorf("sync backup directory entry: %w", err))
	}

	for i, change := range ordered {
		if err := validateSourcePath(change.Path); err != nil {
			return fail(undoLog, err)
		}
		parentsExist, err := sourceTree.checkParents(change.Path, false)
		if err != nil {
			return fail(undoLog, err)
		}

		u := undo{path: change.Path, backup: filepath.Join(backupRoot, fmt.Sprintf("%06d", i))}
		var info os.FileInfo
		var statErr error
		if parentsExist {
			info, statErr = sourceTree.root.Lstat(change.Path)
		} else {
			statErr = os.ErrNotExist
		}
		if statErr == nil {
			if info.IsDir() && info.Mode()&os.ModeSymlink == 0 &&
				(change.After == nil || change.After.Kind != snapshot.Directory) {
				if err := sourceTree.rejectControlDirectories(change.Path); err != nil {
					return fail(undoLog, err)
				}
			}
			u.existed = true
			u.mode = info.Mode()
			if err := sourceTree.backupObject(change.Path, u.backup, info); err != nil {
				return fail(undoLog, err)
			}
		} else if !errors.Is(statErr, os.ErrNotExist) {
			return fail(undoLog, statErr)
		}

		undoLog = append(undoLog, u)
		backupName := ""
		if u.existed {
			backupName = filepath.Join(backupDir, filepath.Base(u.backup))
			if err := syncBackup(u.backup); err != nil {
				return fail(undoLog[:len(undoLog)-1], err)
			}
			if hooks != nil && hooks.afterBackupSync != nil {
				if err := hooks.afterBackupSync(i); err != nil {
					return err
				}
			}
		}
		if err := appendJournal(workspace, journalRecord{Type: "operation", Path: change.Path, Backup: backupName, Existed: u.existed}); err != nil {
			return fail(undoLog[:len(undoLog)-1], err)
		}
		if hooks != nil && hooks.afterOperationRecord != nil {
			if err := hooks.afterOperationRecord(i); err != nil {
				return err
			}
		}

		if change.After != nil && change.Before != nil &&
			change.Before.Kind == snapshot.Directory && change.After.Kind == snapshot.Directory {
			modes = append(modes, pendingMode{path: change.Path, mode: change.After.Mode,
				modTime: change.After.ModTime, depth: depth(change.Path), index: i})
			continue
		}
		if change.After != nil && change.After.Kind == snapshot.Directory &&
			(change.Before == nil || change.Before.Kind != snapshot.Directory) {
			parentsExist, err := sourceTree.checkParents(change.Path, false)
			if err != nil {
				return fail(undoLog, err)
			}
			if !parentsExist {
				return fail(undoLog, fmt.Errorf("parent directory missing while creating %q", change.Path))
			}
			if err := sourceTree.root.Mkdir(change.Path, 0o700); err != nil {
				return fail(undoLog, err)
			}
			modes = append(modes, pendingMode{path: change.Path, mode: change.After.Mode,
				modTime: change.After.ModTime, depth: depth(change.Path), index: i})
			continue
		}

		if u.existed {
			if err := sourceTree.removeAll(change.Path); err != nil {
				return fail(undoLog, err)
			}
		}
		if change.After != nil {
			src := filepath.Join(staged, filepath.FromSlash(change.Path))
			info, err := os.Lstat(src)
			if err != nil {
				return fail(undoLog, err)
			}
			parentsExist, err := sourceTree.checkParents(change.Path, false)
			if err != nil {
				return fail(undoLog, err)
			}
			if !parentsExist {
				return fail(undoLog, fmt.Errorf("parent directory missing while restoring %q", change.Path))
			}
			if err := sourceTree.restoreObject(src, change.Path, info); err != nil {
				return fail(undoLog, err)
			}
		}
		if err := sourceTree.syncParent(change.Path); err != nil {
			return fail(undoLog, fmt.Errorf("sync source parent after %q: %w", change.Path, err))
		}
		if hooks != nil && hooks.afterSourceMutation != nil {
			if err := hooks.afterSourceMutation(i); err != nil {
				return err
			}
		}
	}

	// Apply restrictive directory modes only after all child paths are in place.
	sort.Slice(modes, func(i, j int) bool { return modes[i].depth > modes[j].depth })
	for _, item := range modes {
		if err := sourceTree.setDirectoryMetadata(item.path, item.mode, time.Unix(0, item.modTime)); err != nil {
			return fail(undoLog, err)
		}
		if err := sourceTree.syncParent(item.path); err != nil {
			return fail(undoLog, fmt.Errorf("sync source parent after directory metadata update: %w", err))
		}
		if hooks != nil && hooks.afterSourceMutation != nil {
			if err := hooks.afterSourceMutation(item.index); err != nil {
				return err
			}
		}
	}
	if err := appendJournal(workspace, journalRecord{Type: "committed"}); err != nil {
		return fail(undoLog, err)
	}
	if hooks != nil && hooks.afterCommittedMarker != nil {
		if err := hooks.afterCommittedMarker(); err != nil {
			return err
		}
	}
	return nil
}

func rollbackWithJournal(source, workspace string, log []undo, cause error) error {
	if len(log) == 0 {
		return finishRollbackJournal(workspace, cause)
	}
	sourceTree, err := openSourceRoot(source)
	if err != nil {
		return fmt.Errorf("%v; rollback could not open source root: %w", cause, err)
	}
	defer sourceTree.Close()
	return rollbackWithJournalRoot(sourceTree, workspace, log, cause)
}

func rollbackWithJournalRoot(sourceTree *sourceRoot, workspace string, log []undo, cause error) error {
	if err := rollbackOnRoot(sourceTree, log, cause); !errors.Is(err, cause) {
		return err
	}
	return finishRollbackJournal(workspace, cause)
}

func finishRollbackJournal(workspace string, cause error) error {
	if err := appendJournal(workspace, journalRecord{Type: "rolled_back"}); err != nil {
		return fmt.Errorf("%v; could not mark journal rolled back: %w", cause, err)
	}
	if err := cleanupJournal(workspace); err != nil {
		return fmt.Errorf("%v; could not clean recovery journal: %w", cause, err)
	}
	return cause
}

func rollback(source string, log []undo, cause error) error {
	if len(log) == 0 {
		return cause
	}
	sourceTree, err := openSourceRoot(source)
	if err != nil {
		return fmt.Errorf("%v; rollback could not open source root: %w", cause, err)
	}
	defer sourceTree.Close()
	return rollbackOnRoot(sourceTree, log, cause)
}

func rollbackOnRoot(sourceTree *sourceRoot, log []undo, cause error) error {
	var restoreErr error
	for i := len(log) - 1; i >= 0; i-- {
		u := log[i]
		parentsExist, err := sourceTree.checkParents(u.path, false)
		if err == nil && parentsExist {
			err = sourceTree.removeAll(u.path)
		}
		if err != nil && restoreErr == nil {
			restoreErr = err
		}
		if u.existed {
			parentsExist, err = sourceTree.checkParents(u.path, true)
			if err == nil && !parentsExist {
				err = fmt.Errorf("could not create parent directories for rollback path %q", u.path)
			}
			if err == nil {
				var info os.FileInfo
				info, err = os.Lstat(u.backup)
				if err == nil {
					err = sourceTree.restoreObject(u.backup, u.path, info)
				}
			}
			if err != nil && restoreErr == nil {
				restoreErr = err
			}
		}
		parentsExist, parentErr := sourceTree.checkParents(u.path, false)
		if parentErr == nil && parentsExist {
			parentErr = sourceTree.syncParent(u.path)
		}
		if parentErr != nil && restoreErr == nil {
			restoreErr = parentErr
		}
	}
	if restoreErr != nil {
		return fmt.Errorf("%v; rollback also failed: %w", cause, restoreErr)
	}
	return cause
}

func validateSourcePath(rel string) error {
	if rel == "" || rel == "." || rel == ".." || filepath.IsAbs(rel) ||
		strings.Contains(rel, "\\") || filepath.Clean(filepath.FromSlash(rel)) != filepath.FromSlash(rel) ||
		strings.HasPrefix(rel, "../") || strings.HasPrefix(rel, "/") {
		return fmt.Errorf("unsafe transaction path %q", rel)
	}

	for _, part := range strings.Split(filepath.ToSlash(rel), "/") {
		if strings.EqualFold(part, ".git") || strings.EqualFold(part, ".chronosbox") {
			return fmt.Errorf("protected control path %q", rel)
		}
	}
	return nil
}

func safeTarget(root, rel string) (string, error) {
	if rel == "" || rel == ".." || filepath.IsAbs(rel) || strings.Contains(rel, "\\") || filepath.Clean(filepath.FromSlash(rel)) != filepath.FromSlash(rel) || rel == "." || strings.HasPrefix(rel, "../") {
		return "", fmt.Errorf("unsafe transaction path %q", rel)
	}
	if err := ensureSafeParents(root, rel); err != nil {
		return "", err
	}
	return filepath.Join(root, filepath.FromSlash(rel)), nil
}

func ensureSafeParents(root, rel string) error {
	parts := strings.Split(filepath.ToSlash(rel), "/")
	current := root
	for _, part := range parts[:len(parts)-1] {
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if err != nil {
			return err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("unsafe parent directory for %q", rel)
		}
	}
	return nil
}

func writeAll(dst io.Writer, data []byte) error {
	for len(data) > 0 {
		n, err := dst.Write(data)
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
		data = data[n:]
	}
	return nil
}

func copyObject(src, dst string, info os.FileInfo) error {
	switch {
	case info.Mode()&os.ModeSymlink != 0:
		link, err := os.Readlink(src)
		if err != nil {
			return err
		}
		return os.Symlink(link, dst)
	case info.IsDir():
		if err := os.Mkdir(dst, 0o700); err != nil {
			return err
		}
		entries, err := os.ReadDir(src)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			from, to := filepath.Join(src, entry.Name()), filepath.Join(dst, entry.Name())
			childInfo, err := os.Lstat(from)
			if err != nil {
				return err
			}
			if err := copyObject(from, to, childInfo); err != nil {
				return err
			}
		}
		if err := os.Chmod(dst, info.Mode().Perm()); err != nil {
			return err
		}
		return os.Chtimes(dst, info.ModTime(), info.ModTime())
	case info.Mode().IsRegular():
		in, err := os.Open(src)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm())
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(out, in)
		closeErr := out.Close()
		if copyErr != nil {
			_ = os.Remove(dst)
			return copyErr
		}
		if closeErr != nil {
			_ = os.Remove(dst)
			return closeErr
		}
		if err := os.Chmod(dst, info.Mode().Perm()); err != nil {
			_ = os.Remove(dst)
			return err
		}
		return os.Chtimes(dst, info.ModTime(), info.ModTime())
	default:
		return fmt.Errorf("unsupported file type at %s: %s", src, info.Mode())
	}
}

func pathsOverlap(a, b string) bool {
	rel, err := filepath.Rel(a, b)
	if err != nil {
		return true
	}
	if rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))) {
		return true
	}
	rel, err = filepath.Rel(b, a)
	if err != nil {
		return true
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func depth(path string) int { return strings.Count(path, "/") }

func rejectControlDirectories(root string) error {
	return filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == root {
			return nil
		}
		if entry.Name() == ".git" || entry.Name() == ".chronosbox" {
			return fmt.Errorf("refusing to replace directory containing protected control directory %q", path)
		}
		return nil
	})
}

// Run executes a command with the transaction worktree as its working directory.
// The command is not sandboxed: it retains the caller's OS privileges and may
// access files and network resources outside the worktree.
func (tx *Transaction) Run(ctx context.Context, command []string, cleanEnv bool) error {
	if tx.Metadata.State != active {
		return fmt.Errorf("transaction is %s", tx.Metadata.State)
	}
	lock, err := acquireResourceLock(tx.Root)
	if err != nil {
		return fmt.Errorf("acquire workspace lock: %w", err)
	}
	defer lock.close()
	if len(command) == 0 || strings.TrimSpace(command[0]) == "" {
		return fmt.Errorf("a command is required")
	}
	info, err := os.Lstat(tx.Worktree)
	if err != nil {
		return fmt.Errorf("inspect transaction worktree: %w", err)
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("transaction worktree must be a real directory")
	}
	executable := command[0]
	if !filepath.IsAbs(executable) && strings.ContainsAny(executable, `/\\`) {
		executable = filepath.Join(tx.Worktree, executable)
	}
	cmd := exec.Command(executable, command[1:]...)
	cmd.Dir = tx.Worktree
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if cleanEnv {
		cmd.Env = cleanEnvironment(os.Environ())
	}
	if err := runSupervised(ctx, cmd); err != nil {
		return fmt.Errorf("run %q: %w", command[0], err)
	}
	return nil
}

// cleanEnvironment keeps only variables commonly required to locate programs,
// temporary directories, and the current user's home directory.
func cleanEnvironment(environment []string) []string {
	allowed := map[string]bool{
		"PATH": true, "HOME": true, "USERPROFILE": true,
		"TMP": true, "TEMP": true, "SYSTEMROOT": true, "WINDIR": true,
	}
	result := make([]string, 0, len(allowed))
	for _, item := range environment {
		key, _, ok := strings.Cut(item, "=")
		if !ok {
			continue
		}
		normalized := strings.ToUpper(key)
		if allowed[normalized] {
			result = append(result, item)
		}
	}
	return result
}
