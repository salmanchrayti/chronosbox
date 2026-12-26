package transaction

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	slashpath "path"
	"path/filepath"
	"strings"
)

const (
	journalFile = "recovery.jsonl"
	backupDir   = "recovery-backups"
)

type journalRecord struct {
	Type    string `json:"type"`
	Path    string `json:"path,omitempty"`
	Backup  string `json:"backup,omitempty"`
	Existed bool   `json:"existed,omitempty"`
}

// appendJournal writes one complete record and flushes it before the caller
// performs the corresponding source-tree mutation.
type journalAppendFile interface {
	Write([]byte) (int, error)
	Stat() (os.FileInfo, error)
	Truncate(int64) error
	Sync() error
	Close() error
}

func appendJournal(root string, record journalRecord) error {
	file, err := os.OpenFile(filepath.Join(root, journalFile), os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		return err
	}
	return appendJournalToFile(file, record)
}

// appendJournalToFile isolates the persistence boundary so write, sync, and
// close failures can be injected deterministically without changing production
// filesystem behavior or exposing hooks in the public API.
func appendJournalToFile(file journalAppendFile, record journalRecord) (result error) {
	data, err := json.Marshal(record)
	if err != nil {
		_ = file.Close()
		return err
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return err
	}
	originalSize := info.Size()
	data = append(data, '\n')
	for len(data) > 0 {
		n, writeErr := file.Write(data)
		if writeErr != nil {
			result = writeErr
			break
		}
		if n <= 0 {
			result = fmt.Errorf("short write to recovery journal")
			break
		}
		if n > len(data) {
			result = fmt.Errorf("invalid write count from recovery journal writer")
			break
		}
		data = data[n:]
	}
	if result == nil {
		if err := file.Sync(); err != nil {
			result = err
		}
	}
	if result != nil {
		if truncateErr := file.Truncate(originalSize); truncateErr != nil {
			result = fmt.Errorf("%v; truncate incomplete journal append: %w", result, truncateErr)
		}
		if syncErr := file.Sync(); syncErr != nil {
			result = fmt.Errorf("%v; sync journal after truncation: %w", result, syncErr)
		}
	}
	if closeErr := file.Close(); closeErr != nil {
		if result == nil {
			result = fmt.Errorf("close recovery journal: %w", closeErr)
		} else {
			result = fmt.Errorf("%v; close recovery journal: %w", result, closeErr)
		}
	}
	return result
}

func readJournal(root string) ([]journalRecord, error) {
	data, err := os.ReadFile(filepath.Join(root, journalFile))
	if err != nil {
		return nil, err
	}
	// Only newline-terminated records are committed to the log. Ignore a
	// truncated final fragment left by a process or machine interruption.
	lines := strings.Split(string(data), "\n")
	if len(lines) > 0 && lines[len(lines)-1] != "" {
		lines = lines[:len(lines)-1]
	}
	var records []journalRecord
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var record journalRecord
		decoder := json.NewDecoder(strings.NewReader(line))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&record); err != nil {
			return nil, fmt.Errorf("decode recovery journal: %w", err)
		}
		var trailing any
		if err := decoder.Decode(&trailing); err != io.EOF {
			return nil, fmt.Errorf("decode recovery journal: unexpected trailing JSON")
		}
		records = append(records, record)
	}
	return records, nil
}

// validateJournalRecords enforces the append-only journal state machine before
// recovery is allowed to mutate the source tree. A terminal decision must be
// the final record, and each source path may be recorded only once.
func validateJournalRecords(records []journalRecord) error {
	seenPaths := make(map[string]struct{}, len(records))
	seenBackups := make(map[string]struct{}, len(records))
	terminal := ""
	for i, record := range records {
		if terminal != "" {
			return fmt.Errorf("recovery journal contains a record after terminal %q marker", terminal)
		}
		switch record.Type {
		case "operation":
			if !isSafeJournalRelativePath(record.Path) {
				return fmt.Errorf("invalid path in recovery journal record %d: %q", i, record.Path)
			}
			for _, part := range strings.Split(filepath.ToSlash(record.Path), "/") {
				if strings.EqualFold(part, ".git") || strings.EqualFold(part, ".chronosbox") {
					return fmt.Errorf("protected control path in recovery journal: %q", record.Path)
				}
			}
			if _, exists := seenPaths[record.Path]; exists {
				return fmt.Errorf("duplicate path in recovery journal: %q", record.Path)
			}
			seenPaths[record.Path] = struct{}{}
			if record.Existed {
				cleanBackup := filepath.Clean(record.Backup)
				if record.Backup == "" || cleanBackup != filepath.Join(backupDir, filepath.Base(cleanBackup)) ||
					!strings.HasPrefix(filepath.ToSlash(cleanBackup), backupDir+"/") {
					return fmt.Errorf("invalid backup path in recovery journal record %d: %q", i, record.Backup)
				}
				if _, exists := seenBackups[cleanBackup]; exists {
					return fmt.Errorf("duplicate backup path in recovery journal: %q", cleanBackup)
				}
				seenBackups[cleanBackup] = struct{}{}
			} else if record.Backup != "" {
				return fmt.Errorf("unexpected backup path for new source path %q", record.Path)
			}
		case "committed", "rolled_back":
			if record.Path != "" || record.Backup != "" || record.Existed {
				return fmt.Errorf("terminal recovery journal record %q contains operation fields", record.Type)
			}
			terminal = record.Type
		default:
			return fmt.Errorf("unknown recovery journal record %q", record.Type)
		}
	}
	return nil
}

