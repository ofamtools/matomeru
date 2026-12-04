package views

import (
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
)

// How a value that names records becomes text on the Show page and in tree
// rows: by the records' labels (the app's presentations), never a bare id.
// The id stays on the row's facts ("copy"), so yank still gives kind:id.

// ledgerRefTitle names a reference field's target on its Show row: the
// target's title and status badges when it is loaded, and, with declarative
// presentations, its chip label when it has no title (the noun's empty
// rule) or no record (the missing rule, which keeps the id).
func ledgerRefTitle(link data.ShowLink, target core.Ref, opts ShowOptions) (string, []ui.Badge, bool) {
	title, missing := target.ID, link.Record == nil
	var badges []ui.Badge
	if !missing {
		title, badges = Title(link.Schema, *link.Record), StatusBadges(link.Schema, *link.Record)
	}
	if opts.DeclarativePresentations && (missing || title == target.ID) {
		title = refPresentation(link, target).Label
	}
	return title, badges, missing
}

// ledgerValueText is a non-reference value's Show row text and the whole
// text a wrapped row draws: the labels of the records it names
// (ShowSnapshot.FieldLabels) with declarative presentations, else its text.
func ledgerValueText(snap data.ShowSnapshot, name string, spec data.FieldSpec, v any, raw string, opts ShowOptions) (string, string) {
	if named, ok := snap.FieldLabels[name]; ok && opts.DeclarativePresentations {
		return named, named
	}
	return strings.TrimSpace(shownValue(spec, v)), raw
}

// refMetaText is a tree row's meta text for field f holding v when f names
// records: their labels (resolve, else kind:id), joined; ok is false when f
// names no record.
func refMetaText(f data.FieldSpec, v any, resolve func(core.Ref) string) (string, bool) {
	if f.Type != core.ParamRef && len(f.RefKinds) == 0 {
		return "", false
	}
	return data.JoinLabels(data.ValueRefs(f, v), func(target core.Ref) string {
		if resolve != nil {
			if label := resolve(target); label != "" {
				return label
			}
		}
		return data.RefText(target)
	}), true
}
