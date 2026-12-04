package contextitems

import (
	"cmp"
	"slices"
	"strings"
)

// KindRef identifies Matomeru record IDs (e.g. task:abc123) and mtm:// deep
// links (the ref rules of rules.json).
const KindRef = "ref"

// ExtractContentMatches is ExtractContentMatchesWith the default rules.
func ExtractContentMatches(lines []string) []Match {
	return ExtractContentMatchesWith(lines, Options{})
}

// ExtractContentMatchesWith scans visible rendered screen lines for every
// actionable span: what the line rules find (ExtractVisibleMatchesWith) and
// the visible inline code spans of the codeInline rule.
func ExtractContentMatchesWith(lines []string, opts Options) []Match {
	if len(lines) == 0 {
		return nil
	}
	inline := opts.ruleset().enabled(MatcherCodeInline)
	if len(inline) == 0 {
		return ExtractVisibleMatchesWith(lines, opts)
	}
	base := ExtractVisibleMatchesWith(lines, opts)
	byRow := make(map[int][]Match, len(lines))
	occByRow := make(map[int][][2]int, len(lines))
	for _, m := range base {
		byRow[m.Row] = append(byRow[m.Row], m)
		occByRow[m.Row] = append(occByRow[m.Row], [2]int{m.StartCol, m.EndCol})
	}

	var all []Match
	for r, raw := range lines {
		plain, _ := parseLineANSI(raw)
		rowMatches := byRow[r]
		occupied := occByRow[r]

		for _, extra := range scanVisibleInlineCode(plain, r, inline[0], nil) {
			if strings.ContainsAny(extra.Value, " \t") {
				rowMatches, occupied = dropContainedMatches(rowMatches, occupied, extra.StartCol, extra.EndCol)
			}
			if overlapsCols(occupied, extra.StartCol, extra.EndCol) {
				continue
			}
			rowMatches = append(rowMatches, extra)
			occupied = append(occupied, [2]int{extra.StartCol, extra.EndCol})
		}
		if len(rowMatches) == 0 {
			continue
		}
		slices.SortFunc(rowMatches, func(a, b Match) int {
			return cmp.Compare(a.StartCol, b.StartCol)
		})
		all = append(all, rowMatches...)
	}
	return all
}

func dropContainedMatches(matches []Match, occ [][2]int, startCol, endCol int) ([]Match, [][2]int) {
	kept := matches[:0]
	keptOcc := occ[:0]
	for i, m := range matches {
		if m.StartCol >= startCol && m.EndCol <= endCol {
			continue
		}
		kept = append(kept, m)
		keptOcc = append(keptOcc, occ[i])
	}
	return kept, keptOcc
}

func scanVisibleInlineCode(line string, row int, c *compiledRule, occupied [][2]int) []Match {
	if !strings.ContainsRune(line, '`') {
		return nil
	}
	var out []Match
	for i := 0; i < len(line); {
		if line[i] != '`' {
			i++
			continue
		}
		j := i
		for j < len(line) && line[j] == '`' {
			j++
		}
		tickLen := j - i
		closeStart, closeEnd := findClosingBacktickRun(line, j, tickLen)
		if closeStart < 0 {
			i = j
			continue
		}
		body := strings.TrimSpace(line[j:closeStart])
		if len([]rune(body)) >= 2 && !overlapsCols(occupied, i, closeEnd) {
			out = append(out, Match{
				Row:      row,
				StartCol: byteOffsetToCol(line, i),
				EndCol:   byteOffsetToCol(line, closeEnd),
				Kind:     c.Kind,
				Value:    body,
				Rule:     c.ID,
			})
			occupied = append(occupied, [2]int{i, closeEnd})
		}
		i = closeEnd
	}
	return out
}
