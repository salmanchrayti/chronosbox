//go:build linux && !race

package isolation

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
)

const landlockTestHelperEnv = "CHRONOSBOX_INTERNAL_LANDLOCK_TEST_HELPER"

type landlockTestResult struct {
	AllowedWrite               bool `json:"allowed_write"`
	OutsideReadDenied          bool `json:"outside_read_denied"`
	OutsideWriteDenied         bool `json:"outside_write_denied"`
	SymlinkWriteDenied         bool `json:"symlink_write_denied"`
	ParentTraversalWriteDenied bool `json:"parent_traversal_write_denied"`
}

func init() {
	if os.Getenv(landlockTestHelperEnv) != "1" {
		return
	}
	root := os.Getenv("CHRONOSBOX_LANDLOCK_ROOT")
	outside := os.Getenv("CHRONOSBOX_LANDLOCK_OUTSIDE")
	symlink := os.Getenv("CHRONOSBOX_LANDLOCK_SYMLINK")
	if err := RestrictToDirectory(root); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(3)
	}

	result := landlockTestResult{}
	result.AllowedWrite = os.WriteFile(filepath.Join(root, "inside.txt"), []byte("allowed"), 0600) == nil
	_, readErr := os.ReadFile(outside)
	result.OutsideReadDenied = isLandlockDenied(readErr)
	writeErr := os.WriteFile(outside, []byte("blocked"), 0600)
	result.OutsideWriteDenied = isLandlockDenied(writeErr)
	symlinkErr := os.WriteFile(symlink, []byte("blocked"), 0600)
	result.SymlinkWriteDenied = isLandlockDenied(symlinkErr)
	traversal := filepath.Join(root, "..", filepath.Base(outside))
	traversalErr := os.WriteFile(traversal, []byte("blocked"), 0600)
	result.ParentTraversalWriteDenied = isLandlockDenied(traversalErr)

	if err := json.NewEncoder(os.Stdout).Encode(result); err != nil {
		os.Exit(4)
	}
	os.Exit(0)
}

func isLandlockDenied(err error) bool {
	return errors.Is(err, syscall.EACCES) || errors.Is(err, syscall.EPERM)
}

// TestLandlockHelper is the re-exec target; init performs the isolated test
// before the testing package starts when the private helper marker is present.
func TestLandlockHelper(t *testing.T) {}

func TestOpenDirectoryWithoutSymlinksRejectsSymlinkPath(t *testing.T) {
	root := t.TempDir()
	alias := root + "-alias"
	if err := os.Symlink(root, alias); err != nil {
		t.Fatal(err)
	}
	fd, err := openDirectoryWithoutSymlinks(alias)
	if err == nil {
		_ = syscall.Close(fd)
		t.Fatal("expected symlink path to be rejected")
	}
}

func TestLandlockRestrictsAccessOutsideAllowedDirectory(t *testing.T) {
	abi, err := LandlockABI()
	if err != nil {
		t.Skipf("Landlock unavailable: %v", err)
	}
	if abi < 8 {
		t.Skipf("Landlock ABI %d does not support thread-synchronized enforcement; ABI 8 is required", abi)
	}

	base := t.TempDir()
	root := filepath.Join(base, "allowed")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(base, "outside.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0600); err != nil {
		t.Fatal(err)
	}
	symlink := filepath.Join(root, "escape-link")
	if err := os.Symlink(outside, symlink); err != nil {
		t.Fatal(err)
	}

	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(executable, "-test.run=^TestLandlockHelper$")
	cmd.Env = append(os.Environ(),
		landlockTestHelperEnv+"=1",
		"CHRONOSBOX_LANDLOCK_ROOT="+root,
		"CHRONOSBOX_LANDLOCK_OUTSIDE="+outside,
		"CHRONOSBOX_LANDLOCK_SYMLINK="+symlink,
	)
	var helperStderr bytes.Buffer
	cmd.Stderr = &helperStderr
	output, err := cmd.Output()
	if err != nil {
		t.Fatalf("Landlock helper failed: %v; stderr=%s; output=%s", err, helperStderr.String(), output)
	}

	var result landlockTestResult
	if err := json.Unmarshal(output, &result); err != nil {
		t.Fatalf("decode helper result: %v; output=%s", err, output)
	}
	if !result.AllowedWrite || !result.OutsideReadDenied ||
		!result.OutsideWriteDenied || !result.SymlinkWriteDenied ||
		!result.ParentTraversalWriteDenied {
		t.Fatalf("Landlock policy did not enforce every expected boundary: %+v", result)
	}
}
