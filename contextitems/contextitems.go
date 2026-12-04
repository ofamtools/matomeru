// Package contextitems extracts context items (URLs, file paths, PR and
// issue references, commits, branches, record refs, errors, commands,
// directories, images, code snippets and whatever a user's rules add) from
// terminal screens, prompts, agent responses, files and records. What it
// looks for is data: rules.json, laid under a user's context_rules.json
// (rules.go). ExtractVisibleMatches gives exact visual screen coordinates
// ready for ochazuke/widgets/hints.
//
// contextitems imports only the standard library.
package contextitems

import (
	"io/fs"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Item kinds.
const (
	KindURL  = "url"
	KindOSC8 = "osc8"
	KindFile = "file"
	KindPR   = "pr"
	KindCode = "code"
)

// Source tags identifying where a context item was harvested.
const (
	SourceScreen      = "screen"
	SourcePrompt      = "prompt"
	SourceResponse    = "response"
	SourceCreatedFile = "created_file"
)

// Item is one deduplicated high-signal context item.
type Item struct {
	Kind     string `json:"kind"`
	Value    string `json:"value"`
	Path     string `json:"path,omitempty"`
	Line     int    `json:"line,omitempty"`
	Col      int    `json:"col,omitempty"`
	Label    string `json:"label,omitempty"`
	Language string `json:"language,omitempty"`
	Inline   bool   `json:"inline,omitempty"`
	Source   string `json:"source,omitempty"`
	// Canon is the item's canonical key (one record per value), from its
	// rule's canon strategy; Rule is that rule's id.
	Canon string `json:"canon,omitempty"`
	Rule  string `json:"rule,omitempty"`
}

// Match locates an extractable target on a visible terminal screen line in
// 0-based visual columns [StartCol, EndCol) after ANSI stripping.
type Match struct {
	Row      int    `json:"row"`
	StartCol int    `json:"startCol"`
	EndCol   int    `json:"endCol"`
	Kind     string `json:"kind"`
	Value    string `json:"value"`
	Label    string `json:"label,omitempty"`
	Rule     string `json:"rule,omitempty"`
}

// Options configures extraction behavior.
type Options struct {
	// Source tags every extracted Item (e.g. SourceScreen, SourcePrompt,
	// SourceResponse, SourceCreatedFile).
	Source string
	// WrapWidth, when > 0, is the terminal column width used to detect
	// soft-wrapped lines in addition to URL/path continuation heuristics.
	WrapWidth int
	// KeepLines reads every line as it is: text that is not terminal
	// output (a file, a record) has no soft-wrapped URLs or paths to join.
	KeepLines bool
	// DisableCodeBlocks skips extracting Markdown fenced code blocks and inline
	// code spans when true.
	DisableCodeBlocks bool
	// Rules are the extraction rules (nil: Default).
	Rules *Ruleset
	// BaseDir resolves relative paths for the dirExists matcher; Stat
	// checks them (nil: os.Stat).
	BaseDir string
	Stat    func(string) (fs.FileInfo, error)
}

func (o Options) ruleset() *Ruleset {
	if o.Rules != nil {
		return o.Rules
	}
	return Default()
}

var (
	locRe      = regexp.MustCompile(`:([0-9]+)(?::([0-9]+))?$`)
	ansiCSISeq = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]`)
	ansiOSCSeq = regexp.MustCompile(`\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)`)
)

type osc8Link struct {
	uri      string
	label    string
	startCol int
	endCol   int
}

// Extract extracts deduplicated, high-signal context items from text.
func Extract(text string, opts Options) []Item {
	if text == "" {
		return nil
	}
	norm := strings.ReplaceAll(text, "\r\n", "\n")
	lines := strings.Split(norm, "\n")
	return ExtractLines(lines, opts)
}

// joinSoftWrappedLines repairs URLs and file paths split across terminal lines.
func joinSoftWrappedLines(lines []string, wrapWidth int) []string {
	if len(lines) <= 1 {
		return slices.Clone(lines)
	}
	out := make([]string, 0, len(lines))
	cur := lines[0]

	for i := 1; i < len(lines); i++ {
		next := lines[i]
		if shouldJoinWrap(cur, next, wrapWidth) {
			// Attach the leading non-whitespace continuation token onto cur;
			// preserve any remainder of next on a new line so trailing prose
			// stays distinct.
			tok, rest := splitFirstToken(next)
			cur += tok
			if rest != "" {
				out = append(out, cur)
				cur = rest
			}
			continue
		}
		out = append(out, cur)
		cur = next
	}
	out = append(out, cur)
	return out
}

func shouldJoinWrap(line, next string, wrapWidth int) bool {
	if line == "" || next == "" {
		return false
	}
	// Continuation of a soft-wrapped token starts at column 0 with non-whitespace.
	firstRune, _ := utf8.DecodeRuneInString(next)
	if unicode.IsSpace(firstRune) {
		return false
	}
	// Do not join if next starts a brand-new URL.
	if strings.HasPrefix(next, "http://") || strings.HasPrefix(next, "https://") {
		return false
	}
	lastRune, _ := utf8.DecodeLastRuneInString(line)
	if unicode.IsSpace(lastRune) {
		return false
	}

	// Trailing token of current line.
	tok := lastToken(line)
	if tok == "" {
		return false
	}

	// Case 1: Explicit terminal wrap width reached on an open URL or path token.
	if wrapWidth > 0 && utf8.RuneCountInString(line) >= wrapWidth {
		if looksLikeURLToken(tok) || looksLikePathToken(tok) {
			return true
		}
	}

	// Case 2: Heuristic URL wrap without explicit wrapWidth.
	if looksLikeURLToken(tok) {
		nextTok, _ := splitFirstToken(next)
		if nextTok != "" && !strings.ContainsAny(nextTok, "<>\"`") {
			if strings.HasSuffix(tok, "/") || strings.HasSuffix(tok, "-") ||
				strings.HasSuffix(tok, "_") || strings.HasSuffix(tok, "?") ||
				strings.HasSuffix(tok, "&") || strings.HasSuffix(tok, "=") ||
				strings.HasPrefix(nextTok, "/") || strings.HasPrefix(nextTok, "?") ||
				strings.HasPrefix(nextTok, "&") || len(tok) >= 32 {
				return true
			}
		}
	}

	// Case 3: Heuristic file path wrap (line ends in '/' inside an explicit path).
	if looksLikePathToken(tok) && strings.HasSuffix(tok, "/") {
		nextTok, _ := splitFirstToken(next)
		if nextTok != "" && !strings.ContainsAny(nextTok, "<>\"`") {
			return true
		}
	}

	return false
}

