package transaction

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPreviewConflictsClassifiesThreeTrees(t *testing.T) {
	tests := []struct {
		name          string
		changeOurs    bool
		changeTheirs  bool
		oursValue     string
		theirsValue   string
		want          ConflictStatus
	}{
		{
			name: "ours only", changeOurs: true, oursValue: "ours",
			want: ConflictOursOnly,
		},
		{
			name: "theirs only", changeTheirs: true, theirsValue: "theirs",
			want: ConflictTheirsOnly,
		},
		{
			name: "different concurrent edits", changeOurs: true, changeTheirs: true,
			oursValue: "ours", theirsValue: "theirs", want: ConflictConcurrent,
		},
		{
			name: "identical concurrent edits", changeOurs: true, changeTheirs: true,
			oursValue: "same", theirsValue: "same", want: ConflictIdentical,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			source, workspace := filepath.Join(root, "source"), filepath.Join(root, "workspace")
			if err := os.Mkdir(source, 0o755); err != nil {
				t.Fatal(err)
			}
			write(t, source, "file.txt", "base")
			tx, err := Begin(source, workspace)
			if err != nil {
				t.Fatal(err)
			}

			stamp := time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)
			if test.changeOurs {
				write(t, tx.Worktree, "file.txt", test.oursValue)
				if err := os.Chtimes(filepath.Join(tx.Worktree, "file.txt"), stamp, stamp); err != nil {
					t.Fatal(err)
				}
			}
			if test.changeTheirs {
				write(t, source, "file.txt", test.theirsValue)
				if err := os.Chtimes(filepath.Join(source, "file.txt"), stamp, stamp); err != nil {
					t.Fatal(err)
				}
			}

			got, err := tx.PreviewConflicts()
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 1 || got[0].Path != "file.txt" || got[0].Status != test.want {
				t.Fatalf("preview = %#v, want one %s result", got, test.want)
			}

			if test.changeOurs && test.changeTheirs {
				sourceBytes, err := os.ReadFile(filepath.Join(source, "file.txt"))
				if err != nil {
					t.Fatal(err)
				}
				if string(sourceBytes) != test.theirsValue {
					t.Fatalf("preview modified source: %q", sourceBytes)
				}
				workBytes, err := os.ReadFile(filepath.Join(tx.Worktree, "file.txt"))
				if err != nil {
					t.Fatal(err)
				}
				if string(workBytes) != test.oursValue {
					t.Fatalf("preview modified worktree: %q", workBytes)
				}
			}
		})
	}
}

func TestPreviewConflictsDetectsParentChildReplacement(t *testing.T) {
	root := t.TempDir()
	source, workspace := filepath.Join(root, "source"), filepath.Join(root, "workspace")
	if err := os.MkdirAll(filepath.Join(source, "dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, source, "dir/child.txt", "base")
	tx, err := Begin(source, workspace)
	if err != nil {
		t.Fatal(err)
	}
	write(t, tx.Worktree, "dir/child.txt", "staged child")

	if err := os.RemoveAll(filepath.Join(source, "dir")); err != nil {
		t.Fatal(err)
	}
	write(t, source, "dir", "external file")

	got, err := tx.PreviewConflicts()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range got {
		if item.Path == "dir" && item.RelatedPath == "dir/child.txt" && item.Status == ConflictStructural {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing structural conflict in %#v", got)
	}

	sourceBytes, err := os.ReadFile(filepath.Join(source, "dir"))
	if err != nil {
		t.Fatal(err)
	}
	if string(sourceBytes) != "external file" {
		t.Fatalf("source changed: %q", sourceBytes)
	}
	workBytes, err := os.ReadFile(filepath.Join(tx.Worktree, "dir", "child.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(workBytes) != "staged child" {
		t.Fatalf("worktree changed: %q", workBytes)
	}
}

func TestPreviewConflictsRejectsCommittedTransaction(t *testing.T) {
	root := t.TempDir()
	source, workspace := filepath.Join(root, "source"), filepath.Join(root, "workspace")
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
	if _, err := tx.PreviewConflicts(); err == nil {
		t.Fatal("expected committed transaction to be rejected")
	}
}
