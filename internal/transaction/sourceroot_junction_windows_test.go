//go:build windows

package transaction

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestSourceRootRemoveAllRejectsJunctionEscape(t *testing.T) {
	src, dir, outside := newSourceRootFixture(t)

	victim := filepath.Join(outside, "victim.txt")
	if err := os.WriteFile(victim, []byte("must survive"), 0600); err != nil {
		t.Fatal(err)
	}

	tree := filepath.Join(dir, "tree")
	if err := os.Mkdir(tree, 0700); err != nil {
		t.Fatal(err)
	}

	junction := filepath.Join(tree, "pivot")
	cmd := exec.Command("cmd.exe", "/d", "/c", "mklink", "/J", junction, outside)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Skipf("cannot create junction: %v: %s", err, output)
	}

	removeErr := src.removeAll("tree")

	got, readErr := os.ReadFile(victim)
	if readErr != nil {
		t.Fatalf("outside victim was affected: %v (remove error: %v)", readErr, removeErr)
	}
	if string(got) != "must survive" {
		t.Fatalf("outside victim content changed: %q", got)
	}
}
