//go:build windows

package transaction

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"
)

const (
	processSynchronize = 0x00100000
	waitObject0        = 0x00000000
	waitTimeout        = 0x00000102
)

var (
	procOpenProcessForJobTest = syscall.NewLazyDLL("kernel32.dll").NewProc("OpenProcess")
	procWaitForJobTest        = syscall.NewLazyDLL("kernel32.dll").NewProc("WaitForSingleObject")
)

func TestWindowsJobTreeHelper(t *testing.T) {
	switch os.Getenv("CHRONOSBOX_WINDOWS_TREE_HELPER") {
	case "child":
		time.Sleep(30 * time.Second)
		return
	case "parent":
		// Let the supervisor assign this process to its job before it
		// creates a descendant; the descendant should inherit job membership.
		time.Sleep(300 * time.Millisecond)
		exe, err := os.Executable()
		if err != nil {
			os.Exit(90)
		}
		child := exec.Command(exe, "-test.run=^TestWindowsJobTreeHelper$")
		child.Env = append(os.Environ(), "CHRONOSBOX_WINDOWS_TREE_HELPER=child")
		if err := child.Start(); err != nil {
			os.Exit(91)
		}
		if err := os.WriteFile(os.Getenv("CHRONOSBOX_WINDOWS_CHILD_PID"), []byte(strconv.Itoa(child.Process.Pid)), 0o600); err != nil {
			os.Exit(92)
		}
		time.Sleep(30 * time.Second)
		return
	}
}

func TestWindowsJobObjectStopsDescendants(t *testing.T) {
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
	t.Setenv("CHRONOSBOX_WINDOWS_TREE_HELPER", "parent")
	t.Setenv("CHRONOSBOX_WINDOWS_CHILD_PID", pidFile)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- tx.Run(ctx, []string{exe, "-test.run=^TestWindowsJobTreeHelper$"}, false) }()

	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(pidFile); err == nil {
			break
		}
		if time.Now().After(deadline) {
			cancel()
			t.Fatal("helper did not start descendant")
		}
		time.Sleep(10 * time.Millisecond)
	}
	data, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.ParseUint(string(data), 10, 32)
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected cancellation error")
		}
	case <-time.After(8 * time.Second):
		t.Fatal("job did not terminate the parent process")
	}

	deadline = time.Now().Add(3 * time.Second)
	for {
		handle, _, _ := procOpenProcessForJobTest.Call(processSynchronize, 0, uintptr(pid))
		if handle == 0 {
			return
		}
		state, _, _ := procWaitForJobTest.Call(handle, 0)
		_, _, _ = syscall.NewLazyDLL("kernel32.dll").NewProc("CloseHandle").Call(handle)
		if state == waitObject0 {
			return
		}
		if state != waitTimeout {
			t.Fatalf("unexpected process wait result: %#x", state)
		}
		if time.Now().After(deadline) {
			t.Fatalf("descendant process %d is still running", pid)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
