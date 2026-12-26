package configuration

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

const ignoreFileName = ".yamltectureignore"

type ignoreRule struct {
	pattern  string
	segments []string
	negated  bool
	dirOnly  bool
	anchored bool
}

type ignoreMatcher struct {
	rules []ignoreRule
}

// loadIgnoreFile reads and parses a gitignore-style ignore file.
// If the file does not exist, it returns (nil, nil).
func loadIgnoreFile(path string) (*ignoreMatcher, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	return parseIgnore(string(data)), nil
}

// parseIgnore parses gitignore-formatted content into an ignoreMatcher.
func parseIgnore(content string) *ignoreMatcher {
	lines := strings.Split(content, "\n")
	rules := make([]ignoreRule, 0, len(lines))

	for _, line := range lines {
		rule, ok := parseIgnoreLine(line)
		if ok {
			rules = append(rules, rule)
		}
	}

	return &ignoreMatcher{rules: rules}
}

func parseIgnoreLine(line string) (ignoreRule, bool) {
	// Handle CRLF line endings.
	line = strings.TrimSuffix(line, "\r")

	if line == "" || strings.HasPrefix(line, "#") {
		return ignoreRule{}, false
	}

	line = trimUnescapedTrailingSpaces(line)
	if line == "" {
		return ignoreRule{}, false
	}

	var rule ignoreRule
	if strings.HasPrefix(line, "!") {
		rule.negated = true
		line = line[1:]
		if line == "" {
			return ignoreRule{}, false
		}
	}

	if strings.HasSuffix(line, "/") {
		rule.dirOnly = true
		line = strings.TrimSuffix(line, "/")
		if line == "" {
			return ignoreRule{}, false
		}
	}

	if strings.Contains(line, "/") {
		rule.anchored = true
		line = strings.TrimPrefix(line, "/")
		if line == "" {
			return ignoreRule{}, false
		}
		rule.segments = strings.Split(line, "/")
	}

	rule.pattern = line
	return rule, true
}

func trimUnescapedTrailingSpaces(s string) string {
	end := len(s)
	for end > 0 && s[end-1] == ' ' {
		backslashes := 0
		for i := end - 2; i >= 0 && s[i] == '\\'; i-- {
			backslashes++
		}
		if backslashes%2 == 1 {
			break
		}
		end--
	}
	return s[:end]
}

// Matches reports whether relPath (relative to the directory containing the ignore file)
// is ignored. Parent directories are checked first, matching gitignore semantics where
// files inside an ignored directory cannot be re-included.
func (m *ignoreMatcher) Matches(relPath string, isDir bool) bool {
	if m == nil || len(m.rules) == 0 {
		return false
	}

	clean := filepath.ToSlash(relPath)
	for strings.HasPrefix(clean, "./") {
		clean = strings.TrimPrefix(clean, "./")
	}
	clean = strings.TrimPrefix(clean, "/")
	clean = strings.TrimSuffix(clean, "/")
	if clean == "" || clean == "." {
		return false
	}

	parts := strings.Split(clean, "/")
	for i := 1; i < len(parts); i++ {
		parent := strings.Join(parts[:i], "/")
		if m.matchExact(parent, true) {
			return true
		}
	}

	return m.matchExact(clean, isDir)
}

func (m *ignoreMatcher) matchExact(relPath string, isDir bool) bool {
	ignored := false
	baseName := relPath
	if idx := strings.LastIndex(relPath, "/"); idx != -1 {
		baseName = relPath[idx+1:]
	}
	pathSegs := strings.Split(relPath, "/")

	for _, rule := range m.rules {
		if rule.dirOnly && !isDir {
			continue
		}

		var matched bool
		if rule.anchored {
			matched = matchSegments(rule.segments, pathSegs)
		} else {
			matched = matchSegment(rule.pattern, baseName)
		}

		if matched {
			ignored = !rule.negated
		}
	}

	return ignored
}

func matchSegments(patSegs, pathSegs []string) bool {
	pLen := len(patSegs)
	sLen := len(pathSegs)

	dp := make([][]bool, pLen+1)
	for i := range dp {
		dp[i] = make([]bool, sLen+1)
	}
	dp[pLen][sLen] = true

	for i := pLen - 1; i >= 0; i-- {
		if patSegs[i] == "**" {
			if i == pLen-1 && i > 0 {
				// Trailing "/**" matches one or more remaining segments.
				for j := range sLen {
					dp[i][j] = true
				}
			} else {
				// Leading, middle, or standalone "**" matches zero or more segments.
				dp[i][sLen] = dp[i+1][sLen]
				for j := sLen - 1; j >= 0; j-- {
					dp[i][j] = dp[i+1][j] || dp[i][j+1]
				}
			}
			continue
		}

		for j := sLen - 1; j >= 0; j-- {
			if dp[i+1][j+1] && matchSegment(patSegs[i], pathSegs[j]) {
				dp[i][j] = true
			}
		}
	}

	return dp[0][0]
}

func matchSegment(pattern, name string) bool {
	pat := []rune(pattern)
	str := []rune(name)
	pi, si := 0, 0
	starPi, starSi := -1, -1

	for si < len(str) {
		if pi < len(pat) {
			switch pat[pi] {
			case '*':
				starPi = pi
				starSi = si
				pi++
				continue
			case '?':
				pi++
				si++
				continue
			case '\\':
				if pi+1 < len(pat) && pat[pi+1] == str[si] {
					pi += 2
					si++
					continue
				}
			case '[':
				matched, nextPi, ok := matchCharClass(pat, pi, str[si])
				if !ok {
					return false
				}
				if matched {
					pi = nextPi
					si++
					continue
				}
			default:
				if pat[pi] == str[si] {
					pi++
					si++
					continue
				}
			}
		}

		if starPi != -1 {
			starSi++
			si = starSi
			pi = starPi + 1
			continue
		}

		return false
	}

	for pi < len(pat) && pat[pi] == '*' {
		pi++
	}

	return pi == len(pat)
}

func matchCharClass(pat []rune, start int, ch rune) (bool, int, bool) {
	i := start + 1
	if i >= len(pat) {
		return false, 0, false
	}

	negated := false
	if pat[i] == '!' || pat[i] == '^' {
		negated = true
		i++
	}

	first := true
	matched := false
	for i < len(pat) {
		if pat[i] == ']' && !first {
			if negated {
				matched = !matched
			}
			return matched, i + 1, true
		}
		first = false

		lo := pat[i]
		if lo == '\\' {
			if i+1 >= len(pat) {
				return false, 0, false
			}
			i++
			lo = pat[i]
		}
		i++

		if i+1 < len(pat) && pat[i] == '-' && pat[i+1] != ']' {
			i++
			hi := pat[i]
			if hi == '\\' {
				if i+1 >= len(pat) {
					return false, 0, false
				}
				i++
				hi = pat[i]
			}
			i++
			if lo <= ch && ch <= hi {
				matched = true
			}
		} else if ch == lo {
			matched = true
		}
	}

	return false, 0, false
}
