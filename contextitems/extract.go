package contextitems

import (
	"cmp"
	"slices"
	"strings"
)

// ExtractLines extracts deduplicated context items from terminal lines with
// the rules of opts, preserving OSC-8 hyperlinks and repairing soft-wrapped
// URLs and paths. Items with one canonical key are one item.
func ExtractLines(lines []string, opts Options) []Item {
	if len(lines) == 0 {
		return nil
	}
	rs := opts.ruleset()
	var out []Item
	seen := map[string]int{} // canonical key -> index in out

	addItem := func(c *compiledRule, it Item) {
		it.Source, it.Kind, it.Rule = opts.Source, c.Kind, c.ID
		it.Canon = canonKey(c.Canon, c.Kind, it.Value)
		if it.Canon == "" {
			return
		}
		if idx, exists := seen[it.Canon]; exists {
			// Upgrade metadata if the newer sighting has a label, language, or line info.
			cur := &out[idx]
			if cur.Label == "" && it.Label != "" {
				cur.Label = it.Label
			}
			if cur.Language == "" && it.Language != "" {
				cur.Language = it.Language
			}
			if cur.Inline && !it.Inline {
				cur.Inline = false
			}
			if cur.Line == 0 && it.Line > 0 {
				cur.Line, cur.Col, cur.Value = it.Line, it.Col, it.Value
			}
			return
		}
		seen[it.Canon] = len(out)
		out = append(out, it)
	}

	// 1. OSC-8 hyperlinks, while producing clean visual lines.
	plainLines := make([]string, len(lines))
	navValues := map[string]bool{}
	osc8Rules := rs.enabled(MatcherOSC8)
	for i, raw := range lines {
		plain, links := parseLineANSI(raw)
		plainLines[i] = plain
		for _, l := range links {
			uri := cleanOSC8URI(l.uri)
			if c := firstAccepting(osc8Rules, uri); uri != "" && c != nil {
				navValues[uri] = true
				addItem(c, Item{Value: uri, Label: strings.TrimSpace(l.label)})
			}
		}
	}

	// 2. Fenced code blocks, before soft-wrap joining so wrapped lines
	// inside fenced code are kept verbatim.
	var fencedBlocks []parsedCodeBlock
	scanLines := plainLines
	fenceRules := rs.enabled(MatcherCodeFence)
	if !opts.DisableCodeBlocks && len(fenceRules) > 0 {
		fencedBlocks, scanLines = extractFencedCodeBlocks(plainLines)
	}

	// 3. The line rules over the soft-wrap-joined lines.
	lines = scanLines
	if !opts.KeepLines {
		lines = joinSoftWrappedLines(scanLines, opts.WrapWidth)
	}
	for _, line := range lines {
		for _, m := range rs.scanLine(line, 0, opts) {
			navValues[m.Value] = true
			if m.path != "" {
				navValues[m.path] = true
			}
			addItem(m.rule, Item{Value: m.Value, Label: m.Label, Path: m.path, Line: m.line, Col: m.col})
		}
	}

	// 4. Fenced blocks and inline code spans that are not only a nav target.
	if opts.DisableCodeBlocks {
		return out
	}
	for _, blk := range fencedBlocks {
		addItem(fenceRules[0], Item{Value: blk.body, Language: blk.language})
	}
	if inline := rs.enabled(MatcherCodeInline); len(inline) > 0 {
		for _, sp := range extractInlineCodeSpans(scanLines) {
			if !isNavTargetCodeSpan(rs, sp.body, navValues, opts) {
				addItem(inline[0], Item{Value: sp.body, Inline: true})
			}
		}
	}
	return out
}

// firstAccepting is the first osc8 rule whose pattern (if any) matches uri.
func firstAccepting(rules []*compiledRule, uri string) *compiledRule {
	for _, c := range rules {
		if c.re == nil || c.re.MatchString(uri) {
			return c
		}
	}
	return nil
}

// Unwrap strips ANSI sequences and joins soft-wrapped URL/path lines while
// leaving ordinary line breaks intact.
func Unwrap(text string, wrapWidth int) string {
	norm := strings.ReplaceAll(text, "\r\n", "\n")
	rawLines := strings.Split(norm, "\n")
	plain := make([]string, len(rawLines))
	for i, l := range rawLines {
		plain[i], _ = parseLineANSI(l)
	}
	return strings.Join(joinSoftWrappedLines(plain, wrapWidth), "\n")
}

// ExtractVisibleMatches is ExtractVisibleMatchesWith the default rules.
func ExtractVisibleMatches(lines []string) []Match {
	return ExtractVisibleMatchesWith(lines, Options{})
}

// ExtractVisibleMatchesWith scans visible terminal screen lines with the
// rules of opts and returns their spans with 0-based visual Row, StartCol and
// EndCol coordinates ready for ochazuke/widgets/hints.
func ExtractVisibleMatchesWith(lines []string, opts Options) []Match {
	if len(lines) == 0 {
		return nil
	}
	rs := opts.ruleset()
	osc8Rules := rs.enabled(MatcherOSC8)
	plainLines := make([]string, len(lines))
	oscByRow := make([][]osc8Link, len(lines))
	for r, raw := range lines {
		plainLines[r], oscByRow[r] = parseLineANSI(raw)
	}

	var all []Match
	for r, plain := range plainLines {
		var rowMatches []Match
		var occupied [][2]int

		// OSC-8 hyperlinks first, at their exact visible label columns.
		for _, l := range oscByRow[r] {
			uri := cleanOSC8URI(l.uri)
			c := firstAccepting(osc8Rules, uri)
			if uri == "" || c == nil || l.endCol <= l.startCol {
				continue
			}
			rowMatches = append(rowMatches, Match{
				Row: r, StartCol: l.startCol, EndCol: l.endCol,
				Kind: c.Kind, Value: uri, Label: strings.TrimSpace(l.label), Rule: c.ID,
			})
			occupied = append(occupied, [2]int{l.startCol, l.endCol})
		}

		for _, m := range rs.scanLine(plain, r, opts) {
			if overlapsCols(occupied, m.StartCol, m.EndCol) {
				continue
			}
			// A URL that wraps cleanly onto the next row keeps the joined
			// target as its value and the hint on this row's span.
			if m.rule.Matcher == MatcherURL && r+1 < len(plainLines) {
				if joinedVal, ok := peekWrappedURLContinuation(plain, m.Match, plainLines[r+1]); ok {
					m.Value = joinedVal
				}
			}
			rowMatches = append(rowMatches, m.Match)
		}

		slices.SortFunc(rowMatches, func(a, b Match) int {
			return cmp.Compare(a.StartCol, b.StartCol)
		})
		all = append(all, rowMatches...)
	}
	return all
}
