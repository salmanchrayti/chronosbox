package transaction

import (
	"os"
	"path/filepath"
	"testing"
)

func TestValidateJournalRecords(t *testing.T) {
	tests := []struct {
		name    string
		records []journalRecord
		wantErr bool
	}{
		{name: "empty journal after begin interruption"},
		{name: "operation with existing backup", records: []journalRecord{{Type: "operation", Path: "file.txt", Backup: backupDir + "/000000", Existed: true}}},
		{name: "operation for new path", records: []journalRecord{{Type: "operation", Path: "new.txt"}}},
		{name: "committed terminal", records: []journalRecord{{Type: "operation", Path: "file.txt"}, {Type: "committed"}}},
		{name: "rolled back terminal", records: []journalRecord{{Type: "operation", Path: "file.txt"}, {Type: "rolled_back"}}},
		{name: "committed marker only", records: []journalRecord{{Type: "committed"}}},
		{name: "unknown record", records: []journalRecord{{Type: "unknown"}}, wantErr: true},
		{name: "operation after terminal", records: []journalRecord{{Type: "committed"}, {Type: "operation", Path: "file.txt"}}, wantErr: true},
		{name: "duplicate terminal", records: []journalRecord{{Type: "committed"}, {Type: "committed"}}, wantErr: true},
		{name: "both terminal states", records: []journalRecord{{Type: "committed"}, {Type: "rolled_back"}}, wantErr: true},
		{name: "empty operation path", records: []journalRecord{{Type: "operation"}}, wantErr: true},
		{name: "traversal operation path", records: []journalRecord{{Type: "operation", Path: "../outside"}}, wantErr: true},
		{name: "absolute operation path", records: []journalRecord{{Type: "operation", Path: "/outside"}}, wantErr: true},
		{name: "drive-qualified operation path", records: []journalRecord{{Type: "operation", Path: "C:/outside"}}, wantErr: true},
		{name: "drive-relative operation path", records: []journalRecord{{Type: "operation", Path: "C:outside"}}, wantErr: true},
		{name: "UNC operation path", records: []journalRecord{{Type: "operation", Path: "//server/share/outside"}}, wantErr: true},
		{name: "duplicate operation path", records: []journalRecord{{Type: "operation", Path: "file.txt"}, {Type: "operation", Path: "file.txt"}}, wantErr: true},
		{name: "protected control path", records: []journalRecord{{Type: "operation", Path: ".git/config"}}, wantErr: true},
		{name: "case-insensitive protected control path", records: []journalRecord{{Type: "operation", Path: "nested/.GIT/config"}}, wantErr: true},
		{name: "duplicate backup path", records: []journalRecord{{Type: "operation", Path: "a.txt", Backup: backupDir + "/000000", Existed: true}, {Type: "operation", Path: "b.txt", Backup: backupDir + "/000000", Existed: true}}, wantErr: true},
		{name: "existing path without backup", records: []journalRecord{{Type: "operation", Path: "file.txt", Existed: true}}, wantErr: true},
		{name: "new path with backup", records: []journalRecord{{Type: "operation", Path: "file.txt", Backup: backupDir + "/000000"}}, wantErr: true},
		{name: "backup traversal", records: []journalRecord{{Type: "operation", Path: "file.txt", Backup: backupDir + "/../outside", Existed: true}}, wantErr: true},
		{name: "terminal with operation fields", records: []journalRecord{{Type: "committed", Path: "file.txt"}}, wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateJournalRecords(test.records)
			if (err != nil) != test.wantErr {
				t.Fatalf("validateJournalRecords() error = %v, wantErr %v", err, test.wantErr)
			}
		})
	}
}

func TestRecoverRejectsInvalidJournalBeforeChangingSource(t *testing.T) {
	root := t.TempDir()
	source, workspace := filepath.Join(root, "project"), filepath.Join(root, "tx")
	if err := os.Mkdir(source, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, source, "file.txt", "current")
	if _, err := Begin(source, workspace); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, journalFile), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := appendJournal(workspace, journalRecord{Type: "operation", Path: "file.txt"}); err != nil {
		t.Fatal(err)
	}
	if err := appendJournal(workspace, journalRecord{Type: "committed"}); err != nil {
		t.Fatal(err)
	}
	if err := appendJournal(workspace, journalRecord{Type: "operation", Path: "other.txt"}); err != nil {
		t.Fatal(err)
	}
	if err := Recover(workspace); err == nil {
		t.Fatal("Recover accepted a journal containing a record after its terminal marker")
	}
	got, err := os.ReadFile(filepath.Join(source, "file.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "current" {
		t.Fatalf("source was modified during rejected recovery: %q", got)
	}
}

