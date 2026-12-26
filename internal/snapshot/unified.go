package snapshot

import (
	"bytes"
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	maxUnifiedBytes = 1 << 20
	maxDiffCells    = 2_000_000
)

type lineOp struct {
	kind byte
	text string
}

// UnifiedTextDiff returns a unified patch for two UTF-8 text files. Binary,
// oversized, or computationally expensive inputs return ok=false so callers
// can retain the ordinary metadata/hash diff instead.
func UnifiedTextDiff(before, after []byte, path string) (patch string, ok bool, err error) {
	if len(before) > maxUnifiedBytes || len(after) > maxUnifiedBytes ||
		bytes.IndexByte(before, 0) >= 0 || bytes.IndexByte(after, 0) >= 0 ||
		!utf8.Valid(before) || !utf8.Valid(after) {
		return "", false, nil
	}
	a, b := splitLines(before), splitLines(after)
	if (len(a) + 1) > maxDiffCells/(len(b)+1) {
		return "", false, nil
	}
	n, m := len(a), len(b)
	width := m + 1
	dp := make([]uint32, (n+1)*width)
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			idx := i*width + j
			if a[i] == b[j] {
				dp[idx] = dp[(i+1)*width+j+1] + 1
			} else if dp[(i+1)*width+j] >= dp[i*width+j+1] {
				dp[idx] = dp[(i+1)*width+j]
			} else {
				dp[idx] = dp[i*width+j+1]
			}
		}
	}
	ops := make([]lineOp, 0, n+m)
	for i, j := 0, 0; i < n || j < m; {
		switch {
		case i < n && j < m && a[i] == b[j]:
			ops = append(ops, lineOp{' ', a[i]})
			i++
			j++
		case i < n && (j == m || dp[(i+1)*width+j] >= dp[i*width+j+1]):
			ops = append(ops, lineOp{'-', a[i]})
			i++
		default:
			ops = append(ops, lineOp{'+', b[j]})
			j++
		}
	}
	if len(ops) == 0 {
		return "", true, nil
	}
	var out strings.Builder
	fmt.Fprintf(&out, "--- a/%s\n+++ b/%s\n", path, path)
	fmt.Fprintf(&out, "@@ -1,%d +1,%d @@\n", n, m)
	for _, op := range ops {
		out.WriteByte(op.kind)
		out.WriteString(op.text)
		if !strings.HasSuffix(op.text, "\n") {
			out.WriteString("\n\\ No newline at end of file\n")
		}
	}
	return out.String(), true, nil
}

func splitLines(data []byte) []string {
	if len(data) == 0 {
		return nil
	}
	lines := strings.SplitAfter(string(data), "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}
