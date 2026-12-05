package views

import (
	"fmt"
	"strings"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/traits"
	"ofam.dev/ochazuke/ui"
)

// Show layout names (settings.json `show.layout`).
const (
	ShowLayoutLedger  = "ledger"
	ShowLayoutStacked = "stacked"
	ShowLayoutClassic = "classic"

	defaultLedgerMarginWidth = 16
	defaultStackedBelowCols  = 100
)

// sectionEntry captures one related item in a Show page relation section so
// both classic card layout and borderless 1-line ledger layout project from
// the exact same queried data with zero duplicate SQLite lookups.
type sectionEntry struct {
	id     string
	ref    core.Ref
	schema data.Schema
	rec    *data.Record // nil when target is an unstored ref (e.g. a tag)
	pres   data.ResolvedPresentation
	place  *data.RelationPlace // the stored relation of a relation section's row
}

func (o ShowOptions) effectiveLayout() string {
	layout := o.Layout
	if layout == "" {
		layout = ShowLayoutLedger
	}
	threshold := o.StackedBelowCols
	if threshold <= 0 {
		threshold = defaultStackedBelowCols
	}
	if layout == ShowLayoutLedger && o.Width > 0 && o.Width < threshold {
		return ShowLayoutStacked
	}
	return layout
}

func (o ShowOptions) marginWidth() int {
	if o.MarginWidth > 0 {
		return o.MarginWidth
	}
	return defaultLedgerMarginWidth
}

func ledgerMargin(label string, width int) string {
	rs := []rune(label)
	if len(rs) > width-1 {
		rs = append(rs[:max(width-2, 0)], '…')
	}
	pad := max(width-len(rs), 1)
	return string(rs) + strings.Repeat(" ", pad) + "│ "
}

func shortRefID(id string) string {
	rs := []rune(id)
	if len(rs) <= 6 {
		return id
	}
	return string(rs[:6])
}

func formatRelativeAge(t time.Time, now time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := now.Sub(t)
	if d < 0 {
		d = -d
		switch {
		case d < time.Hour:
			return fmt.Sprintf("in %dm", max(int(d.Minutes()), 1))
		case d < 24*time.Hour:
			return fmt.Sprintf("in %dh", int(d.Hours()))
		default:
			return fmt.Sprintf("in %dd", int(d.Hours()/24))
		}
	}
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	case d < 30*24*time.Hour:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	default:
		return t.Local().Format("2006-01-02")
	}
}

// sectionTally computes a compact status tally string (e.g. "1 doing · 2 todo")
// purely from target schemas' StatusColumns — zero noun special cases.
func sectionTally(entries []sectionEntry) string {
	if len(entries) == 0 {
		return ""
	}
	var order []string
	counts := map[string]int{}
	for _, e := range entries {
		if e.rec == nil {
			continue
		}
		colName, _, ok := e.schema.PrimaryStatusField()
		if !ok {
			continue
		}
		val := strings.TrimSpace(e.rec.Text(colName))
		if val == "" {
			continue
		}
		if _, seen := counts[val]; !seen {
			order = append(order, val)
		}
		counts[val]++
	}
	if len(order) == 0 {
		return ""
	}
	parts := make([]string, 0, min(len(order), 3))
	for _, k := range order {
		if len(parts) >= 3 {
			break
		}
		parts = append(parts, fmt.Sprintf("%d %s", counts[k], k))
	}
	return strings.Join(parts, " · ")
}

// entryStatusStyle derives the left status glyph, glyph tone, row tone, and
// ended state purely from the target schema's StatusColumns and GutterRules.
func entryStatusStyle(schema data.Schema, rec *data.Record) (glyph, glyphTone, rowTone string, ended bool) {
	if rec == nil {
		return "•", "muted", "", false
	}
	if colName, _, ok := schema.PrimaryStatusField(); ok {
		if col, hasCol := schema.StatusColumn(colName); hasCol {
			val := rec.Text(colName)
			if sv, found := col.Value(val); found {
				glyph = sv.Icon
				glyphTone = badgeTone(sv.Tone)
				rowTone = badgeTone(sv.RowTone)
				ended = sv.Ends
				if ended && rowTone == "" {
					rowTone = "muted"
				}
			}
		}
	}
	if glyph == "" {
		st := ResolveRecordStyle(schema, *rec, DefaultStyleOptions())
		glyph = st.Icon
		if glyphTone == "" {
			glyphTone = badgeTone(st.IconTone)
		}
		if rowTone == "" {
			rowTone = badgeTone(st.RowTone)
		}
	}
	if glyph == "" {
		glyph = "•"
	}
	return glyph, glyphTone, rowTone, ended
}

