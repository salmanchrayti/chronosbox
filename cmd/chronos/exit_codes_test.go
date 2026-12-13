package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestCLIExitStatusContract(t *testing.T) {
	emptyA := filepath.Join(t.TempDir(), "before")
	emptyB := filepath.Join(t.TempDir(), "after")
	if err := os.Mkdir(emptyA, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(emptyB, 0o755); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		args []string
		want int
	}{
		{name: "successful comparison", args: []string{"diff", "--before", emptyA, "--after", emptyB}, want: 0},
		{name: "missing required arguments", args: []string{"diff"}, want: 2},
		{name: "unknown command", args: []string{"not-a-command"}, want: 2},
		{name: "filesystem failure", args: []string{"diff", "--before", filepath.Join(t.TempDir(), "missing"), "--after", emptyB}, want: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := runE2ECLIResult(tt.args...)
			if tt.want == 0 {
				if err != nil {
					t.Fatalf("exit error = %v, want success", err)
				}
				return
			}
			exitErr, ok := err.(*exec.ExitError)
			if !ok {
				t.Fatalf("error = %v, want process exit status %d", err, tt.want)
			}
			if got := exitErr.ExitCode(); got != tt.want {
				t.Fatalf("exit status = %d, want %d", got, tt.want)
			}
		})
	}
}
