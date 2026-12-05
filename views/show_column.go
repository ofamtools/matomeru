package views

import (
	"fmt"
	"strings"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/ui"
)

// ShowLayoutColumn is the one-column Show layout (show.layout and
// index.paneLayout value "column"): the header (title, badges), the field
// rows, then each relation section as a heading line with its count and one
// line per related record, a rule line between records, no boxes.
const ShowLayoutColumn = "column"

// columnWidth is the cells a column row may fill: the page width less the
// scroll column's bar; 0 when the width is unknown.
func columnWidth(opts ShowOptions) int {
	if opts.Width <= 0 {
		return 0
	}
	return max(opts.Width-1, 8)
}

// showViewColumn draws the one-column Show page. Node IDs, scopes and facts
// are the ledger's, so every key of the Show page works the same in it.
func showViewColumn(snap data.ShowSnapshot, sections []section, focusID string, opts ShowOptions) ui.ViewNode {
	schema, rec := snap.Schema, snap.Record
	ref := rec.Ref()
	now := time.Now()
	width := columnWidth(opts)

	var contentNodes []ui.ViewNode
	var renderedFields map[string]bool
	if opts.ShowContent {
		contentNodes, renderedFields = contentPanels(schema, rec, opts)
	}
	summary := headerSummary(schema, rec, renderedFields, opts, ledgerPropsLists(schema))
	omitted := propsOmitted(renderedFields, headerFields(schema, opts))

	regions := []ui.ViewNode{ledgerPropsRegion(snap, sections, opts, omitted, true, "", now)}
	for _, cp := range contentNodes {
		regions = append(regions, text("", "", ""), ledgerContentRegion(cp, 0, opts, true))
	}
	if schema.ShowTimeline {
		regions = append(regions, text("", "", ""), cutRows(ledgerTimelineRegion(snap.Timeline, 0, opts, true), width))
	}
	if !opts.RelationRows {
		regions = append(regions, columnRelationsRegion(sections, opts, width, now)...)
	}

	related := ui.ViewNode{
		ID:       "show.related",
		Kind:     ui.KindScroll,
		Props:    showScrollProps(ref, opts.RelatedScrollOffset),
		Children: []ui.ViewNode{{Kind: ui.KindVStack, Children: regions}},
	}
	badges, actions := showHeaderBadgesActions(snap, related, focusID, now, opts)

	title := Title(schema, rec)
	headerLines := columnTitleLines(title, badges, opts, width)
	if summary != "" {
		line := text("show.header.summary", " "+oneLine(summary, rowBudget(opts.Width, 1, 120, 12)), "muted")
		line.Props["wrap"] = false
		headerLines = append(headerLines, line)
	}
	headerLines = append(headerLines, columnRule("show.header.rule"))
	header := ui.ViewNode{
		ID:        "show.header",
		Kind:      ui.KindVStack,
		Focusable: true,
		Title:     title,
		Badges:    badges,
		Actions:   actions,
		Facts: map[string]any{
			"kind":  "header",
			"label": "title",
			"crumb": firstLine(title, 36),
			"copy":  title,
		},
		Children: headerLines,
	}
	if summary != "" {
		header.Props = map[string]any{"summary": summary}
	}

	facts := statusFacts(schema, rec)
	facts["kind"] = ref.Kind
	facts["showLayout"] = ShowLayoutColumn
	return ui.ViewNode{
		ID:    "show",
		Kind:  ui.KindVStack,
		Scope: ScopeShow,
		Facts: map[string]any{"kind": ref.Kind, "showLayout": ShowLayoutColumn},
		Children: []ui.ViewNode{
			{ID: "show.record", Kind: ui.KindVStack, Scope: ref.Kind, Ref: &ref, Facts: facts, Children: []ui.ViewNode{header, related}},
		},
	}
}

// columnTitleMin is the fewest title cells the one-line header keeps before
// its badges drop to a line of their own.
const columnTitleMin = 24