// entrySummaryCols renders up to 2 compact right-side columns from the target
// schema's DefaultColumns (skipping the summary/title field and status field).
func entrySummaryCols(schema data.Schema, rec *data.Record, now time.Time) string {
	if rec == nil {
		return ""
	}
	statusField, _, _ := schema.PrimaryStatusField()
	var parts []string
	for _, col := range schema.DefaultColumns {
		if col == "" || col == schema.SummaryField || col == "title" || col == "name" || col == statusField || col == FlagsField {
			continue
		}
		v, ok := rec.Value(col)
		if !ok || v == nil {
			continue
		}
		if _, isRef := data.AsRef(v); isRef {
			continue
		}
		s := firstLine(data.Text(v), 22)
		if s == "" {
			continue
		}
		parts = append(parts, s)
		if len(parts) >= 2 {
			break
		}
	}
	if len(parts) == 0 && !rec.UpdatedAt.IsZero() {
		parts = append(parts, formatRelativeAge(rec.UpdatedAt, now))
	}
	return strings.Join(parts, "  ")
}

// ledgerPropsRegion builds the borderless Props region (region 1) with
// focusable scalar, path, and reference tokens carrying truthful copy facts.
// heading is the stacked layout's heading row ("" draws none).
// With opts.RelationRows the relation sections follow the properties as rows
// of the same list (relationRows).
func ledgerPropsRegion(snap data.ShowSnapshot, sections []section, opts ShowOptions, omitted map[string]bool, stacked bool, heading string, now time.Time) ui.ViewNode {
	schema, rec := snap.Schema, snap.Record

	mw := opts.marginWidth()
	var rows []ui.ViewNode
	rows = append(rows, propsHeadingRows(stacked, heading)...)
	firstRow := true
	prefixFor := func() string {
		if stacked {
			return "  "
		}
		if firstRow {
			firstRow = false
			return ledgerMargin("1 PROPS", mw)
		}
		return ledgerMargin("", mw)
	}

	var copyLines []string
	for _, row := range ShowPropRows(snap, opts, omitted) {
		name, v, label, fspec := row.Name, row.Value, row.Label, row.Spec
		key := data.PropertyKey(rec.Kind, row.Field)
		if !row.Has {
			rows = append(rows, ledgerEmptyRow(row, key, prefixFor(), stacked))
			continue
		}

		if target, ok := data.AsRef(v); ok {
			title, statusBadges, missing := ledgerRefTitle(snap.FieldLinks[name], target, opts)
			pref := prefixFor()
			shownTitle := fitRefTitle(title, target, runeLen(pref), opts)
			line := fmt.Sprintf("%s%-14s → %s (%s)", pref, label, shownTitle, data.RefText(target))
			if opts.DeclarativePresentations {
				line = fmt.Sprintf("%s%-14s → %s", pref, label, shownTitle)
			}
			copyLines = append(copyLines, label+": "+data.RefText(target))
			t := target
			rows = append(rows, ui.ViewNode{
				ID:        "show.field." + name,
				Kind:      ui.KindText,
				Scope:     ScopeShowField, // field keys (edit, o follows) on its row
				Ref:       &t,
				Focusable: true,
				Title:     title,
				Badges:    append([]ui.Badge{{Text: label, Tone: "accent"}, {Text: firstLine(title, 28), Tone: "ref"}}, statusBadges...),
				Props: map[string]any{
					"text": line,
					"wrap": false,
					"spans": []ui.ToneSpan{
						{From: 0, To: len([]rune(prefixForEmpty(stacked, mw))), Tone: "muted"},
					},
				},
				Facts: map[string]any{
					"kind":      "token",
					"tokenType": "ref",
					"field":     name,
					"label":     label,
					"link":      true,
					"missing":   missing,
					"hasRef":    true,
					"copy":      data.RefText(target),
					"crumb":     label + ": " + firstLine(title, 28),
					"fieldType": string(fspec.Type),
					"refField":  true,
					"key":       key,
				},
			})
			continue
		}

		raw := strings.TrimSpace(data.Text(v))
		text, full := ledgerValueText(snap, name, fspec, v, raw, opts)
		pref := prefixFor()
		local := ""
		if _, isLocal := rec.Local[row.Field]; isLocal {
			local = "  (local)"
		}
		shown := oneLine(text, rowBudget(opts.Width, runeLen(pref)+15+runeLen(local)+2, 88, 12)) + local
		tokenType := "text"
		tone := ""
		facts := map[string]any{
			"kind":  "token",
			"field": row.Field,
			"label": label,
			"copy":  raw,
			"crumb": label + ": " + firstLine(text, 28),
			"key":   key,
		}
		if row.Name != row.Field {
			facts["subField"] = row.Name
		}
		cut := shown
		shown, tone = fieldEditFacts(facts, fspec, v, shown, tone)
		if fspec.Type == core.ParamPath {
			tokenType = "path"
			tone = "info"
			facts["path"] = raw
		} else if icon, iconTone, ok := statusGlyph(schema, name, raw, facts); ok {
			tokenType = "status"
			tone = badgeTone(iconTone)
			shown = icon + " " + shown
		}
		facts["tokenType"] = tokenType
		copyLines = append(copyLines, label+": "+raw)

		line := fmt.Sprintf("%s%-14s %s", pref, label, shown)
		valStart := len([]rune(pref)) + 15
		if wrapsValue(opts, shown, cut, tokenType, local) {
			line = wrapFieldValue(line[:len(line)-len(shown)], full, valStart, opts.Width)
		}
		var spans []ui.ToneSpan
		if !stacked && strings.HasPrefix(pref, "1 PROPS") {
			spans = append(spans, ui.ToneSpan{From: 0, To: 7, Tone: "accent"})
		}
		spans = append(spans, ui.ToneSpan{From: len([]rune(pref)), To: valStart, Tone: "muted"})
		if tone != "" {
			spans = append(spans, ui.ToneSpan{From: valStart, Tone: tone})
		}
		rows = append(rows, ui.ViewNode{
			ID:        "show.prop." + name,
			Kind:      ui.KindText,
			Scope:     ScopeShowField,
			Focusable: true,
			Title:     shown,
			Props:     map[string]any{"text": line, "wrap": false, "spans": spans},
			Facts:     facts,
		})
	}
	rows = fieldCellRows(rows, rec.Kind, runeLen(prefixForEmpty(stacked, mw))+labelColumn, opts.CellFocus)
	rows = append(rows, relationRows(sections, opts, prefixForEmpty(stacked, mw), now)...)

	if len(rows) == 0 {
		rows = append(rows, text("show.props.empty", prefixFor()+"—", "muted"))
	}
	return ui.ViewNode{
		ID:    "show.props",
		Kind:  ui.KindVStack,
		Title: "Props",
		Facts: map[string]any{
			"kind":  "region",
			"label": "props",
			"crumb": "Props",
			"copy":  strings.Join(copyLines, "\n"),
		},
		Children: rows,
	}
}

