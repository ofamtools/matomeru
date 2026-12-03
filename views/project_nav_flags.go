package views

// The Project Portal nav draws its rows as text, so it writes the shared
// flag gutter (FlagGutterText) itself, right after its own two gutter
// columns: column 0 is the unread dot, column 1 the current-record marker,
// and the flag columns follow from column 2, then one space. Every row,
// section or node, record or not, writes the same width, so nothing shifts
// when a flag appears.

// writeProjectNavFlags writes a nav row's flag cells and the space after
// them; nothing when the gutter is off. It returns the plain text written.
func writeProjectNavFlags(b *navSpanBuilder, f RowFlags, cols []string) string {
	if len(cols) == 0 {
		return ""
	}
	text, spans := FlagGutterText(f, cols, b.runes)
	b.sb.WriteString(text)
	b.runes += len([]rune(text))
	b.spans = append(b.spans, spans...)
	b.write(" ", "")
	return text + " "
}

// navSpansShown reports whether a nav row keeps its tone spans: with the
// unread dot coloured alone (projects.navUnreadDotOnly) or a flag to colour.
func navSpansShown(unreadDotOnly bool, f RowFlags) bool { return unreadDotOnly || f.Any() }

// addNavNodeFlagFacts sets the pinStatus fact of a nav node that stands for
// a record.
func addNavNodeFlagFacts(facts map[string]any, child ProjectNavNode) {
	if child.Ref != nil {
		child.Flags.AddFacts(facts)
	}
}