func peekWrappedURLContinuation(curPlain string, m Match, nextPlain string) (string, bool) {
	if m.EndCol != utf8.RuneCountInString(curPlain) {
		return "", false
	}
	if !shouldJoinWrap(curPlain, nextPlain, 0) {
		return "", false
	}
	tok, _ := splitFirstToken(nextPlain)
	joined := trimURLTrailing(m.Value + tok)
	u, err := url.Parse(joined)
	if err != nil || u.Host == "" {
		return "", false
	}
	return joined, true
}

func lastToken(line string) string {
	idx := strings.LastIndexFunc(line, unicode.IsSpace)
	if idx < 0 {
		return line
	}
	return line[idx+1:]
}

func splitFirstToken(line string) (string, string) {
	idx := strings.IndexFunc(line, unicode.IsSpace)
	if idx < 0 {
		return line, ""
	}
	return line[:idx], strings.TrimLeftFunc(line[idx:], unicode.IsSpace)
}

func looksLikeURLToken(tok string) bool {
	return strings.HasPrefix(tok, "http://") || strings.HasPrefix(tok, "https://")
}

func looksLikePathToken(tok string) bool {
	tok = strings.TrimPrefix(tok, "@")
	return strings.HasPrefix(tok, "/") ||
		strings.HasPrefix(tok, "~/") ||
		strings.HasPrefix(tok, "./") ||
		strings.HasPrefix(tok, "../")
}