// ledgerEmptyRow is the Props row of a property that holds no value ("—"):
// the same focusable, editable row as one that holds a value.
func ledgerEmptyRow(row ShowPropRow, key, pref string, stacked bool) ui.ViewNode {
	facts := map[string]any{
		"kind":      "token",
		"tokenType": "empty",
		"field":     row.Field,
		"label":     row.Label,
		"empty":     true,
		"crumb":     row.Label,
		"key":       key,
	}
	if row.Name != row.Field {
		facts["subField"] = row.Name
	}
	shown, tone := fieldEditFacts(facts, row.Spec, row.Value, "—", "muted")
	line := fmt.Sprintf("%s%-14s %s", pref, row.Label, shown)
	valStart := len([]rune(pref)) + 15
	var spans []ui.ToneSpan
	if !stacked && strings.HasPrefix(pref, "1 PROPS") {
		spans = append(spans, ui.ToneSpan{From: 0, To: 7, Tone: "accent"})
	}
	spans = append(spans, ui.ToneSpan{From: len([]rune(pref)), To: valStart, Tone: "muted"}, ui.ToneSpan{From: valStart, Tone: tone})
	return ui.ViewNode{
		ID:        "show.prop." + row.Name,
		Kind:      ui.KindText,
		Scope:     ScopeShowField,
		Focusable: true,
		Title:     shown,
		Props:     map[string]any{"text": line, "wrap": false, "spans": spans},
		Facts:     facts,
	}
}

