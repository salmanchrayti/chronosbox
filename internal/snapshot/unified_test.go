package snapshot

import (
	"strings"
	"testing"
)

func TestUnifiedTextDiff(t *testing.T) {
	patch, ok, err := UnifiedTextDiff([]byte("alpha\nbeta\n"), []byte("alpha\ngamma\n"), "notes.txt")
	if err != nil || !ok {
		t.Fatalf("UnifiedTextDiff() = (%q, %v, %v)", patch, ok, err)
	}
	for _, want := range []string{"--- a/notes.txt", "+++ b/notes.txt", "@@ -1,2 +1,2 @@", " alpha\n", "-beta\n", "+gamma\n"} {
		if !strings.Contains(patch, want) {
			t.Errorf("patch %q does not contain %q", patch, want)
		}
	}
}

func TestUnifiedTextDiffAddDeleteAndNoFinalNewline(t *testing.T) {
	patch, ok, err := UnifiedTextDiff(nil, []byte("new"), "new.txt")
	if err != nil || !ok || !strings.Contains(patch, "+new\n\\ No newline at end of file\n") {
		t.Fatalf("addition patch = (%q, %v, %v)", patch, ok, err)
	}
	patch, ok, err = UnifiedTextDiff([]byte("old"), nil, "old.txt")
	if err != nil || !ok || !strings.Contains(patch, "-old\n\\ No newline at end of file\n") {
		t.Fatalf("deletion patch = (%q, %v, %v)", patch, ok, err)
	}
}

func TestUnifiedTextDiffSkipsBinaryAndOversizedFiles(t *testing.T) {
	for _, input := range [][]byte{{'a', 0, 'b'}, []byte{0xff, 0xfe}, make([]byte, maxUnifiedBytes+1)} {
		_, ok, err := UnifiedTextDiff(nil, input, "data.bin")
		if err != nil || ok {
			t.Fatalf("expected unsupported input to be skipped, got ok=%v err=%v", ok, err)
		}
	}
}

func TestUnifiedTextDiffSkipsExpensiveInputs(t *testing.T) {
	before := []byte(strings.Repeat("a\n", 1500))
	after := []byte(strings.Repeat("b\n", 1500))
	_, ok, err := UnifiedTextDiff(before, after, "large.txt")
	if err != nil || ok {
		t.Fatalf("expected expensive input to be skipped, got ok=%v err=%v", ok, err)
	}
}
