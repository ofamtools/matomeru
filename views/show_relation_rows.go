package views

import (
	"fmt"
	"strings"
	"time"

	"ofam.dev/ochazuke/ui"
)

// Relations as rows: with ShowOptions.RelationRows each relation section of
// a Show page is one more row of its Props list, in the same label/value
// columns as a property, instead of a separate Connections region. A
// single-valued relation is a reference field and is already a row that
// names its record (ledgerPropsRegion); every relation section is a list of
// records and its row reads "NOUN (count)". The row folds like a tree row:
// expanded (ShowOptions.ExpandedRelations), its records follow it, as cards
// in one bordered block with one rule between cards (RelationCards), else
// one line each.

// ScopeShowRelation is the scope of a relation row and of its expanded
// records: its fold keys (bindings) read facts.relationRow on the row and
// facts.relationCard on a record under it.
const ScopeShowRelation = "show.relation"

// relationRowID is the node ID of section key's relation row.
func relationRowID(key string) string { return "show.rel." + key }

// relationNoun is what a relation section's records are called: the plural
// of their noun when they share one, else the section's title.
func relationNoun(sec section) string {
	plural := ""
	for i, e := range sec.entries {
		p := e.schema.Plural
		if p == "" {
			p = e.schema.Title
		}
		if i > 0 && p != plural {
			plural = ""
			break
		}
		plural = p
	}
	if plural == "" {
		plural = sec.title
	}
	return strings.ToLower(plural)
}

// relationRowValue is a relation row's value: its fold caret, then
// "NOUN (count)".
func relationRowValue(sec section, expanded bool) string {
	caret := "▸"
	switch {
	case len(sec.entries) == 0:
		caret = "∅"
	case expanded:
		caret = "▾"
	}
	return fmt.Sprintf("%s %s (%d)", caret, relationNoun(sec), len(sec.entries))
}

// relationRows are the relation sections as Props rows, each with its
// expanded records under it; none without opts.RelationRows. pref is the
// row lead (the ledger margin or the stacked indent).
func relationRows(sections []section, opts ShowOptions, pref string, now time.Time) []ui.ViewNode {
	if !opts.RelationRows {
		return nil
	}
	var out []ui.ViewNode
	for _, sec := range sections {
		if len(sec.entries) == 0 && !opts.ShowEmptyRelations {
			continue
		}
		out = append(out, relationGroup(sec, opts, pref, now))
	}
	return out
}

// relationGroup is one relation row and, when it is expanded, its records.
func relationGroup(sec section, opts ShowOptions, pref string, now time.Time) ui.ViewNode {
	count := len(sec.entries)
	expanded := count > 0 && opts.ExpandedRelations[sec.key]
	value := relationRowValue(sec, expanded)
	line := fmt.Sprintf("%s%-14s %s", pref, sec.title, value)
	valStart := runeLen(pref) + 15
	valueTone := "ref"
	if count == 0 {
		valueTone = "muted"
	}
	facts := map[string]any{
		"kind":         "token",
		"tokenType":    "relation",
		"relationRow":  true,
		"label":        sec.title,
		"sectionKey":   sec.key,
		"sectionTitle": sec.title,
		"count":        count,
		"empty":        count == 0,
		"hasChildren":  count > 0,
		"expanded":     expanded,
		"folded":       count > 0 && !expanded,
		"foldKey":      sec.key,
		"copy":         sec.title + ": " + value,
		"crumb":        sec.title + " (" + fmt.Sprint(count) + ")",
	}
	if sec.targetKind != "" {
		facts["sectionKind"] = sec.targetKind
	}
	if sec.field != "" {
		facts["sectionField"] = sec.field
	}
	if sec.relKind != "" {
		facts["relationKind"] = sec.relKind
	}
	if tally := sectionTally(sec.entries); tally != "" && opts.SectionTallies {
		facts["tally"] = tally
	}
	row := ui.ViewNode{
		ID:        relationRowID(sec.key),
		Kind:      ui.KindText,
		Scope:     ScopeShowRelation, // a frame of its own: its facts reach the fold keys' guards
		Focusable: true,
		Title:     sec.title,
		Props: map[string]any{"text": line, "wrap": false, "spans": []ui.ToneSpan{
			{From: runeLen(pref), To: valStart, Tone: "muted"},
			{From: valStart, Tone: valueTone},
		}},
		Facts: facts,
	}
	children := []ui.ViewNode{row}
	if expanded {
		if opts.RelationCards {
			children = append(children, relationCardBlock(sec, opts, now))
		} else {
			children = append(children, relationLineBlock(sec, opts, pref, now))
		}
	}
	return ui.ViewNode{
		ID:       relationRowID(sec.key) + ".group",
		Kind:     ui.KindVStack,
		Title:    sec.title,
		Traits:   opts.sectionTraits(),
		Children: children,
	}
}

// relationCardFacts are an expanded record's facts: its relation row's
// (newEntryView) and the fold facts that name the row it sits under.
func relationCardFacts(sec section, ev entryView, cardID string) map[string]any {
	for k, v := range relationFoldFacts(sec, cardID) {
		ev.facts[k] = v
	}
	return ev.facts
}

// relationFoldFacts name the relation row an expanded record sits under.
func relationFoldFacts(sec section, cardID string) map[string]any {
	return map[string]any{"relationCard": true, "foldKey": sec.key, "foldRow": relationRowID(sec.key), "foldCard": cardID}
}