// parseLineANSI strips ANSI CSI and OSC sequences from a single line while
// capturing OSC-8 hyperlinks with their exact 0-based visual column spans.
func parseLineANSI(raw string) (string, []osc8Link) {
	if !strings.ContainsRune(raw, '\x1b') {
		return raw, nil
	}

	var b strings.Builder
	b.Grow(len(raw))

	var links []osc8Link
	var activeURI string
	var activeStartCol int
	var activeLabel strings.Builder
	col := 0

	flushOSC8 := func() {
		if activeURI != "" {
			links = append(links, osc8Link{
				uri:      activeURI,
				label:    activeLabel.String(),
				startCol: activeStartCol,
				endCol:   col,
			})
			activeURI = ""
			activeLabel.Reset()
		}
	}

	for i := 0; i < len(raw); {
		if raw[i] == '\x1b' && i+1 < len(raw) {
			switch raw[i+1] {
			case ']': // OSC sequence: \x1b] ... (\x07 | \x1b\\)
				end, termLen := findOSCEnd(raw, i+2)
				if end >= 0 {
					body := raw[i+2 : end]
					if rest, ok := strings.CutPrefix(body, "8;"); ok {
						if _, uri, hasSemi := strings.Cut(rest, ";"); hasSemi {
							if uri == "" {
								flushOSC8()
							} else {
								flushOSC8()
								activeURI = uri
								activeStartCol = col
								activeLabel.Reset()
							}
						}
					}
					i = end + termLen
					continue
				}
			case '[': // CSI sequence: \x1b[ ... final byte 0x40..0x7E
				j := i + 2
				for j < len(raw) && !(raw[j] >= 0x40 && raw[j] <= 0x7e) {
					j++
				}
				if j < len(raw) {
					i = j + 1
					continue
				}
			}
		}

		r, size := utf8.DecodeRuneInString(raw[i:])
		b.WriteRune(r)
		if activeURI != "" {
			activeLabel.WriteRune(r)
		}
		col++
		i += size
	}
	flushOSC8()

	// Final safety pass in case any stray ANSI escapes remained.
	plain := b.String()
	if strings.ContainsRune(plain, '\x1b') {
		plain = ansiOSCSeq.ReplaceAllString(plain, "")
		plain = ansiCSISeq.ReplaceAllString(plain, "")
	}
	return plain, links
}

func findOSCEnd(s string, start int) (int, int) {
	for i := start; i < len(s); i++ {
		if s[i] == '\x07' {
			return i, 1
		}
		if s[i] == '\x1b' && i+1 < len(s) && s[i+1] == '\\' {
			return i, 2
		}
	}
	return -1, 0
}

func cleanOSC8URI(uri string) string {
	uri = strings.TrimSpace(uri)
	if uri == "" {
		return ""
	}
	u, err := url.Parse(uri)
	if err != nil || u.Scheme == "" {
		return ""
	}
	return uri
}

func trimURLTrailing(raw string) string {
	s := strings.TrimRight(raw, ".,;:!'\"`")
	for strings.HasSuffix(s, ")") && strings.Count(s, ")") > strings.Count(s, "(") {
		s = strings.TrimSuffix(s, ")")
	}
	for strings.HasSuffix(s, "]") && strings.Count(s, "]") > strings.Count(s, "[") {
		s = strings.TrimSuffix(s, "]")
	}
	for strings.HasSuffix(s, "}") && strings.Count(s, "}") > strings.Count(s, "{") {
		s = strings.TrimSuffix(s, "}")
	}
	return strings.TrimRight(s, ".,;:!'\"`")
}

func trimPathTrailing(raw string) string {
	return strings.TrimRight(raw, ".,;:!'\")]}>`")
}

func splitFileLocation(raw string) (path string, line, col int) {
	loc := locRe.FindStringSubmatchIndex(raw)
	if loc == nil {
		return raw, 0, 0
	}
	path = raw[:loc[0]]
	line, _ = strconv.Atoi(raw[loc[2]:loc[3]])
	if loc[4] >= 0 && loc[5] >= 0 {
		col, _ = strconv.Atoi(raw[loc[4]:loc[5]])
	}
	return path, line, col
}

func byteOffsetToCol(s string, byteIdx int) int {
	return utf8.RuneCountInString(s[:byteIdx])
}

func overlapsCols(spans [][2]int, start, end int) bool {
	for _, sp := range spans {
		if start < sp[1] && end > sp[0] {
			return true
		}
	}
	return false
}
