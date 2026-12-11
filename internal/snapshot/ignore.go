package snapshot

import (
	"bufio"
	"fmt"
	"os"
	"path"
	"regexp"
	"strings"
)

const ignoreFileName = ".chronosignore"

type ignoreRule struct {
	re       *regexp.Regexp
	negated  bool
	dirOnly  bool
}

type ignoreRules []ignoreRule

// loadIgnoreRules reads one root-level .chronosignore file. The file itself
// remains part of the tree; rules only affect other paths.
func loadIgnoreRules(root string) (ignoreRules, error) {
	name := root + string(os.PathSeparator) + ignoreFileName
	info, err := os.Lstat(name)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("inspect %s: %w", ignoreFileName, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s must be a regular file, not a symlink or special file", ignoreFileName)
	}
	f, err := os.Open(name)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", ignoreFileName, err)
	}
	defer f.Close()

	var rules ignoreRules
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 4096), 1024*1024)
	line := 0
	for scanner.Scan() {
		line++
		raw := strings.TrimSpace(scanner.Text())
		if raw == "" || strings.HasPrefix(raw, "#") {
			continue
		}
		negated := strings.HasPrefix(raw, "!")
		if negated {
			raw = strings.TrimSpace(strings.TrimPrefix(raw, "!"))
		}
		if raw == "" {
			return nil, fmt.Errorf("%s:%d: empty negation pattern", ignoreFileName, line)
		}
		dirOnly := strings.HasSuffix(raw, "/")
		anchored := strings.HasPrefix(raw, "/")
		raw = strings.TrimPrefix(raw, "/")
		raw = strings.TrimSuffix(raw, "/")
		if raw == "" || strings.Contains(raw, "\\") {
			return nil, fmt.Errorf("%s:%d: invalid pattern %q", ignoreFileName, line, scanner.Text())
		}
		// Validate character classes and basic glob syntax before compiling.
		if _, err := path.Match(raw, "probe"); err != nil {
			return nil, fmt.Errorf("%s:%d: %w", ignoreFileName, line, err)
		}
		expression := globRegexp(raw, !anchored && !strings.Contains(raw, "/"))
		if dirOnly {
			expression = strings.TrimSuffix(expression, "$") + "(/.*)?$"
		}
		re, err := regexp.Compile(expression)
		if err != nil {
			return nil, fmt.Errorf("%s:%d: compile pattern: %w", ignoreFileName, line, err)
		}
		rules = append(rules, ignoreRule{re: re, negated: negated, dirOnly: dirOnly})
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read %s: %w", ignoreFileName, err)
	}
	return rules, nil
}

func globRegexp(pattern string, basename bool) string {
	var b strings.Builder
	b.WriteString("^")
	if basename {
		b.WriteString("(?:.*/)?")
	}
	for i := 0; i < len(pattern); i++ {
		switch pattern[i] {
		case '*':
			if i+1 < len(pattern) && pattern[i+1] == '*' {
				i++
				if i+1 < len(pattern) && pattern[i+1] == '/' {
					i++
					b.WriteString("(?:.*/)?")
				} else {
					b.WriteString(".*")
				}
			} else {
				b.WriteString("[^/]*")
			}
		case '?':
			b.WriteString("[^/]")
		default:
			b.WriteString(regexp.QuoteMeta(string(pattern[i])))
		}
	}
	b.WriteString("($|/.*)")
	return b.String()
}

// ignored evaluates ordered rules; the last matching rule wins. A directory
// match prunes that subtree during traversal, so re-including children beneath
// an excluded directory is intentionally unsupported.
func (rules ignoreRules) ignored(rel string, isDir bool) bool {
	ignored := false
	for _, rule := range rules {
		if rule.dirOnly && !isDir && !strings.Contains(rel, "/") {
			// Descendants of a directory-only match are handled by pruning.
			continue
		}
		if rule.re.MatchString(rel) {
			ignored = !rule.negated
		}
	}
	return ignored
}
