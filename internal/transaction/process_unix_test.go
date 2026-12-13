//go:build aix || darwin || dragonfly || freebsd || linux || netbsd || openbsd

package transaction

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestProcessTreeHelper(t *testing.T) {
	switch os.Getenv("CHRONOSBOX_TREE_HELPER") {
	case "child":
		time.Sleep(30 * time.Second)
		return
	case "parent":
		exe, err := os.Executable()
		if err != nil {
			os.Exit(90)
		}
		child := exec.Command(exe, "-test.run=^TestProcessTreeHelper$")
		child.Env = append(environmentWithout("CHRONOSBOX_TREE_HELPER"), "CHRONOSBOX_TREE_HELPER=child")
		if err := child.Start(); err != nil {
			os.Exit(91)
		}
		if err := os.WriteFile(os.Getenv("CHRONOSBOX_CHILD_PID"), []byte(strconv.Itoa(child.Process.Pid)), 0o600); err != nil {
			os.Exit(92)
		}
		time.Sleep(30 * time.Second)
		return
	}
}

func environmentWithout(name string) []string {
	prefix := name + "="
	env := os.Environ()
	filtered := env[:0]
	for _, entry := range env {
		if !strings.HasPrefix(entry, prefix) {
			filtered = append(filtered, entry)
		}
	}
	return filtered
}

func TestRunCancellationStopsProcessGroup(t *testing.T) {
	root := t.TempDir()
	source, workspace := filepath.Join(root, "project"), filepath.Join(root, "tx")
	if err := os.Mkdir(source, 0o755); err != nil {
		t.Fatal(err)
	}
	tx, err := Begin(source, workspace)
	if err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	pidFile := filepath.Join(root, "child.pid")
	t.Setenv("CHRONOSBOX_TREE_HELPER", "parent")
	t.Setenv("CHRONOSBOX_CHILD_PID", pidFile)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- tx.Run(ctx, []string{exe, "-test.run=^TestProcessTreeHelper$"}, false)
	}()

	deadline := time.Now().Add(3 * time.Second)
	var pid int
	for {
		pidBytes, readErr := os.ReadFile(pidFile)
		if readErr == nil {
			pid, err = strconv.Atoi(strings.TrimSpace(string(pidBytes)))
			if err == nil && pid > 0 {
				break
			}
		}
		if time.Now().After(deadline) {
			cancel()
			t.Fatalf("helper did not write a valid descendant PID (contents %q, read error %v, parse error %v)", pidBytes, readErr, err)
		}
		time.Sleep(10 * time.Millisecond)
	}

	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected cancellation error")
		}
	case <-time.After(6 * time.Second):
		t.Fatal("process group did not stop")
	}
	deadline = time.Now().Add(2 * time.Second)
	for {
		err := syscall.Kill(pid, 0)
		if err == syscall.ESRCH {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("descendant process %d still exists (probe: %v)", pid, err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