func hasJournal(root string) bool {
	_, err := os.Lstat(filepath.Join(root, journalFile))
	return err == nil
}

func cleanupJournal(root string) error {
	return cleanupJournalWithHook(root, nil)
}

// cleanupJournalWithHook removes backups before the journal. The journal is
// the recovery decision/evidence and must remain until dependent backup
// artifacts have been removed successfully.
func cleanupJournalWithHook(root string, afterBackupRemoval func() error) error {
	if err := os.RemoveAll(filepath.Join(root, backupDir)); err != nil {
		return err
	}
	if err := syncDirectory(root); err != nil {
		return fmt.Errorf("sync workspace after backup cleanup: %w", err)
	}
	if afterBackupRemoval != nil {
		if err := afterBackupRemoval(); err != nil {
			return err
		}
	}
	if err := os.Remove(filepath.Join(root, journalFile)); err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := syncDirectory(root); err != nil {
		return fmt.Errorf("sync workspace after journal cleanup: %w", err)
	}
	return nil
}

// Recover restores the source to its pre-commit state when the journal has no
// durable commit marker. A durable commit marker finalizes transaction state.
func Recover(workspace string) error {
	tx, err := Open(workspace)
	if err != nil {
		return err
	}
	locks, err := acquireTransactionLocks(tx.Metadata.Source, tx.Root)
	if err != nil {
		return fmt.Errorf("acquire transaction locks: %w", err)
	}
	defer locks.Close()
	// Re-read metadata after locking to avoid acting on a stale transaction state.
	tx, err = openUnlocked(workspace)
	if err != nil {
		return err
	}
	return tx.recoverJournal()
}

func (tx *Transaction) recoverJournal() error {
	return tx.recoverJournalWithHook(nil)
}

// recoverJournalWithHook provides deterministic interruption points for tests.
// A hook error leaves the journal and backups intact so recovery can be retried.
func (tx *Transaction) recoverJournalWithHook(afterRestore func(int) error) error {
	if !hasJournal(tx.Root) {
		return nil
	}
	journalInfo, err := os.Lstat(filepath.Join(tx.Root, journalFile))
	if err != nil {
		return err
	}
	if !journalInfo.Mode().IsRegular() || journalInfo.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("recovery journal must be a regular file")
	}
	records, err := readJournal(tx.Root)
	if err != nil {
		return fmt.Errorf("read recovery journal: %w", err)
	}

	if err := validateJournalRecords(records); err != nil {
		return fmt.Errorf("invalid recovery journal: %w", err)
	}
	committedMarker := len(records) > 0 && records[len(records)-1].Type == "committed"
	rolledBackMarker := len(records) > 0 && records[len(records)-1].Type == "rolled_back"

	if committedMarker {
		tx.Metadata.State = committed
		if err := tx.save(); err != nil {
			return fmt.Errorf("finalize committed transaction metadata: %w", err)
		}
		return cleanupJournal(tx.Root)
	}
	if rolledBackMarker {
		return cleanupJournal(tx.Root)
	}

	// Validate every referenced backup and every existing source parent before
	// the first source mutation. A missing/corrupt later backup must not cause
	// earlier source paths to be removed before recovery discovers the defect.
	if err := preflightRecovery(tx.Metadata.Source, tx.Root, records); err != nil {
		return fmt.Errorf("recovery preflight: %w", err)
	}

	// All source mutations go through an os.Root so that a parent directory
	// swapped for a symlink after preflight cannot redirect recovery outside
	// the source tree.
	src, err := openSourceRoot(tx.Metadata.Source)
	if err != nil {
		return fmt.Errorf("open source for recovery: %w", err)
	}
	defer src.Close()

	restored := 0
	for i := len(records) - 1; i >= 0; i-- {
		record := records[i]
		if record.Type != "operation" {
			continue
		}
		if err := validateRelativeRecoveryPath(record.Path); err != nil {
			return fmt.Errorf("unsafe path in recovery journal: %w", err)
		}
		parentExists, err := src.checkParents(record.Path, record.Existed)
		if err != nil {
			return err
		}
		if parentExists {
			if err := src.removeAll(record.Path); err != nil {
				return fmt.Errorf("remove partially applied path %q: %w", record.Path, err)
			}
		}
		if record.Existed {
			cleanBackup := filepath.Clean(record.Backup)
			if cleanBackup != filepath.Join(backupDir, filepath.Base(cleanBackup)) ||
				!strings.HasPrefix(filepath.ToSlash(cleanBackup), backupDir+"/") {
				return fmt.Errorf("unsafe backup path in recovery journal: %q", record.Backup)
			}
			rootInfo, err := os.Lstat(filepath.Join(tx.Root, backupDir))
			if err != nil || !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("recovery backup directory is missing or unsafe")
			}
			backup := filepath.Join(tx.Root, cleanBackup)
			info, err := os.Lstat(backup)
			if err != nil {
				return fmt.Errorf("inspect recovery backup for %q: %w", record.Path, err)
			}
			if err := src.restoreObject(backup, record.Path, info); err != nil {
				return fmt.Errorf("restore %q: %w", record.Path, err)
			}
		}
		if parentExists || record.Existed {
			if err := src.syncParent(record.Path); err != nil {
				return fmt.Errorf("sync source parent after restoring %q: %w", record.Path, err)
			}
		}
		restored++
		if afterRestore != nil {
			if err := afterRestore(restored); err != nil {
				return err
			}
		}
	}
	if err := appendJournal(tx.Root, journalRecord{Type: "rolled_back"}); err != nil {
		return fmt.Errorf("record completed recovery: %w", err)
	}
	return cleanupJournal(tx.Root)
}

