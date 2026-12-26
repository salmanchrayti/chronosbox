package transaction

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// BenchmarkBegin measures transaction setup for a 128-file, 512 KiB tree,
// including creation of both baseline and worktree copies.
func BenchmarkBegin(b *testing.B) {
	source := filepath.Join(b.TempDir(), "source")
	if err := os.MkdirAll(source, 0o755); err != nil {
		b.Fatal(err)
	}
	for i := 0; i < 128; i++ {
		dir := filepath.Join(source, fmt.Sprintf("pkg-%02d", i/16))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			b.Fatal(err)
		}
		data := make([]byte, 4*1024)
		for j := range data {
			data[j] = byte((i + j) % 251)
		}
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("file-%03d.bin", i)), data, 0o600); err != nil {
			b.Fatal(err)
		}
	}
	workspaces := filepath.Join(b.TempDir(), "transactions")
	if err := os.MkdirAll(workspaces, 0o755); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.SetBytes(128 * 4 * 1024)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		workspace := filepath.Join(workspaces, fmt.Sprintf("tx-%06d", i))
		if _, err := Begin(source, workspace); err != nil {
			b.Fatal(err)
		}
		if err := os.RemoveAll(workspace); err != nil {
			b.Fatal(err)
		}
	}
}
