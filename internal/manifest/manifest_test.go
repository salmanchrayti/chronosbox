package manifest

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func makeTree(t *testing.T, root string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("ChronosBox\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "docs", "guide.txt"), []byte("manifest format\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	stamp := time.Unix(1700000000, 123456789)
	for _, name := range []string{filepath.Join(root, "README.md"), filepath.Join(root, "docs", "guide.txt"), filepath.Join(root, "docs")} {
		if err := os.Chtimes(name, stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCreateIsDeterministicAndRoundTrips(t *testing.T) {
	rootA := t.TempDir()
	rootB := t.TempDir()
	makeTree(t, rootA)
	makeTree(t, rootB)

	first, err := Create(rootA)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Create(rootB)
	if err != nil {
		t.Fatal(err)
	}
	if first.RootSHA256 != second.RootSHA256 {
		t.Fatalf("identical trees have different roots: %s != %s", first.RootSHA256, second.RootSHA256)
	}
	if len(first.Entries) != 3 {
		t.Fatalf("got %d entries, want 3", len(first.Entries))
	}
	if first.Entries[0].Path != "README.md" || first.Entries[1].Path != "docs" || first.Entries[2].Path != "docs/guide.txt" {
		t.Fatalf("entries are not bytewise sorted: %#v", first.Entries)
	}
	if first.Entries[0].Size == nil || *first.Entries[0].Size != int64(len("ChronosBox\n")) {
		t.Fatalf("regular-file size was not recorded: %#v", first.Entries[0])
	}

	encoded, err := Marshal(first)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasSuffix(encoded, []byte("\n")) || bytes.HasSuffix(encoded, []byte("\n\n")) {
		t.Fatal("canonical JSON must have exactly one trailing newline")
	}
	compact, err := json.Marshal(first)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := Parse(compact)
	if err != nil {
		t.Fatalf("parse compact JSON: %v", err)
	}
	roundTrip, err := Marshal(parsed)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(encoded, roundTrip) {
		t.Fatal("canonical serialization changed after parse")
	}
	if err := VerifyTree(rootA, parsed); err != nil {
		t.Fatalf("verify unchanged tree: %v", err)
	}
}

func TestVerifyTreeDetectsContentChange(t *testing.T) {
	root := t.TempDir()
	makeTree(t, root)
	m, err := Create(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := VerifyTree(root, m); err == nil {
		t.Fatal("VerifyTree accepted a changed file")
	}
}

func TestScanHonorsIgnoreAndControlDirectories(t *testing.T) {
	root := t.TempDir()
	makeTree(t, root)
	if err := os.Mkdir(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".git", "config"), []byte("ignored"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, ".chronosbox"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".chronosbox", "state"), []byte("ignored"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".chronosignore"), []byte("*.tmp\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "discard.tmp"), []byte("ignored"), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := Create(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range m.Entries {
		if strings.Contains(entry.Path, ".git/") || strings.Contains(entry.Path, ".chronosbox/") || entry.Path == "discard.tmp" {
			t.Fatalf("excluded path appeared in manifest: %q", entry.Path)
		}
	}
	foundIgnoreFile := false
	for _, entry := range m.Entries {
		if entry.Path == ".chronosignore" {
			foundIgnoreFile = true
		}
	}
	if !foundIgnoreFile {
		t.Fatal(".chronosignore itself must be included")
	}
}

func TestParseRejectsUnknownFieldsAndTrailingJSON(t *testing.T) {
	root := t.TempDir()
	makeTree(t, root)
	m, err := Create(root)
	if err != nil {
		t.Fatal(err)
	}
	valid, err := Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	unknown := bytes.Replace(valid, []byte("\"version\": 1"), []byte("\"version\": 1,\n  \"unexpected\": true"), 1)
	if _, err := Parse(unknown); err == nil {
		t.Fatal("Parse accepted an unknown top-level field")
	}
	if _, err := Parse(append(valid, []byte("{}")...)); err == nil {
		t.Fatal("Parse accepted trailing JSON")
	}
}

func TestValidateRejectsUnsafeAndUnsortedPaths(t *testing.T) {
	modTime := int64(1)
	size := int64(0)
	entry := Entry{Path: "../escape", Kind: kindFile, Mode: 0o644, Size: &size, ModTimeUnixNano: &modTime, SHA256: strings.Repeat("0", 64)}
	m := &Manifest{Version: Version, HashAlgorithm: HashAlgorithm, Entries: []Entry{entry}}
	if err := m.Seal(); err == nil {
		t.Fatal("Seal accepted a traversal path")
	}

	entry.Path = "z"
	entry2 := entry
	entry2.Path = "a"
	m.Entries = []Entry{entry, entry2}
	if err := m.Seal(); err == nil {
		t.Fatal("Seal accepted unsorted entries")
	}
}

func TestValidateRejectsDigestTampering(t *testing.T) {
	root := t.TempDir()
	makeTree(t, root)
	m, err := Create(root)
	if err != nil {
		t.Fatal(err)
	}
	m.RootSHA256 = strings.Repeat("0", 64)
	if err := m.Validate(); err == nil {
		t.Fatal("Validate accepted a modified root digest")
	}
}