// propsHeadingRows is the stacked Props region's heading row, when it has one.
func propsHeadingRows(stacked bool, heading string) []ui.ViewNode {
	if !stacked || heading == "" {
		return nil
	}
	return []ui.ViewNode{text("show.props.heading", heading, "accent")}
}

func prefixForEmpty(stacked bool, mw int) string {
	if stacked {
		return "  "
	}
	return ledgerMargin("", mw)
}

// ledgerContentRegion converts a content panel node into a borderless full-body
// ledger region preserving ID "show.content.<name>" and full Markdown text.
func ledgerContentRegion(panel ui.ViewNode, regionNum int, opts ShowOptions, stacked bool) ui.ViewNode {
	name, _ := panel.Facts["contentField"].(string)
	format, _ := panel.Facts["showFormat"].(string)
	raw := ""
	if len(panel.Children) > 0 {
		if md, ok := panel.Children[0].Props["markdown"].(string); ok {
			raw = md
		} else if txt, ok := panel.Children[0].Props["text"].(string); ok {
			raw = txt
		}
	}
	lineCount := 0
	if trimmed := strings.TrimSpace(raw); trimmed != "" {
		lineCount = strings.Count(trimmed, "\n") + 1
	}
	heading := regionHeading(regionNum, panel.Title)
	meta := ""
	if lineCount > 0 {
		meta = fmt.Sprintf("   %d lines · in full", lineCount)
		if lineCount == 1 {
			meta = "   1 line · in full"
		}
	}
	headerLine := ui.ViewNode{
		ID:   panel.ID + ".heading",
		Kind: ui.KindText,
		Props: map[string]any{
			"text": heading + meta,
			"spans": []ui.ToneSpan{
				{From: 0, To: len([]rune(heading)), Tone: "accent"},
				{From: len([]rune(heading)), Tone: "muted"},
			},
		},
	}

	children := make([]ui.ViewNode, 0, len(panel.Children)+1)
	if stacked {
		children = append(children, headerLine)
		children = append(children, panel.Children...)
	} else {
		// Borderless ledger region: heading line + full-width body underneath
		// so wide Markdown tables & code blocks get maximum horizontal space.
		children = append(children, headerLine)
		children = append(children, panel.Children...)
	}

	facts := map[string]any{
		"kind":         "body",
		"contentField": name,
		"showFormat":   format,
		"lineCount":    lineCount,
		"label":        strings.ToLower(panel.Title),
		"crumb":        panel.Title,
		"copy":         raw,
	}
	if p, ok := panel.Facts["path"].(string); ok && p != "" {
		facts["path"] = p
		facts["tokenType"] = "path"
	}
	return ui.ViewNode{
		ID:        panel.ID,
		Kind:      ui.KindVStack,
		Scope:     "show.content",
		Title:     panel.Title,
		Focusable: true,
		Facts:     facts,
		Children:  children,
	}
}

// sectionTraits are the traits a relation section declares: filter, unless
// show.sectionFilter turned it off.
func (o ShowOptions) sectionTraits() []string {
	if !o.FilterSections {
		return nil
	}
	return []string{traits.TraitFilter}
}

