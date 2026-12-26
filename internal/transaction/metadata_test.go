package transaction

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestBeginWritesVersionedTransactionIdentityAndTimestamps(t *testing.T) {
	root := t.TempDir()
	source, workspace := filepath.Join(root, "project"), filepath.Join(root, "tx")
	if err := os.Mkdir(source, 0o755); err != nil {
		t.Fatal(err)
	}

	tx, err := Begin(source, workspace)
	if err != nil {
		t.Fatal(err)
	}
	if tx.Metadata.Version != metadataVersion {
		t.Fatalf("metadata version = %d, want %d", tx.Metadata.Version, metadataVersion)
	}
	if len(tx.Metadata.ID) != 32 {
		t.Fatalf("transaction ID has length %d, want 32", len(tx.Metadata.ID))
	}
	if tx.Metadata.CreatedAt.IsZero() || tx.Metadata.UpdatedAt.IsZero() {
		t.Fatal("transaction timestamps must be populated")
	}
	if tx.Metadata.UpdatedAt.Before(tx.Metadata.CreatedAt) {
		t.Fatal("updated_at precedes created_at")
	}

	opened, err := Open(workspace)
	if err != nil {
		t.Fatal(err)
	}
	if opened.Metadata.ID != tx.Metadata.ID {
		t.Fatalf("reopened ID = %q, want stable ID %q", opened.Metadata.ID, tx.Metadata.ID)
	}
	if !opened.Metadata.CreatedAt.Equal(tx.Metadata.CreatedAt) {
		t.Fatal("created_at changed after reopening")
	}
}

func TestCommitRecordsCommittedTimestamp(t *testing.T) {
	root := t.TempDir()
	source, workspace := filepath.Join(root, "project"), filepath.Join(root, "tx")
	if err := os.Mkdir(source, 0o755); err != nil {
		t.Fatal(err)
	}
	tx, err := Begin(source, workspace)
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if tx.Metadata.State != committed || tx.Metadata.CommittedAt == nil {
		t.Fatalf("commit metadata = %#v", tx.Metadata)
	}
	if tx.Metadata.CommittedAt.Before(tx.Metadata.CreatedAt) ||
		tx.Metadata.CommittedAt.After(tx.Metadata.UpdatedAt) {
		t.Fatalf("invalid commit timestamps: %#v", tx.Metadata)
	}
	if err := validateMetadata(tx.Metadata); err != nil {
		t.Fatalf("committed metadata is invalid: %v", err)
	}
}

func TestOpenMigratesLegacyMetadata(t *testing.T) {
	workspace := t.TempDir()
	legacyPath := filepath.Join(workspace, stateFile)
	legacy := []byte("{\"source\":\"/tmp/project\",\"state\":\"active\"}")
	if err := os.WriteFile(legacyPath, legacy, 0o600); err != nil {
		t.Fatal(err)
	}
	legacyCreated := time.Date(2023, 4, 5, 6, 7, 8, 0, time.UTC)
	if err := os.Chtimes(legacyPath, legacyCreated, legacyCreated); err != nil {
		t.Fatal(err)
	}

	tx, err := Open(workspace)
	if err != nil {
		t.Fatal(err)
	}
	if tx.Metadata.Version != metadataVersion || len(tx.Metadata.ID) != 32 {
		t.Fatalf("legacy metadata was not migrated: %#v", tx.Metadata)
	}
	if !tx.Metadata.CreatedAt.Equal(legacyCreated) {
		t.Fatalf("legacy created_at = %s, want metadata file time %s", tx.Metadata.CreatedAt, legacyCreated)
	}
	if tx.Metadata.UpdatedAt.IsZero() {
		t.Fatal("migration did not set updated_at")
	}

	data, err := os.ReadFile(legacyPath)
	if err != nil {
		t.Fatal(err)
	}
	var persisted Metadata
	if err := json.Unmarshal(data, &persisted); err != nil {
		t.Fatal(err)
	}
	if persisted.Version != metadataVersion || persisted.ID != tx.Metadata.ID {
		t.Fatalf("migrated metadata was not persisted: %#v", persisted)
	}
}

func TestOpenRejectsUnknownMetadataVersion(t *testing.T) {
	workspace := t.TempDir()
	data := []byte("{\"version\":99,\"id\":\"0123456789abcdef0123456789abcdef\",\"source\":\"/tmp/project\",\"state\":\"active\"}")
	if err := os.WriteFile(filepath.Join(workspace, stateFile), data, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(workspace); err == nil {
		t.Fatal("expected unknown metadata version to be rejected")
	}
}

type shortWriter struct{}

func (shortWriter) Write([]byte) (int, error) { return 0, nil }

func TestWriteAllRejectsZeroLengthWrite(t *testing.T) {
	err := writeAll(shortWriter{}, []byte("metadata"))
	if !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("writeAll error = %v, want io.ErrShortWrite", err)
	}
}