// columnTitleLines are the column header's title and badge rows. With one
// title line (opts.TitleLines 1) and a known width, the title is cut with
// "…" and the badges sit right-aligned on the same line while the title
// keeps columnTitleMin cells; otherwise the title wraps (showTitleLines) and
// the badges take the next line.
func columnTitleLines(title string, badges []ui.Badge, opts ShowOptions, width int) []ui.ViewNode {
	if opts.titleLines() != 1 || width <= 0 {
		return append(showTitleLines(title, opts), columnBadgeLine(badges, width))
	}
	ht := HeaderTitle{Prose: title}
	if opts.TitleAttachmentChips {
		ht = SplitHeaderTitle(title)
	}
	meta, metaSpans := badgeText(badges)
	avail := width - 2 // the lead cell and one cell of air on the right
	budget := avail - runeLen(meta) - 3
	var out []ui.ViewNode
	if meta == "" || budget < columnTitleMin {
		shown := oneLine(ht.Prose, avail)
		out = append(out, ui.ViewNode{ID: "show.header.title", Kind: ui.KindText, Props: map[string]any{
			"text": " " + shown, "wrap": false, "spans": []ui.ToneSpan{{From: 0, Tone: "accent"}},
		}})
		if meta != "" {
			out = append(out, columnBadgeLine(badges, width))
		}
	} else {
		shown := oneLine(ht.Prose, budget)
		gap := max(avail-runeLen(shown)-runeLen(meta), 3)
		line := " " + shown + strings.Repeat(" ", gap) + meta
		metaStart := runeLen(line) - runeLen(meta)
		spans := []ui.ToneSpan{{From: 0, To: metaStart, Tone: "accent"}}
		for _, sp := range metaSpans {
			spans = append(spans, ui.ToneSpan{From: sp.From + metaStart, To: sp.To + metaStart, Tone: sp.Tone})
		}
		out = append(out, ui.ViewNode{ID: "show.header.title", Kind: ui.KindText, Props: map[string]any{"text": line, "wrap": false, "spans": spans}})
	}
	if chips := showAttachmentChipLine(ht.Attachments, opts.Width); chips != nil {
		out = append(out, *chips)
	}
	return out
}

// columnBadgeLine is the header's badges on one line, each in its own tone,
// cut with "…" at the column width.
func columnBadgeLine(badges []ui.Badge, width int) ui.ViewNode {
	meta, metaSpans := badgeText(badges)
	spans := make([]ui.ToneSpan, 0, len(metaSpans))
	for _, sp := range metaSpans {
		spans = append(spans, ui.ToneSpan{From: sp.From + 1, To: sp.To + 1, Tone: sp.Tone})
	}
	line := cutLine(" "+meta, width)
	return ui.ViewNode{ID: "show.header.meta", Kind: ui.KindText, Props: map[string]any{"text": line, "wrap": false, "spans": spans}}
}

// badgeText is badges joined with " · ", each in its own tone (spans from
// the text's first cell).
func badgeText(badges []ui.Badge) (string, []ui.ToneSpan) {
	var sb strings.Builder
	var spans []ui.ToneSpan
	pos := 0
	for _, b := range badges {
		if b.Text == "" {
			continue
		}
		if pos > 0 {
			sb.WriteString(" · ")
			spans = append(spans, ui.ToneSpan{From: pos, To: pos + 3, Tone: "muted"})
			pos += 3
		}
		n := runeLen(b.Text)
		sb.WriteString(b.Text)
		if b.Tone != "" {
			spans = append(spans, ui.ToneSpan{From: pos, To: pos + n, Tone: b.Tone})
		}
		pos += n
	}
	return sb.String(), spans
}

// columnRule is one horizontal rule line across the column: a Markdown
// thematic break, which the renderer draws at the drawn width in the theme's
// border tone, so it never wraps and always spans the column.
func columnRule(id string) ui.ViewNode {
	return ui.ViewNode{ID: id, Kind: ui.KindMarkdown, Props: map[string]any{"markdown": "---"}}
}

// columnRelationsRegion is every relation section of the column layout: a
// blank line, the section's heading (title, count, status tally), then one
// line per related record with a rule line between records. The sections
// that hold nothing follow, one line each (or behind the empty fold).
func columnRelationsRegion(sections []section, opts ShowOptions, width int, now time.Time) []ui.ViewNode {
	var out, empty []section
	for _, sec := range sections {
		if len(sec.entries) == 0 {
			empty = append(empty, sec)
			continue
		}
		out = append(out, sec)
	}
	var nodes []ui.ViewNode
	for _, sec := range out {
		nodes = append(nodes, text("", "", ""), columnSection(sec, opts, width, now))
	}
	emptyPref := func(sec section) string { return fmt.Sprintf(" %s  0  ", sec.title) }
	if rows := emptySectionRows(empty, opts, emptyPref, " "); len(rows) > 0 {
		nodes = append(nodes, text("", "", ""), ui.ViewNode{ID: "show.sec.empty", Kind: ui.KindVStack, Title: "Empty sections", Children: rows})
	}
	return nodes
}