// ledgerConnectionsRegion renders all filled relation sections as compact 1-line
// borderless rows (group label on row 0 only, status glyph on left, zero type
// badges) and collapses empty relation sections behind one focusable fold row.
func ledgerConnectionsRegion(sections []section, regionNum int, opts ShowOptions, stacked bool, now time.Time) ui.ViewNode {
	mw := opts.marginWidth()

	var filled, empty []section
	totalLinked := 0
	for _, sec := range sections {
		if len(sec.entries) > 0 {
			filled = append(filled, sec)
			totalLinked += len(sec.entries)
		} else {
			empty = append(empty, sec)
		}
	}

	heading := fmt.Sprintf("%d CONNECTIONS", regionNum)
	metaParts := []string{fmt.Sprintf("%d linked", totalLinked)}
	if len(filled) > 0 {
		metaParts = append(metaParts, fmt.Sprintf("%d groups", len(filled)))
	}
	if len(empty) > 0 {
		metaParts = append(metaParts, fmt.Sprintf("%d empty", len(empty)))
	}
	var children []ui.ViewNode
	children = append(children, ui.ViewNode{
		ID:   "show.connections.heading",
		Kind: ui.KindText,
		Props: map[string]any{
			"text": heading + "   " + strings.Join(metaParts, " · "),
			"spans": []ui.ToneSpan{
				{From: 0, To: len([]rune(heading)), Tone: "accent"},
				{From: len([]rune(heading)), Tone: "muted"},
			},
		},
	})

	groupLabelsOnce := opts.GroupLabelsOnce
	for _, sec := range filled {
		tally := ""
		if opts.SectionTallies {
			tally = sectionTally(sec.entries)
		}
		groupHeader := fmt.Sprintf("%s %d", sec.title, len(sec.entries))
		var secRows []ui.ViewNode
		if stacked {
			hdrText := "  " + groupHeader
			if tally != "" {
				hdrText += "  (" + tally + ")"
			}
			secRows = append(secRows, text("show.sec."+sec.key+".hdr", hdrText, "accent"))
		}

		secHasMarker := sectionHasMarker(sec.entries, opts)
		for i, entry := range sec.entries {
			ev := newEntryView(sec, entry, opts)
			glyph, glyphTone, rowTone := ev.glyph, ev.glyphTone, ev.rowTone
			title, unread, facts := ev.title, ev.unread, ev.facts

			var pref string
			if stacked {
				pref = "    "
			} else if i == 0 || !groupLabelsOnce {
				pref = ledgerMargin(groupHeader, mw)
			} else if i == 1 && tally != "" {
				pref = ledgerMargin(tally, mw)
			} else {
				pref = ledgerMargin("", mw)
			}

			cols := entrySummaryCols(entry.schema, entry.rec, now)
			markerText, markerTone := entryMarker(secHasMarker, ev)
			fixedLen := runeLen(pref) + runeLen(markerText) + runeLen(glyph) + 1 + 3
			rowTitle, suffix := fitEntryRow(title, cols, shortRefID(entry.ref.ID), fixedLen, opts.Width)
			bodyText := fmt.Sprintf("%s%s %s", markerText, glyph, rowTitle)
			line := fmt.Sprintf("%s%s   %s", pref, bodyText, suffix)

			prefLen := len([]rune(pref))
			glyphStart := prefLen + len([]rune(markerText))
			glyphEnd := glyphStart + len([]rune(glyph))
			suffixStart := len([]rune(line)) - len([]rune(suffix))
			var spans []ui.ToneSpan
			if !stacked && i == 0 {
				spans = append(spans, ui.ToneSpan{From: 0, To: max(prefLen-2, 0), Tone: "accent"})
			} else {
				spans = append(spans, ui.ToneSpan{From: 0, To: prefLen, Tone: "muted"})
			}
			if markerTone != "" {
				spans = append(spans, ui.ToneSpan{From: prefLen, To: glyphStart, Tone: markerTone})
			}
			if glyphTone != "" {
				spans = append(spans, ui.ToneSpan{From: glyphStart, To: glyphEnd, Tone: glyphTone})
			}
			if rowTone != "" {
				spans = append(spans, ui.ToneSpan{From: glyphEnd, To: suffixStart, Tone: rowTone})
			}
			spans = append(spans, ui.ToneSpan{From: suffixStart, Tone: "muted"})

			t := entry.ref
			secRows = append(secRows, ui.ViewNode{
				ID:        entry.id,
				Kind:      ui.KindText,
				Scope:     entry.ref.Kind,
				Ref:       &t,
				Focusable: true,
				Unread:    unread,
				Title:     title,
				Props:     map[string]any{"text": line, "wrap": false, "spans": spans},
				Facts:     facts,
			})
		}
		children = append(children, ui.ViewNode{
			ID:       "show.sec." + sec.key,
			Kind:     ui.KindVStack,
			Title:    sec.title,
			Traits:   opts.sectionTraits(), // / narrows the section's rows
			Children: secRows,
		})
	}

	emptyPref := func(sec section) string {
		if stacked {
			return "  "
		}
		return ledgerMargin(sec.title+" 0", mw)
	}
	foldPref := "  "
	if !stacked {
		foldPref = ledgerMargin("", mw)
	}
	children = append(children, emptySectionRows(empty, opts, emptyPref, foldPref)...)

	return ui.ViewNode{
		ID:    "show.connections",
		Kind:  ui.KindVStack,
		Title: "Connections",
		Facts: map[string]any{
			"kind":  "region",
			"label": "connections",
			"crumb": "Connections",
			"count": totalLinked,
			"empty": totalLinked == 0,
		},
		Children: children,
	}
}