func FuzzReadAndValidateJournal(f *testing.F) {
	f.Add([]byte("{\"type\":\"committed\"}\n"))
	f.Add([]byte("{\"type\":\"operation\",\"path\":\"file.txt\"}\n"))
	f.Add([]byte("{\"type\":\"operation\",\"path\":\"../escape\"}\n"))
	f.Add([]byte("{\"type\":"))
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, data []byte) {
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, journalFile), data, 0o600); err != nil {
			t.Fatal(err)
		}
		records, err := readJournal(root)
		if err == nil {
			_ = validateJournalRecords(records)
		}
	})
}

func TestReadJournalRejectsUnknownFieldsAndTrailingJSON(t *testing.T) {
	for name, data := range map[string]string{
		"unknown field": `{"type":"committed","unexpected":true}` + "\n",
		"trailing JSON": `{"type":"committed"} {"type":"rolled_back"}` + "\n",
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			if err := os.WriteFile(filepath.Join(root, journalFile), []byte(data), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := readJournal(root); err == nil {
				t.Fatal("readJournal accepted malformed or unknown journal data")
			}
		})
	}
}

func TestRecoverPreflightMissingBackupPreservesSource(t *testing.T) {
	root := t.TempDir()
	source, workspace := filepath.Join(root, "project"), filepath.Join(root, "tx")
	if err := os.Mkdir(source, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, source, "file.txt", "must-survive")
	if _, err := Begin(source, workspace); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(workspace, backupDir), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, journalFile), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := appendJournal(workspace, journalRecord{Type: "operation", Path: "file.txt", Backup: backupDir + "/000000", Existed: true}); err != nil {
		t.Fatal(err)
	}
	if err := Recover(workspace); err == nil {
		t.Fatal("Recover accepted a missing referenced backup")
	}
	got, err := os.ReadFile(filepath.Join(source, "file.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "must-survive" {
		t.Fatalf("source changed before preflight completed: %q", got)
	}
}

func TestRecoverPreflightRejectsSymlinkParentBeforeMutation(t *testing.T) {
	root := t.TempDir()
	source, outside, workspace := filepath.Join(root, "project"), filepath.Join(root, "outside"), filepath.Join(root, "tx")
	if err := os.Mkdir(source, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, outside, "keep.txt", "outside")
	if _, err := Begin(source, workspace); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(source, "linked")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := os.Mkdir(filepath.Join(workspace, backupDir), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, journalFile), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := appendJournal(workspace, journalRecord{Type: "operation", Path: "linked/keep.txt"}); err != nil {
		t.Fatal(err)
	}
	if err := Recover(workspace); err == nil {
		t.Fatal("Recover accepted a symlink parent")
	}
	got, err := os.ReadFile(filepath.Join(outside, "keep.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "outside" {
		t.Fatalf("outside file changed: %q", got)
	}
}

type injectedJournalFile struct {
	info      os.FileInfo
	writeN    int
	writeErr  error
	syncErr   error
	closeErr  error
	closed    bool
	truncated bool
}

func (f *injectedJournalFile) Write(p []byte) (int, error) {
	if f.writeErr != nil {
		return 0, f.writeErr
	}
	if f.writeN >= 0 && f.writeN < len(p) {
		return f.writeN, nil
	}
	return len(p), nil
}
func (f *injectedJournalFile) Stat() (os.FileInfo, error) { return f.info, nil }
func (f *injectedJournalFile) Truncate(int64) error       { f.truncated = true; return nil }
func (f *injectedJournalFile) Sync() error                { return f.syncErr }
func (f *injectedJournalFile) Close() error               { f.closed = true; return f.closeErr }

func TestAppendJournalInjectsWriteSyncAndCloseFailures(t *testing.T) {
	info, err := os.Stat(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		file *injectedJournalFile
	}{
		{name: "short write", file: &injectedJournalFile{info: info, writeN: 0}},
		{name: "write error", file: &injectedJournalFile{info: info, writeN: -1, writeErr: os.ErrPermission}},
		{name: "sync error", file: &injectedJournalFile{info: info, writeN: -1, syncErr: os.ErrPermission}},
		{name: "close error", file: &injectedJournalFile{info: info, writeN: -1, closeErr: os.ErrPermission}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := appendJournalToFile(tt.file, journalRecord{Type: "committed"})
			if err == nil {
				t.Fatal("expected injected persistence failure")
			}
			if !tt.file.closed {
				t.Fatal("journal file was not closed")
			}
			if tt.name != "close error" && !tt.file.truncated {
				t.Fatal("failed append was not truncated")
			}
		})
	}
}
