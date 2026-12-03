package views

import (
	"strings"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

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

// tocFlags is what a pane TOC entry needs for the flag gutter: its columns
// and the workspace pin lookup.
type tocFlags struct {
	cols   []string
	pinned func(core.Ref) bool
}

func siteTOCFlags(opts SiteOptions) tocFlags {
	return tocFlags{cols: opts.FlagGutter, pinned: opts.Pinned}
}

// of are page's flags.
func (t tocFlags) of(page data.Record) RowFlags {
	return RecordRowFlags(page, t.pinned != nil && t.pinned(page.Ref()), time.Now())
}

// ownMarks reports whether an entry draws its own star and pin marks: only
// when the flag gutter does not.
func (t tocFlags) ownMarks() bool { return len(t.cols) == 0 }

// tocLead is a TOC entry's lead with its spaces made no-break, so the row
// never wraps inside it.
func tocLead(s string) string { return strings.ReplaceAll(s, " ", "\u00a0") }

// tocIcon is a compact TOC entry's icon: the screen, a questions page, or
// (only with the flag gutter off) the star or pin mark, else a page.
func tocIcon(page data.Record, flags tocFlags) string {
	switch {
	case isScreen(page):
		return "▣"
	case page.Text("pageKind") == "questions":
		return "?"
	case flags.ownMarks() && page.IsStarred():
		return "★"
	case flags.ownMarks() && page.Bool("pinned"):
		return "▪"
	}
	return "≡"
}

// tocTrailingStar is the " ★" a starred entry trails with when the flag
// gutter is off and its icon is not already the star.
func tocTrailingStar(page data.Record, flags tocFlags, icon string) string {
	if flags.ownMarks() && page.IsStarred() && icon != "★" {
		return " ★"
	}
	return ""
}