// showBody is the container the Show page's regions sit in: one scroll
// column, or for the classic layout two columns, the Props region on the
// left and the other regions on the right. The regions are the same nodes
// either way.
func showBody(ref core.Ref, regions []ui.ViewNode, classic bool, opts ShowOptions) ui.ViewNode {
	column := func(id string, offset *int, nodes []ui.ViewNode) ui.ViewNode {
		return ui.ViewNode{ID: id, Kind: ui.KindScroll, Props: showScrollProps(ref, offset),
			Children: []ui.ViewNode{{Kind: ui.KindVStack, Children: nodes}}}
	}
	if !classic || len(regions) == 0 {
		return column("show.related", opts.RelatedScrollOffset, regions)
	}
	rest := regions[1:]
	if len(rest) > 0 && rest[0].ID == "" {
		rest = rest[1:] // the blank line between Props and the next region
	}
	return ui.ViewNode{ID: "show.body", Kind: ui.KindSplit, Ratio: 0.42, Gap: 1, Children: []ui.ViewNode{
		column("show.props.scroll", opts.PropsScrollOffset, regions[:1]),
		column("show.related", opts.RelatedScrollOffset, rest),
	}}
}

func ledgerTimelineRegion(entries []data.TimelineEntry, regionNum int, opts ShowOptions, stacked bool) ui.ViewNode {
	mw := opts.marginWidth()
	heading := regionHeading(regionNum, "Timeline")
	children := []ui.ViewNode{{
		ID:   "show.timeline.heading",
		Kind: ui.KindText,
		Props: map[string]any{
			"text": fmt.Sprintf("%s   %d events", heading, len(entries)),
			"spans": []ui.ToneSpan{
				{From: 0, To: len([]rune(heading)), Tone: "accent"},
				{From: len([]rune(heading)), Tone: "muted"},
			},
		},
	}}
	for i, e := range entries {
		at := e.At.Format(timeLayout)
		pref := "  "
		if !stacked {
			pref = ledgerMargin(at, mw)
		}
		what := timelineWhat(e)
		line := fmt.Sprintf("%s%s %s  %s", pref, timelineKindGlyph(e), e.Kind, what)
		children = append(children, ui.ViewNode{
			ID:        fmt.Sprintf("show.timeline.row.%d", i),
			Kind:      ui.KindText,
			Focusable: true,
			Props: map[string]any{
				"text":  line,
				"spans": []ui.ToneSpan{{From: 0, To: len([]rune(pref)), Tone: "muted"}},
			},
			Facts: map[string]any{
				"kind":   "row",
				"hasRef": false,
				"copy":   strings.TrimSpace(at + " " + what),
			},
		})
	}
	if len(entries) == 0 {
		children = append(children, text("show.timeline.rows", prefixForEmpty(stacked, mw)+"nothing logged yet", "muted"))
	}
	return ui.ViewNode{
		ID:       "show.timeline",
		Kind:     ui.KindVStack,
		Title:    "Activity",
		Badges:   []ui.Badge{{Text: fmt.Sprintf("%d", len(entries))}},
		Facts:    map[string]any{"kind": "region", "label": "activity", "crumb": "Activity", "entries": timelineFacts(entries)},
		Children: children,
	}
}