func columnSection(sec section, opts ShowOptions, width int, now time.Time) ui.ViewNode {
	title := " " + sec.title
	meta := fmt.Sprintf("  %d", len(sec.entries))
	if opts.SectionTallies {
		if tally := sectionTally(sec.entries); tally != "" {
			meta += "  " + tally
		}
	}
	head := cutLine(title+meta, max(width-1, 0)) // one cell of air on the right
	rows := []ui.ViewNode{{
		ID:   "show.sec." + sec.key + ".hdr",
		Kind: ui.KindText,
		Props: map[string]any{"text": head, "wrap": false, "spans": []ui.ToneSpan{
			{From: 0, To: runeLen(title), Tone: "accent"},
			{From: runeLen(title), Tone: "muted"},
		}},
	}}
	marker := sectionHasMarker(sec.entries, opts)
	for i, entry := range sec.entries {
		if i > 0 {
			rows = append(rows, columnRule(fmt.Sprintf("show.sec.%s.rule.%d", sec.key, i)))
		}
		rows = append(rows, columnEntryRow(sec, entry, opts, marker, width, now))
	}
	return ui.ViewNode{ID: "show.sec." + sec.key, Kind: ui.KindVStack, Title: sec.title, Traits: opts.sectionTraits(), Children: rows}
}

// columnEntryRow is one related record on one line: marker, status glyph and
// title on the left, its summary columns dimmed and right-aligned. The
// columns give way before the title is cut below showRowMinTitle; the title
// is cut with "…".
func columnEntryRow(sec section, entry sectionEntry, opts ShowOptions, markerColumn bool, width int, now time.Time) ui.ViewNode {
	ev := newEntryView(sec, entry, opts)
	markerText, markerTone := entryMarker(markerColumn, ev)
	lead := " " + markerText + ev.glyph + " "
	meta := entrySummaryCols(entry.schema, entry.rec, now)
	var line string
	if width <= 0 {
		line = lead + oneLine(ev.title, showRowFallbackTitle)
		if meta != "" {
			line += "   " + meta
		}
	} else {
		avail := width - runeLen(lead) - 1 // one cell of air on the right
		full := runeLen(oneLine(ev.title, 0))
		if meta != "" && avail-runeLen(meta)-2 < min(showRowMinTitle, full) {
			meta = ""
		}
		budget := avail
		if meta != "" {
			budget -= runeLen(meta) + 2
		}
		shown := oneLine(ev.title, max(budget, 1))
		line = lead + shown
		if meta != "" {
			line += strings.Repeat(" ", max(avail-runeLen(shown)-runeLen(meta), 2)) + meta
		}
	}

	markStart := 1
	glyphStart := markStart + runeLen(markerText)
	glyphEnd := glyphStart + runeLen(ev.glyph)
	metaStart := runeLen(line) - runeLen(meta)
	var spans []ui.ToneSpan
	if markerTone != "" {
		spans = append(spans, ui.ToneSpan{From: markStart, To: glyphStart, Tone: markerTone})
	}
	if ev.glyphTone != "" {
		spans = append(spans, ui.ToneSpan{From: glyphStart, To: glyphEnd, Tone: ev.glyphTone})
	}
	if ev.rowTone != "" {
		spans = append(spans, ui.ToneSpan{From: glyphEnd, To: metaStart, Tone: ev.rowTone})
	}
	if meta != "" {
		spans = append(spans, ui.ToneSpan{From: metaStart, Tone: "muted"})
	}
	t := entry.ref
	metaAt := 0
	if meta != "" {
		metaAt = metaStart
	}
	return entryCells(ui.ViewNode{
		ID:        entry.id,
		Kind:      ui.KindText,
		Scope:     entry.ref.Kind,
		Ref:       &t,
		Focusable: true,
		Unread:    ev.unread,
		Title:     ev.title,
		Props:     map[string]any{"text": line, "wrap": false, "spans": spans},
		Facts:     ev.facts,
	}, metaAt, opts.CellFocus)
}

// cutLine is s cut to width cells ending in "…", spacing kept; width <= 0
// keeps it whole.
func cutLine(s string, width int) string {
	r := []rune(s)
	if width <= 0 || len(r) <= width {
		return s
	}
	return string(r[:max(width-1, 0)]) + "…"
}

// cutRows cuts every text row of region to width, so each stays one line
// (a row's copy fact keeps its whole text).
func cutRows(region ui.ViewNode, width int) ui.ViewNode {
	for i, c := range region.Children {
		if line, ok := c.Props["text"].(string); ok && c.Kind == ui.KindText {
			region.Children[i].Props["text"] = cutLine(line, width-1)
		}
	}
	return region
}
