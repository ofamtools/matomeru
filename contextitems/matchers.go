package contextitems

import (
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

// lineMatch is one line rule's match on one line.
type lineMatch struct {
	Match
	rule      *compiledRule
	path      string
	line, col int
}

// scanLine runs the line rules over one ANSI-stripped line in order: a
// match is skipped where it overlaps one an earlier rule took, unless its
// rule sets overlap.
func (rs *Ruleset) scanLine(line string, row int, opts Options) []lineMatch {
	if strings.TrimSpace(line) == "" {
		return nil
	}
	var out []lineMatch
	var occupied [][2]int
	for _, c := range rs.enabled(lineMatchers...) {
		for _, idx := range c.re.FindAllStringSubmatchIndex(line, -1) {
			start, end := idx[2*c.Group], idx[2*c.Group+1]
			if start < 0 {
				continue
			}
			raw := line[start:end]
			value := c.normalize(raw)
			if value == "" {
				continue
			}
			if strings.HasPrefix(raw, value) {
				end = start + len(value)
			}
			if !c.Overlap && overlapsCols(occupied, start, end) {
				continue
			}
			if c.rejected(value) || !c.accept(line, start, value, opts) {
				continue
			}
			m := lineMatch{rule: c, Match: Match{
				Row: row, StartCol: byteOffsetToCol(line, start), EndCol: byteOffsetToCol(line, end),
				Kind: c.Kind, Value: value, Rule: c.ID,
			}}
			if c.Matcher == MatcherPath {
				m.path, m.line, m.col = splitFileLocation(value)
			}
			out = append(out, m)
			if !c.Overlap {
				occupied = append(occupied, [2]int{start, end})
			}
		}
	}
	return out
}

// accept is the matcher's check of a value found at byte start of line.
func (c *compiledRule) accept(line string, start int, value string, opts Options) bool {
	switch c.Matcher {
	case MatcherURL:
		u, err := url.Parse(value)
		return err == nil && u.Host != ""
	case MatcherPath:
		return pathBoundary(line, start) && c.isHighSignalPath(value)
	case MatcherDirExists:
		return opts.isDir(value)
	}
	return true
}

// pathBoundary rejects a path glued onto an identifier (an email, a scheme)
// while allowing an @path after the start of a line, white space or an
// opening delimiter.
func pathBoundary(line string, start int) bool {
	if start == 0 {
		return true
	}
	prev, size := utf8.DecodeLastRuneInString(line[:start])
	if prev == '@' {
		beforeAt := start - size
		if beforeAt == 0 {
			return true
		}
		before, _ := utf8.DecodeLastRuneInString(line[:beforeAt])
		return unicode.IsSpace(before) || strings.ContainsRune("([{\"'`,;:<", before)
	}
	return !(unicode.IsLetter(prev) || unicode.IsDigit(prev) || prev == '#')
}

// isHighSignalPath keeps real file and document paths while rejecting
// uncontextualized branch names and prose (the rule's lists: extensions,
// basenames, branchPrefixes).
func (c *compiledRule) isHighSignalPath(raw string) bool {
	if raw == "" || raw == "/" || strings.HasPrefix(raw, "//") {
		return false
	}
	basePath, lineNum, _ := splitFileLocation(raw)
	if basePath == "" || basePath == "/" || basePath == "." || basePath == ".." {
		return false
	}
	trimmed := strings.TrimRight(basePath, "/")
	if trimmed == "" {
		return false
	}
	if strings.HasPrefix(basePath, "/") || strings.HasPrefix(basePath, "~/") ||
		strings.HasPrefix(basePath, "./") || strings.HasPrefix(basePath, "../") {
		if rest, rooted := strings.CutPrefix(trimmed, "/"); rooted {
			// /etc/hosts or /main.go, not a bare /word.
			return rest != "" && (strings.Contains(rest, "/") || hasPlausibleExtension(rest))
		}
		return true
	}
	if strings.Contains(trimmed, "/") {
		parts := strings.Split(trimmed, "/")
		first, last := parts[0], parts[len(parts)-1]
		if last == "" {
			return false
		}
		named := c.listed("basenames", last)
		if !hasPlausibleExtension(last) && !named && lineNum == 0 {
			return false // feat/auth, origin/main: branch names or prose
		}
		// origin/v1.2 is a remote branch, not a file.
		return !(c.listed("branchPrefixes", first) && !c.hasKnownExtension(last) && !named && lineNum == 0)
	}
	if lineNum > 0 && c.listed("basenames", trimmed) {
		return true
	}
	return c.hasKnownExtension(trimmed)
}

func (c *compiledRule) hasKnownExtension(name string) bool {
	if strings.HasPrefix(name, ".") && strings.Count(name, ".") == 1 {
		return false
	}
	return c.listed("extensions", strings.TrimPrefix(filepath.Ext(name), "."))
}

func hasPlausibleExtension(name string) bool {
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(name)), ".")
	if ext == "" || len(ext) > 10 {
		return false
	}
	if strings.TrimFunc(ext, unicode.IsDigit) == "" {
		return false // v1.2, foo.123
	}
	// A dotfile needs an extension of its own.
	return !(strings.HasPrefix(name, ".") && strings.Count(name, ".") == 1)
}

// isDir reports whether value names a directory: ~ expanded, a relative
// value joined to BaseDir (none without one).
func (o Options) isDir(value string) bool {
	p := value
	if rest, ok := strings.CutPrefix(p, "~"); ok && (rest == "" || strings.HasPrefix(rest, "/")) {
		home, err := os.UserHomeDir()
		if err != nil {
			return false
		}
		p = home + rest
	}
	if !filepath.IsAbs(p) {
		if o.BaseDir == "" {
			return false
		}
		p = filepath.Join(o.BaseDir, p)
	}
	stat := o.Stat
	if stat == nil {
		stat = os.Stat
	}
	fi, err := stat(p)
	return err == nil && fi.IsDir()
}

// canonKey is value's canonical key under strategy (see Rule.Canon).
func canonKey(strategy, kind, value string) string {
	val := strings.TrimSpace(value)
	if val == "" {
		return ""
	}
	switch strategy {
	case CanonURI:
		return "uri\x00" + val
	case CanonPath:
		p, _, _ := splitFileLocation(val)
		return kind + "\x00" + p
	case CanonHash:
		norm := strings.TrimSpace(strings.ReplaceAll(value, "\r\n", "\n"))
		sum := sha256.Sum256([]byte(norm))
		return kind + ":" + hex.EncodeToString(sum[:8])
	}
	return kind + "\x00" + val
}