// relationFoldFrame wraps an expanded record's node in a show.relation
// frame holding its fold facts: a guard scoped show.relation reads the
// facts of the chain up to its own frame, so the record's frame (scoped by
// its kind) sits inside this one and the fold keys still see them.
func relationFoldFrame(sec section, node ui.ViewNode) ui.ViewNode {
	return ui.ViewNode{ID: node.ID + ".fold", Kind: ui.KindVStack, Scope: ScopeShowRelation,
		Facts: relationFoldFacts(sec, node.ID), Children: []ui.ViewNode{node}}
}

// relationCardBlock is an expanded relation's records as cards in ONE
// bordered block: the block's frame is the outer border, and one rule line
// (drawn across the block's whole inner width) is the only line between two
// cards, so no border is doubled and no blank line pads a card (CSS
// border-collapse). The block has no padding of its own; each card keeps
// one cell of air in its text.
func relationCardBlock(sec section, opts ShowOptions, now time.Time) ui.ViewNode {
	marker := sectionHasMarker(sec.entries, opts)
	var cards []ui.ViewNode
	for i, entry := range sec.entries {
		if i > 0 {
			cards = append(cards, columnRule(fmt.Sprintf("show.rel.%s.rule.%d", sec.key, i)))
		}
		cards = append(cards, relationFoldFrame(sec, relationCard(sec, entry, opts, marker, now)))
	}
	return ui.ViewNode{
		ID:       relationRowID(sec.key) + ".cards",
		Kind:     ui.KindVStack,
		Border:   true,
		Title:    sec.title,
		Facts:    map[string]any{"kind": "cards", "relationCards": true, "count": len(sec.entries)},
		Children: cards,
	}
}

// relationCard is one related record's card: its status glyph and title,
// then its summary columns and short ID, dimmed.
func relationCard(sec section, entry sectionEntry, opts ShowOptions, marker bool, now time.Time) ui.ViewNode {
	ev := newEntryView(sec, entry, opts)
	markerText, markerTone := entryMarker(marker, ev)
	lead := " " + markerText
	head := lead + ev.glyph + " " + oneLine(ev.title, 0)
	glyphStart := runeLen(lead)
	glyphEnd := glyphStart + runeLen(ev.glyph)
	var spans []ui.ToneSpan
	if markerTone != "" {
		spans = append(spans, ui.ToneSpan{From: 1, To: glyphStart, Tone: markerTone})
	}
	if ev.glyphTone != "" {
		spans = append(spans, ui.ToneSpan{From: glyphStart, To: glyphEnd, Tone: ev.glyphTone})
	}
	if ev.rowTone != "" {
		spans = append(spans, ui.ToneSpan{From: glyphEnd, Tone: ev.rowTone})
	}
	meta := strings.TrimSpace(entrySummaryCols(entry.schema, entry.rec, now) + "  " + shortRefID(entry.ref.ID))
	t := entry.ref
	return ui.ViewNode{
		ID:        entry.id,
		Kind:      ui.KindVStack,
		Scope:     entry.ref.Kind,
		Ref:       &t,
		Focusable: true,
		Unread:    ev.unread,
		Title:     ev.title,
		Facts:     relationCardFacts(sec, ev, entry.id),
		Children: []ui.ViewNode{
			{ID: entry.id + ".title", Kind: ui.KindText, Props: map[string]any{"text": head, "wrap": false, "spans": spans}},
			{ID: entry.id + ".meta", Kind: ui.KindText, Props: map[string]any{"text": "   " + meta, "wrap": false, "spans": []ui.ToneSpan{{From: 0, Tone: "muted"}}}},
		},
	}
}

// relationLineBlock is an expanded relation's records one line each
// (setting index.paneRelationCards off): the Connections region's rows,
// indented under their relation row.
func relationLineBlock(sec section, opts ShowOptions, pref string, now time.Time) ui.ViewNode {
	marker := sectionHasMarker(sec.entries, opts)
	indent := strings.Repeat(" ", runeLen(pref)+2)
	var rows []ui.ViewNode
	for _, entry := range sec.entries {
		ev := newEntryView(sec, entry, opts)
		markerText, markerTone := entryMarker(marker, ev)
		lead := indent + markerText
		line := lead + ev.glyph + " " + oneLine(ev.title, 0)
		if meta := entrySummaryCols(entry.schema, entry.rec, now); meta != "" {
			line += "   " + meta
		}
		spans := []ui.ToneSpan{}
		if markerTone != "" {
			spans = append(spans, ui.ToneSpan{From: runeLen(indent), To: runeLen(lead), Tone: markerTone})
		}
		if ev.glyphTone != "" {
			spans = append(spans, ui.ToneSpan{From: runeLen(lead), To: runeLen(lead) + runeLen(ev.glyph), Tone: ev.glyphTone})
		}
		t := entry.ref
		rows = append(rows, relationFoldFrame(sec, ui.ViewNode{
			ID:        entry.id,
			Kind:      ui.KindText,
			Scope:     entry.ref.Kind,
			Ref:       &t,
			Focusable: true,
			Unread:    ev.unread,
			Title:     ev.title,
			Props:     map[string]any{"text": line, "wrap": false, "spans": spans},
			Facts:     relationCardFacts(sec, ev, entry.id),
		}))
	}
	return ui.ViewNode{ID: relationRowID(sec.key) + ".lines", Kind: ui.KindVStack, Children: rows}
}
