package transaction

import (
	"encoding/json"
	"fmt"
	"os"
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
func appendJournal(root string, record journalRecord) error {
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	file, err := os.OpenFile(filepath.Join(root, journalFile), os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	originalSize := info.Size()
	data = append(data, '\n')
	for len(data) > 0 {
		n, writeErr := file.Write(data)
		if writeErr != nil {
			_ = file.Truncate(originalSize)
			_ = file.Sync()
			return writeErr
		}
		if n == 0 {
			_ = file.Truncate(originalSize)
			_ = file.Sync()
			return fmt.Errorf("short write to recovery journal")
		}
		data = data[n:]
	}
	if err := file.Sync(); err != nil {
		_ = file.Truncate(originalSize)
		_ = file.Sync()
		return err
	}
	return nil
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
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			return nil, fmt.Errorf("decode recovery journal: %w", err)
		}
		records = append(records, record)
	}
	return records, nil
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
	if afterBackupRemoval != nil {
		if err := afterBackupRemoval(); err != nil {
			return err
		}
	}
	if err := os.Remove(filepath.Join(root, journalFile)); err != nil && !os.IsNotExist(err) {
		return err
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

	committedMarker := false
	rolledBackMarker := false
	for _, record := range records {
		switch record.Type {
		case "operation":
			// Applied operations are restored below in reverse order.
		case "committed":
			committedMarker = true
		case "rolled_back":
			rolledBackMarker = true
		default:
			return fmt.Errorf("unknown recovery journal record %q", record.Type)
		}
	}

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

	restored := 0
	for i := len(records) - 1; i >= 0; i-- {
		record := records[i]
		if record.Type != "operation" {
			continue
		}
		for _, part := range strings.Split(filepath.ToSlash(record.Path), "/") {
			if part == ".git" || part == ".chronosbox" {
				return fmt.Errorf("refusing to recover protected control path %q", record.Path)
			}
		}
		target, err := safeTarget(tx.Metadata.Source, record.Path)
		if err != nil {
			return fmt.Errorf("unsafe path in recovery journal: %w", err)
		}
		if err := os.RemoveAll(target); err != nil {
			return fmt.Errorf("remove partially applied path %q: %w", record.Path, err)
		}
		if record.Existed {
			cleanBackup := filepath.Clean(record.Backup)
			if cleanBackup != filepath.Join(backupDir, filepath.Base(cleanBackup)) ||
				!strings.HasPrefix(filepath.ToSlash(cleanBackup), backupDir+"/") {
				return fmt.Errorf("unsafe backup path in recovery journal: %q", record.Backup)
			}
			backupRoot := filepath.Join(tx.Root, backupDir)
			rootInfo, err := os.Lstat(backupRoot)
			if err != nil || !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("recovery backup directory is missing or unsafe")
			}
			backup := filepath.Join(tx.Root, cleanBackup)
			info, err := os.Lstat(backup)
			if err != nil {
				return fmt.Errorf("inspect recovery backup for %q: %w", record.Path, err)
			}
			if err := ensureSafeRecoveryParents(tx.Metadata.Source, record.Path); err != nil {
				return err
			}
			if err := copyObject(backup, target, info); err != nil {
				return fmt.Errorf("restore %q: %w", record.Path, err)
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

func ensureSafeRecoveryParents(root, rel string) error {
	parts := strings.Split(filepath.ToSlash(rel), "/")
	current := root
	for _, part := range parts[:len(parts)-1] {
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if err != nil {
			if os.IsNotExist(err) {
				if err := os.Mkdir(current, 0o700); err != nil {
					return err
				}
				continue
			}
			return err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("unsafe parent directory while recovering %q", rel)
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
		// Directory-handle Sync is not supported consistently on Windows.
		// Regular backup files are flushed individually above.
		return nil
	}
	file, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer file.Close()
	return file.Sync()
}