// isSafeJournalRelativePath validates the journal's portable slash-separated
// path format, independent of the operating system reading the journal. In
// particular, filepath.IsAbs is insufficient here: on Windows, a slash-rooted
// path such as "/outside" has no volume name and is not considered absolute.
// Colons are rejected to exclude drive-qualified paths and NTFS alternate data
// stream syntax from journal-controlled source paths.
func isSafeJournalRelativePath(rel string) bool {
	return rel != "" && rel != "." && rel != ".." &&
		!strings.ContainsAny(rel, `\:`) && !strings.ContainsRune(rel, '\x00') &&
		!slashpath.IsAbs(rel) && slashpath.Clean(rel) == rel &&
		!strings.HasPrefix(rel, "../")
}

func validateRelativeRecoveryPath(rel string) error {
	if !isSafeJournalRelativePath(rel) {
		return fmt.Errorf("unsafe relative path %q", rel)
	}
	for _, part := range strings.Split(filepath.ToSlash(rel), "/") {
		if strings.EqualFold(part, ".git") || strings.EqualFold(part, ".chronosbox") {
			return fmt.Errorf("protected control path %q", rel)
		}
	}
	return nil
}

// preflightRecovery is deliberately read-only: it checks all backup references
// and all currently existing source parents before recovery removes any target.
func preflightRecovery(source, workspace string, records []journalRecord) error {
	rootInfo, err := os.Lstat(source)
	if err != nil {
		return fmt.Errorf("inspect source root: %w", err)
	}
	if !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("source root is not a real directory")
	}
	backupRoot := filepath.Join(workspace, backupDir)
	hasBackups := false
	for _, record := range records {
		if record.Type != "operation" {
			continue
		}
		if err := validateRelativeRecoveryPath(record.Path); err != nil {
			return err
		}
		if err := validateExistingRecoveryParents(source, record.Path); err != nil {
			return err
		}
		if !record.Existed {
			continue
		}
		hasBackups = true
		clean := filepath.Clean(record.Backup)
		if clean != filepath.Join(backupDir, filepath.Base(clean)) || filepath.Base(clean) == "." {
			return fmt.Errorf("unsafe backup reference %q", record.Backup)
		}
		info, err := os.Lstat(backupRoot)
		if err != nil {
			return fmt.Errorf("inspect backup directory: %w", err)
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("backup directory is not a real directory")
		}
		backup := filepath.Join(workspace, clean)
		backupInfo, err := os.Lstat(backup)
		if err != nil {
			return fmt.Errorf("inspect backup %q: %w", clean, err)
		}
		// A symlink is a valid backed-up object; it is copied as a link, never followed.
		if backupInfo.Mode()&os.ModeSocket != 0 || backupInfo.Mode()&os.ModeNamedPipe != 0 || backupInfo.Mode()&os.ModeDevice != 0 {
			return fmt.Errorf("unsupported backup object type for %q", clean)
		}
	}
	if !hasBackups {
		if _, err := os.Lstat(backupRoot); err == nil {
			info, statErr := os.Lstat(backupRoot)
			if statErr != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("backup directory is unsafe")
			}
		} else if !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

func validateExistingRecoveryParents(root, rel string) error {
	parts := strings.Split(filepath.ToSlash(rel), "/")
	current := root
	for _, part := range parts[:len(parts)-1] {
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("unsafe existing parent directory for %q", rel)
		}
	}
	return nil
}

func syncBackup(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil
	}
	if info.IsDir() {
		entries, err := os.ReadDir(path)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if err := syncBackup(filepath.Join(path, entry.Name())); err != nil {
				return err
			}
		}
		// Flush directory entries after all child objects have been flushed.
		return syncDirectory(path)
	}
	file, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer file.Close()
	return file.Sync()
}
