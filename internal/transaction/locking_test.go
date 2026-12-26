package transaction

import (
	"os"
	"os/exec"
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

func TestLockProcessHelper(t *testing.T) {
	if os.Getenv("CHRONOSBOX_LOCK_HELPER") != "1" {
		return
	}
	locks, err := acquireTransactionLocks(os.Getenv("CHRONOSBOX_LOCK_SOURCE"), os.Getenv("CHRONOSBOX_LOCK_WORKSPACE"))
	if err != nil {
		t.Fatal(err)
	}
	defer locks.Close()
	if err := os.WriteFile(os.Getenv("CHRONOSBOX_LOCK_READY"), []byte("ready"), 0o600); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Hour)
}

func TestTransactionLocksSerializeAcrossProcessesAndReleaseOnExit(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	workspace := filepath.Join(root, "workspace")
	if err := os.Mkdir(source, 0o700); err != nil {
		t.Fatal(err)
	}

	startHelper := func(ready string) *exec.Cmd {
		t.Helper()
		cmd := exec.Command(os.Args[0], "-test.run=^TestLockProcessHelper$")
		cmd.Env = append(os.Environ(),
			"CHRONOSBOX_LOCK_HELPER=1",
			"CHRONOSBOX_LOCK_SOURCE="+source,
			"CHRONOSBOX_LOCK_WORKSPACE="+workspace,
			"CHRONOSBOX_LOCK_READY="+ready,
		)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		return cmd
	}
	waitReady := func(cmd *exec.Cmd, ready string) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if _, err := os.Stat(ready); err == nil {
				return
			}
			if cmd.ProcessState != nil {
				t.Fatalf("lock helper exited before acquiring lock")
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for lock helper %q", ready)
	}
	stop := func(cmd *exec.Cmd) {
		t.Helper()
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}

	firstReady := filepath.Join(root, "first.ready")
	secondReady := filepath.Join(root, "second.ready")
	first := startHelper(firstReady)
	defer stop(first)
	waitReady(first, firstReady)

	second := startHelper(secondReady)
	defer stop(second)
	time.Sleep(200 * time.Millisecond)
	if _, err := os.Stat(secondReady); err == nil {
		t.Fatal("second process acquired a lock while the first process held it")
	}

	stop(first)
	waitReady(second, secondReady)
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

func TestTransactionLocksRejectOverlappingResources(t *testing.T) {
	root := t.TempDir()
	if _, err := acquireTransactionLocks(root, filepath.Join(root, "workspace")); err == nil {
		t.Fatal("expected overlapping source and workspace resources to be rejected")
	}
}
