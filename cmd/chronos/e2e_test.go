package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

var chronosBinary string

func TestMain(m *testing.M) {
	// The helper process is launched from the transaction worktree, not the
	// module root. It must run its selected test without trying to rebuild CLI.
	if os.Getenv("CHRONOSBOX_E2E_HELPER") == "1" {
		os.Exit(m.Run())
	}

	buildDir, err := os.MkdirTemp("", "chronosbox-e2e-build-*")
	if err != nil {
		fmt.Fprintln(os.Stderr, "create build directory:", err)
		os.Exit(1)
	}
	defer os.RemoveAll(buildDir)

	chronosBinary = filepath.Join(buildDir, "chronos")
	if runtime.GOOS == "windows" {
		chronosBinary += ".exe"
	}

	build := exec.Command("go", "build", "-o", chronosBinary, ".")
	output, err := build.CombinedOutput()
	if err != nil {
		fmt.Fprintf(os.Stderr, "build chronos CLI: %v\n%s", err, output)
		os.Exit(1)
	}

	exitCode := m.Run()
	_ = os.RemoveAll(buildDir)
	os.Exit(exitCode)
}

func TestE2ECommandHelper(t *testing.T) {
	if os.Getenv("CHRONOSBOX_E2E_HELPER") != "1" {
		return
	}
	if err := os.WriteFile("command-output.txt", []byte("command ran in worktree"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestE2ECommitWorkflow(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "project")
	workspace := filepath.Join(root, "transaction")
	if err := os.Mkdir(source, 0o755); err != nil {
		t.Fatal(err)
	}
	writeE2EFile(t, source, "edit.txt", "before")
	writeE2EFile(t, source, "remove.txt", "remove me")

	runE2ECLI(t, "begin", "--source", source, "--workspace", workspace)

	writeE2EFile(t, filepath.Join(workspace, "worktree"), "edit.txt", "after")
	writeE2EFile(t, filepath.Join(workspace, "worktree"), "nested/new.txt", "new file")

	if err := os.Remove(filepath.Join(workspace, "worktree", "remove.txt")); err != nil {
		t.Fatal(err)
	}

	t.Setenv("CHRONOSBOX_E2E_HELPER", "1")
	testBinary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	runE2ECLI(t, "run", "--workspace", workspace, "--", testBinary, "-test.run=^TestE2ECommandHelper$")

	diff := runE2ECLI(t, "tx-diff", "--workspace", workspace)
	for _, expected := range []string{
		"modified edit.txt",
		"deleted  remove.txt",
		"added    command-output.txt",
		"added    nested/new.txt",
	} {
		if !strings.Contains(diff, expected) {
			t.Errorf("transaction diff does not contain %q:\n%s", expected, diff)
		}
	}

	runE2ECLI(t, "commit", "--workspace", workspace)

	assertE2EFile(t, source, "edit.txt", "after")
	assertE2EFile(t, source, "nested/new.txt", "new file")
	assertE2EFile(t, source, "command-output.txt", "command ran in worktree")
	if _, err := os.Lstat(filepath.Join(source, "remove.txt")); !os.IsNotExist(err) {
		t.Fatalf("deleted source file still exists (err = %v)", err)
	}

	if _, err := runE2ECLIResult("tx-diff", "--workspace", workspace); err == nil {
		t.Fatal("expected diff on a committed transaction to fail")
	}
}

func TestE2ERollbackWorkflow(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "project")
	workspace := filepath.Join(root, "transaction")
	if err := os.Mkdir(source, 0o755); err != nil {
		t.Fatal(err)
	}
	writeE2EFile(t, source, "keep.txt", "original")

	runE2ECLI(t, "begin", "--source", source, "--workspace", workspace)
	writeE2EFile(t, filepath.Join(workspace, "worktree"), "keep.txt", "staged change")
	writeE2EFile(t, filepath.Join(workspace, "worktree"), "new.txt", "staged addition")
	runE2ECLI(t, "rollback", "--workspace", workspace)

	assertE2EFile(t, source, "keep.txt", "original")
	if _, err := os.Lstat(filepath.Join(source, "new.txt")); !os.IsNotExist(err) {
		t.Fatalf("rollback leaked staged file into source (err = %v)", err)
	}
	if _, err := os.Lstat(workspace); !os.IsNotExist(err) {
		t.Fatalf("rollback did not remove workspace (err = %v)", err)
	}
}

func TestE2ECommitRejectsSourceConflict(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "project")
	workspace := filepath.Join(root, "transaction")
	if err := os.Mkdir(source, 0o755); err != nil {
		t.Fatal(err)
	}
	writeE2EFile(t, source, "shared.txt", "baseline")

	runE2ECLI(t, "begin", "--source", source, "--workspace", workspace)
	writeE2EFile(t, filepath.Join(workspace, "worktree"), "shared.txt", "staged")
	writeE2EFile(t, source, "shared.txt", "external update")

	output, err := runE2ECLIResult("commit", "--workspace", workspace)
	if err == nil {
		t.Fatalf("commit unexpectedly succeeded despite source conflict:\n%s", output)
	}
	if !strings.Contains(output, "source changed since transaction began") {
		t.Fatalf("unexpected conflict error: %s", output)
	}
	assertE2EFile(t, source, "shared.txt", "external update")
}

func runE2ECLI(t *testing.T, args ...string) string {
	t.Helper()
	output, err := runE2ECLIResult(args...)
	if err != nil {
		t.Fatalf("chronos %s failed: %v\n%s", strings.Join(args, " "), err, output)
	}
	return output
}

func runE2ECLIResult(args ...string) (string, error) {
	cmd := exec.Command(chronosBinary, args...)
	output, err := cmd.CombinedOutput()
	return string(output), err
}

func writeE2EFile(t *testing.T, root, name, value string) {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(value), 0o644); err != nil {
		t.Fatal(err)
	}
}

func assertE2EFile(t *testing.T, root, name, want string) {
	t.Helper()
	got, err := os.ReadFile(filepath.Join(root, name))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("%s = %q, want %q", name, got, want)
	}
}
