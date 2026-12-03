package data

import "time"

// RowFlags are a listed record's own flags: the value object a row that
// shows a record (a table row, a tree row, a picker item, a nav row, a
// page's own row value) carries to the one left flag gutter, whose fixed
// columns are WorkGutterStarred, WorkGutterPinned, WorkGutterArchived and
// WorkGutterSnoozed (WorkGutterCells).
type RowFlags struct {
	Starred, Pinned, Archived, Snoozed bool
}

// RecordRowFlags are rec's flags. pinned is whether the workspace pins rec
// (a relation the record does not carry); a record whose own "pinned" field
// is true (a pinned agent pane, a pinned page) counts as pinned too.
func RecordRowFlags(rec Record, pinned bool, now time.Time) RowFlags {
	return RowFlags{
		Starred:  rec.IsStarred(),
		Pinned:   pinned || rec.Bool(PinPinned),
		Archived: rec.IsArchived(),
		Snoozed:  rec.IsSnoozed(now),
	}
}

// Has reports whether the flag a flag column names (starred, pinned,
// archived, snoozed) is set; ok is false when name names no flag.
func (f RowFlags) Has(name string) (set, ok bool) {
	set, ok = map[string]bool{
		WorkGutterStarred: f.Starred, WorkGutterPinned: f.Pinned,
		WorkGutterArchived: f.Archived, WorkGutterSnoozed: f.Snoozed,
	}[name]
	return set, ok
}

// Any reports whether any flag is set.
func (f RowFlags) Any() bool { return f.Starred || f.Pinned || f.Archived || f.Snoozed }

// AddFacts sets the row fact a binding guard reads for the pin, pinStatus,
// beside the starStatus and archiveStatus a record's facts already hold.
func (f RowFlags) AddFacts(facts map[string]any) {
	if facts == nil {
		return
	}
	facts[ColPinStatus] = PinUnpinned
	if f.Pinned {
		facts[ColPinStatus] = PinPinned
	}
}

// RowFlagsFromFacts are the flags a row's facts state: starStatus,
// pinStatus, archiveStatus and snoozed (AddFacts and a record's facts).
func RowFlagsFromFacts(facts map[string]any) RowFlags {
	snoozed, _ := facts["snoozed"].(bool)
	return RowFlags{
		Starred:  Text(facts[ColStarStatus]) == StarStarred,
		Pinned:   Text(facts[ColPinStatus]) == PinPinned,
		Archived: Text(facts[ColArchiveStatus]) == ArchiveArchived,
		Snoozed:  snoozed,
	}
}

// GutterInput is the gutter input of the flags alone.
func (f RowFlags) GutterInput() WorkGutterInput {
	return WorkGutterInput{Starred: f.Starred, Pinned: f.Pinned, Archived: f.Archived, Snoozed: f.Snoozed}
}
