package snapshot

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func benchmarkTree(b *testing.B) string {
	b.Helper()
	root := filepath.Join(b.TempDir(), "source")
	if err := os.MkdirAll(root, 0o755); err != nil {
		b.Fatal(err)
	}
	for i := 0; i < 128; i++ {
		dir := filepath.Join(root, fmt.Sprintf("pkg-%02d", i/16))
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
	return root
}

// BenchmarkCopyTree measures a full tree copy of 128 x 4 KiB files.
func BenchmarkCopyTree(b *testing.B) {
	source := benchmarkTree(b)
	destination := filepath.Join(b.TempDir(), "copy")
	b.ReportAllocs()
	b.SetBytes(128 * 4 * 1024)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := os.RemoveAll(destination); err != nil {
			b.Fatal(err)
		}
		if err := CopyTree(source, destination); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkDiff measures hashing and comparison of identical 128-file trees.
func BenchmarkDiff(b *testing.B) {
	before := benchmarkTree(b)
	after := filepath.Join(b.TempDir(), "after")
	if err := CopyTree(before, after); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := Diff(before, after); err != nil {
			b.Fatal(err)
		}
	}
}
