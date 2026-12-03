package views

import (
	"fmt"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
)

// entryView is what every Show layout that draws a relation section as rows
// knows about one related record: its title, status glyph and tones, read
// and star marks, and the row's facts (the keys of the record's kind and of
// its section read them).
type entryView struct {
	title                     string
	glyph, glyphTone, rowTone string
	unread, starred           bool
	facts                     map[string]any
}

func newEntryView(sec section, entry sectionEntry, opts ShowOptions) entryView {
	glyph, glyphTone, rowTone, ended := entryStatusStyle(entry.schema, entry.rec)
	ev := entryView{title: entry.ref.ID, glyph: glyph, glyphTone: glyphTone, rowTone: rowTone}
	if opts.DeclarativePresentations && entry.pres.Label != "" {
		ev.title = entry.pres.Label
	}
	facts := map[string]any{
		"kind":   "row",
		"hasRef": true,
		"group":  sec.title,
		"done":   ended,
		"copy":   data.RefText(entry.ref),
	}
	if entry.rec != nil {
		ev.title = Title(entry.schema, *entry.rec)
		ev.unread = entry.rec.IsUnreadBy(entry.schema.UnreadField)
		ev.starred = entry.rec.StarStatus == data.StarStarred
		for k, v := range statusFacts(entry.schema, *entry.rec) {
			facts[k] = v
		}
	}
	facts["crumb"] = firstLine(ev.title, 36)
	if sec.targetKind != "" {
		facts["sectionKind"] = sec.targetKind
	}
	if sec.field != "" {
		facts["sectionField"] = sec.field
	}
	if sec.relKind != "" {
		facts["relationKind"] = sec.relKind
	}
	facts["sectionKey"] = sec.key
	ev.facts = facts
	return ev
}

// sectionHasMarker reports whether any entry is unread or starred, so the
// section's rows keep a marker column.
func sectionHasMarker(entries []sectionEntry) bool {
	for _, entry := range entries {
		if entry.rec != nil && (entry.rec.IsUnreadBy(entry.schema.UnreadField) || entry.rec.StarStatus == data.StarStarred) {
			return true
		}
	}
	return false
}

// entryMarker is a row's marker cell and its tone: an unread dot, a star,
// or blank cells when the section keeps the column; nothing otherwise.
func entryMarker(column, unread, starred bool) (string, string) {
	switch {
	case !column:
		return "", ""
	case unread:
		return "● ", "warning"
	case starred:
		return "★ ", "warning"
	default:
		return "  ", ""
	}
}

// regionHeading is a region's heading: numbered ("2 BODY") when num is
// positive, the title alone otherwise.
func regionHeading(num int, title string) string {
	if num <= 0 {
		return strings.ToUpper(title)
	}
	return fmt.Sprintf("%d %s", num, strings.ToUpper(title))
}

// emptySectionRows are the rows of the relation sections that hold nothing:
// one focusable row each ("∅ none · n adds"), or with HideEmptyRelations one
// fold row before them (shown only when the fold is expanded). pref is a
// section row's lead, foldPref the fold row's.
func emptySectionRows(empty []section, opts ShowOptions, pref func(section) string, foldPref string) []ui.ViewNode {
	if len(empty) == 0 || !opts.ShowEmptyRelations {
		return nil
	}
	var out []ui.ViewNode
	if opts.HideEmptyRelations {
		out = append(out, emptyFoldRow(empty, opts, foldPref))
		if !opts.EmptyFoldExpanded {
			return out
		}
	}
	for _, sec := range empty {
		out = append(out, emptySectionRow(sec, pref(sec)))
	}
	return out
}

func emptyFoldRow(empty []section, opts ShowOptions, pref string) ui.ViewNode {
	names := make([]string, 0, len(empty))
	for _, sec := range empty {
		names = append(names, sec.title)
	}
	caret, hint := "▸", "space to show"
	if opts.EmptyFoldExpanded {
		caret, hint = "▾", "space to hide"
	}
	foldLine := fmt.Sprintf("%s%s %d empty  (%s)  · %s", pref, caret, len(empty), strings.Join(names, " · "), hint)
	return ui.ViewNode{
		ID:        "show.fold.empty",
		Kind:      ui.KindText,
		Scope:     "show.fold",
		Focusable: true,
		Title:     fmt.Sprintf("%d empty", len(empty)),
		Props:     map[string]any{"text": foldLine, "spans": []ui.ToneSpan{{From: 0, Tone: "muted"}}},
		Facts: map[string]any{
			"kind":     "fold",
			"showFold": true,
			"expanded": opts.EmptyFoldExpanded,
			"count":    len(empty),
			"empty":    false,
			"copy":     strings.Join(names, ", "),
			"crumb":    fmt.Sprintf("%d empty", len(empty)),
		},
	}
}

func emptySectionRow(sec section, pref string) ui.ViewNode {
	secFacts := map[string]any{
		"kind":         "row",
		"empty":        true,
		"hasRef":       false,
		"sectionTitle": sec.title,
		"copy":         sec.title,
	}
	var scope string
	var refPtr *core.Ref
	if sec.targetKind != "" {
		secFacts["sectionKind"] = sec.targetKind
		scope = sec.targetKind
		r := core.Ref{Kind: sec.targetKind}
		refPtr = &r
	} else if sec.relKind != "" {
		scope = sec.relKind
	}
	if sec.field != "" {
		secFacts["sectionField"] = sec.field
	}
	if sec.relKind != "" {
		secFacts["relationKind"] = sec.relKind
	}
	secFacts["sectionKey"] = sec.key
	hint := "none"
	if sec.creatable || sec.relKind == data.RelDirectory {
		hint = "none · n adds"
	}
	return ui.ViewNode{
		ID:        "show.sec." + sec.key,
		Kind:      ui.KindText,
		Scope:     scope,
		Ref:       refPtr,
		Focusable: true,
		Title:     sec.title,
		Badges:    []ui.Badge{{Text: "0"}},
		Props:     map[string]any{"text": pref + "∅ " + hint, "spans": []ui.ToneSpan{{From: 0, Tone: "muted"}}},
		Facts:     secFacts,
	}
}