// showViewLedger renders the council-winning borderless single-column "ledger
// outline" Show page (or auto-stacked variant on narrow terminals).
func showViewLedger(snap data.ShowSnapshot, sections []section, focusID string, opts ShowOptions) ui.ViewNode {
	schema, rec := snap.Schema, snap.Record
	ref := rec.Ref()
	now := time.Now()
	layoutMode := opts.effectiveLayout()
	classic := layoutMode == ShowLayoutClassic
	stacked := layoutMode == ShowLayoutStacked

	var contentNodes []ui.ViewNode
	var renderedFields map[string]bool
	if opts.ShowContent {
		contentNodes, renderedFields = contentPanels(schema, rec, opts)
	}

	var regions []ui.ViewNode
	var regionIndex []string
	regionNum := 1

	// 1. Props (without the fields the header already shows)
	summary := headerSummary(schema, rec, renderedFields, opts, ledgerPropsLists(schema))
	omitted := propsOmitted(renderedFields, headerFields(schema, opts))
	regions = append(regions, ledgerPropsRegion(snap, sections, opts, omitted, stacked || classic, "1 PROPS", now))
	regionIndex = append(regionIndex, fmt.Sprintf("%d Props", regionNum))
	regionNum++

	// 2. Body (one full-length region per body field, never truncated)
	for _, cp := range contentNodes {
		regions = append(regions, text("", "", ""))
		regions = append(regions, ledgerContentRegion(cp, regionNum, opts, stacked))
		regionIndex = append(regionIndex, fmt.Sprintf("%d %s", regionNum, cp.Title))
		regionNum++
	}

	// 3. Timeline (when schema declares ShowTimeline, placed ahead of Connections so activity is visible immediately)
	if schema.ShowTimeline {
		regions = append(regions, text("", "", ""))
		regions = append(regions, ledgerTimelineRegion(snap.Timeline, regionNum, opts, stacked))
		regionIndex = append(regionIndex, fmt.Sprintf("%d Timeline", regionNum))
		regionNum++
	}

	// 4. Connections (1-line rows + collapsed empty fold), unless the
	// relations are Props rows
	if !opts.RelationRows {
		regions = append(regions, text("", "", ""))
		regions = append(regions, ledgerConnectionsRegion(sections, regionNum, opts, stacked, now))
		regionIndex = append(regionIndex, fmt.Sprintf("%d Connections", regionNum))
	}

	// Subtle end marker
	regions = append(regions, text("", "", ""))
	regions = append(regions, text("show.end", fmt.Sprintf("~ end of %s %s", strings.ToLower(KindLabel(schema, rec)), shortRefID(rec.ID)), "muted"))

	related := showBody(ref, regions, classic, opts)

	badges, actions := showHeaderBadgesActions(snap, related, focusID, now, opts)

	title := Title(schema, rec)
	badgeParts := make([]string, 0, len(badges))
	for _, b := range badges {
		if b.Text != "" {
			badgeParts = append(badgeParts, b.Text)
		}
	}
	headerLines := append(showTitleLines(title, opts), headerMetaLines(badgeParts, regionIndex, opts.Width)...)
	if summary != "" {
		line := text("show.header.summary", " "+oneLine(summary, rowBudget(opts.Width, 1, 120, 12)), "muted")
		line.Props["wrap"] = false
		headerLines = append(headerLines, line)
	}
	actionParts := make([]string, 0, len(actions))
	for _, act := range actions {
		actionParts = append(actionParts, act.Key+" "+act.Label)
	}
	headerLines = append(headerLines, text("show.header.actions", " "+strings.Join(actionParts, "  "), "muted"))
	headerLines = append(headerLines, text("show.header.rule", " "+strings.Repeat("─", 72), "muted"))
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
	facts["showLayout"] = layoutMode
	return ui.ViewNode{
		ID:    "show",
		Kind:  ui.KindVStack,
		Scope: ScopeShow,
		Facts: map[string]any{"kind": ref.Kind, "showLayout": layoutMode},
		Children: []ui.ViewNode{
			{ID: "show.record", Kind: ui.KindVStack, Scope: ref.Kind, Ref: &ref, Facts: facts, Children: []ui.ViewNode{header, related}},
		},
	}
}

// wrapFieldValue is a field row whose value wraps under its label: lead (the
// margin and the label) then the value's words wrapped at width, each
// further line indented to the value's column. width <= 0 keeps one line.
func wrapFieldValue(lead, raw string, valStart, width int) string {
	avail := width - showRowGutter - valStart
	if width <= 0 || avail < 12 {
		return lead + oneLine(raw, 0)
	}
	lines := wrapTitle(raw, avail, 0)
	if len(lines) == 0 {
		return lead
	}
	return lead + strings.Join(lines, "\n"+strings.Repeat(" ", valStart))
}

// statusGlyph is a status column's glyph and tone for a Props row: only a
// field that is one of schema's status columns and not a toggle takes one
// (StatusIndicator's "·" is a status column's unknown value, not a mark for
// every field).
func statusGlyph(schema data.Schema, name, raw string, facts map[string]any) (icon, tone string, ok bool) {
	if _, isStatus := schema.StatusColumn(name); !isStatus || facts["toggle"] == true {
		return "", "", false
	}
	icon, _, tone, _ = StatusIndicator(schema, name, raw)
	return icon, tone, icon != ""
}

// wrapsValue reports whether a Props row's value wraps under its label:
// opts.WrapFieldRows and a plain text value (shown as cut, no local mark).
func wrapsValue(opts ShowOptions, shown, cut, tokenType, local string) bool {
	return opts.WrapFieldRows && shown == cut && tokenType == "text" && local == ""
}
