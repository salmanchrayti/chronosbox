package transaction

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestResourceIdentityCanonicalizesRelativeAndSymlinkPaths(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "source")
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "alias")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	absolute, err := resourceIdentity(target)
	if err != nil {
		t.Fatal(err)
	}
	aliased, err := resourceIdentity(link)
	if err != nil {
		t.Fatal(err)
	}
	if absolute != aliased {
		t.Fatalf("symlink alias identity %q differs from target %q", aliased, absolute)
	}
}

func TestTransactionLocksSerializeSameResources(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	workspace := filepath.Join(root, "workspace")
	if err := os.Mkdir(source, 0o700); err != nil {
		t.Fatal(err)
	}

	first, err := acquireTransactionLocks(source, workspace)
	if err != nil {
		t.Fatal(err)
	}
	acquired := make(chan *heldLocks, 1)
	failed := make(chan error, 1)
	go func() {
		second, err := acquireTransactionLocks(source, workspace)
		if err != nil {
			failed <- err
			return
		}
		acquired <- second
	}()
	select {
	case second := <-acquired:
		_ = second.Close()
		_ = first.Close()
		t.Fatal("second lock acquisition was not serialized")
	case err := <-failed:
		_ = first.Close()
		t.Fatalf("second lock acquisition failed: %v", err)
	case <-time.After(150 * time.Millisecond):
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case second := <-acquired:
		if err := second.Close(); err != nil {
			t.Fatal(err)
		}
	case err := <-failed:
		t.Fatalf("second lock acquisition failed after release: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("second lock acquisition did not proceed after release")
	}
}

func TestTransactionLocksAllowIndependentSources(t *testing.T) {
	root := t.TempDir()
	sourceA, sourceB := filepath.Join(root, "a"), filepath.Join(root, "b")
	workspaceA, workspaceB := filepath.Join(root, "tx-a"), filepath.Join(root, "tx-b")
	for _, path := range []string{sourceA, sourceB} {
		if err := os.Mkdir(path, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	first, err := acquireTransactionLocks(sourceA, workspaceA)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	second, err := acquireTransactionLocks(sourceB, workspaceB)
	if err != nil {
		t.Fatalf("independent source lock blocked: %v", err)
	}
	defer second.Close()
}
