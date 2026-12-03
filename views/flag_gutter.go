package views

import (
	"maps"
	"slices"
	"strings"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/table"
	"ofam.dev/ochazuke/widgets/tree"
)

// RowFlags are a listed record's own flags (data.RowFlags). Each flag has
// its own fixed gutter column (data.WorkGutterCells), so a record that is
// starred, pinned and archived shows all three, and a row with no flag
// keeps the same width.
type RowFlags = data.RowFlags

// RecordRowFlags are rec's flags (data.RecordRowFlags).
func RecordRowFlags(rec data.Record, pinned bool, now time.Time) RowFlags {
	return data.RecordRowFlags(rec, pinned, now)
}

// FlagGutterOn reports whether rows draw the left flag gutter: flags on the
// left (ui.flagsOnLeft) and at least one flag column (ui.flagGutterColumns).
func (o StyleOptions) FlagGutterOn() bool { return o.FlagsOnLeft && len(o.FlagGutter) > 0 }

// RowFlagsOf are rec's flags, asking o.Pinned whether the workspace pins it.
func (o StyleOptions) RowFlagsOf(rec data.Record, now time.Time) RowFlags {
	pinned := false
	if o.Pinned != nil {
		pinned = o.Pinned(rec.Ref())
	}
	return RecordRowFlags(rec, pinned, now)
}

// RefFlags are the flags of the record ref points at, through o.Flags;
// none when o has no lookup.
func (o StyleOptions) RefFlags(ref core.Ref) RowFlags {
	if o.Flags == nil || ref.ID == "" {
		return RowFlags{}
	}
	return o.Flags(ref)
}

// FlagGutterCells are the flags' cells in cols, one per column, blank where a
// flag is off. No columns is no cells.
func FlagGutterCells(f RowFlags, cols []string) []data.WorkGutterCell {
	if len(cols) == 0 {
		return nil
	}
	return data.WorkGutterCells(f.GutterInput(), cols, "")
}

// FlagTreeCells are FlagGutterCells as tree gutter cells.
func FlagTreeCells(f RowFlags, cols []string) []tree.GutterCell {
	cells := FlagGutterCells(f, cols)
	out := make([]tree.GutterCell, len(cells))
	for i, c := range cells {
		out[i] = tree.GutterCell{Glyph: c.Glyph, Tone: c.Tone}
	}
	return out
}

// AppendFlagGutter puts the flag cells in a tree row's gutter, after the
// cells it already has. keepRule reserves the first cell for the row's own
// single gutter glyph (a schema gutter rule), blank or not, so every row of
// the tree keeps the flags in the same columns.
func AppendFlagGutter(nd *tree.Node, f RowFlags, opts StyleOptions, keepRule bool) {
	if !opts.FlagGutterOn() {
		return
	}
	cells := slices.Clone(nd.Gutters)
	if len(cells) == 0 && keepRule {
		glyph := nd.Gutter
		if glyph == "" {
			glyph = data.WorkGutterBlank
		}
		cells = []tree.GutterCell{{Glyph: glyph, Tone: nd.GutterTone}}
		nd.Gutter, nd.GutterTone = "", ""
	}
	nd.Gutters = append(cells, FlagTreeCells(f, opts.FlagGutter)...)
}

// treeFlagColumns are the flag columns a tree's rows draw in their gutter:
// none when the tree draws no gutter (outline.gutter) or the flag gutter is
// off.
func treeFlagColumns(opts TreeOptions) []string {
	if !opts.ShowGutter || !opts.Style.FlagGutterOn() {
		return nil
	}
	return opts.Style.FlagGutter
}

// treeShowsGutter reports whether a tree draws its gutter: it may, and a
// schema gutter rule or a flag column has something to put there.
func treeShowsGutter(opts TreeOptions, hasRules bool, flagCols []string) bool {
	return opts.ShowGutter && (hasRules || len(flagCols) > 0)
}

// finishTreeRowFlags gives a tree row the flag cells once its enrich step
// ran: a row whose gutter columns are already filled (the Work gutter, whose
// flags group holds these columns) keeps them; any other row gets the flag
// cells after its single gutter glyph (a schema rule's or the enrich step's).
func finishTreeRowFlags(nd *tree.Node, f RowFlags, cols []string, opts StyleOptions, hasRules bool) {
	if len(cols) == 0 || len(nd.Gutters) > 0 {
		return
	}
	AppendFlagGutter(nd, f, opts, hasRules || nd.Gutter != "")
}

// flagMeta are the trailing marks a tree row shows for its flags that are
// not in the gutter: drawn are the gutter's flag columns.
func flagMeta(f RowFlags, opts StyleOptions, drawn []string) []ui.TreeMeta {
	f.Starred = f.Starred && !slices.Contains(drawn, data.WorkGutterStarred)
	f.Archived = f.Archived && !slices.Contains(drawn, data.WorkGutterArchived)
	f.Snoozed = f.Snoozed && !slices.Contains(drawn, data.WorkGutterSnoozed)
	var meta []ui.TreeMeta
	if f.Starred {
		tone := ""
		if opts.RowSemanticStyling {
			tone = "icon.star"
		}
		meta = append(meta, ui.TreeMeta{Text: "★", Tone: tone})
	}
	if f.Archived {
		meta = append(meta, ui.TreeMeta{Text: "archived", Tone: "muted"})
	}
	if f.Snoozed {
		meta = append(meta, ui.TreeMeta{Text: "snoozed", Tone: "muted"})
	}
	return meta
}

// FlagGutterText is the gutter as text, one cell per column, with a tone span
// per lit cell. Spans start at from, the rune offset the text is written at.
func FlagGutterText(f RowFlags, cols []string, from int) (string, []ui.ToneSpan) {
	var sb strings.Builder
	var spans []ui.ToneSpan
	for i, c := range FlagGutterCells(f, cols) {
		sb.WriteString(c.Glyph)
		if c.Key != "" && c.Tone != "" {
			spans = append(spans, ui.ToneSpan{From: from + i, To: from + i + 1, Tone: c.Tone})
		}
	}
	return sb.String(), spans
}

// SetRowFlagGutter records a table row's flags as data: the starStatus,
// pinStatus, archiveStatus and snoozed facts ApplyFlagGutter draws from, and,
// when the gutter is on, the gutter text in the flags cell (so it sorts,
// groups and filters like any cell).
func SetRowFlagGutter(row *table.Row, f RowFlags, opts StyleOptions) {
	if row.Facts == nil {
		row.Facts = map[string]any{}
	}
	f.AddFacts(row.Facts)
	row.Facts[data.ColStarStatus], row.Facts[data.ColArchiveStatus] = data.StarUnstarred, data.ArchiveActive
	if f.Starred {
		row.Facts[data.ColStarStatus] = data.StarStarred
	}
	if f.Archived {
		row.Facts[data.ColArchiveStatus] = data.ArchiveArchived
	}
	row.Facts["snoozed"] = f.Snoozed
	if !opts.FlagGutterOn() {
		return
	}
	text, _ := FlagGutterText(f, opts.FlagGutter, 0)
	if row.Cells == nil {
		row.Cells = map[string]any{}
	}
	row.Cells[FlagsField] = text
}

// ApplyFlagGutter draws every row's flags (its facts, SetRowFlagGutter) at
// the left edge of the table: fixed-width gutter cells in front of the first
// shown column's icon, so rows with and without flags line up. Call it once
// the table's columns are final; it does nothing when the gutter is off.
// One tone colours the cells: the first lit flag's (a per-cell tone needs a
// gutter on ochazuke's table rows, as its tree rows have).
func ApplyFlagGutter(tbl *table.Model, opts StyleOptions) {
	if tbl == nil || len(tbl.Columns) == 0 || !opts.FlagGutterOn() {
		return
	}
	key := tbl.Columns[0].Key
	if tbl.Columns[0].Width > 0 {
		// A fixed-width first column grows by the gutter and its space.
		tbl.Columns = slices.Clone(tbl.Columns)
		tbl.Columns[0].Width += len(opts.FlagGutter) + 1
	}
	for i := range tbl.Rows {
		row := &tbl.Rows[i]
		text, tone := flagGutterIcon(data.RowFlagsFromFacts(row.Facts), opts.FlagGutter)
		if !opts.RowSemanticStyling {
			tone = ""
		}
		row.CellIcons = prefixedIcon(row.CellIcons, key, text)
		if tone != "" {
			row.IconTones = maps.Clone(row.IconTones)
			if row.IconTones == nil {
				row.IconTones = map[string]string{}
			}
			row.IconTones[key] = tone
		}
	}
}

// flagGutterIcon is the gutter as one icon: its cells' glyphs and the first
// lit cell's tone ("" when no flag is set).
func flagGutterIcon(f RowFlags, cols []string) (string, string) {
	var sb strings.Builder
	tone := ""
	for _, c := range FlagGutterCells(f, cols) {
		sb.WriteString(c.Glyph)
		if tone == "" && c.Key != "" {
			tone = c.Tone
		}
	}
	return sb.String(), tone
}

// prefixedIcon is icons (copied) with text in front of key's icon.
func prefixedIcon(icons map[string]string, key, text string) map[string]string {
	out := maps.Clone(icons)
	if out == nil {
		out = map[string]string{}
	}
	if cur := out[key]; cur != "" {
		text += " " + cur
	}
	out[key] = text
	return out
}

// FlagGutterRow is a raw table row (a ui.KindTable a view draws from its own
// row values) with the gutter as its first cell; cols none leaves cells as
// they are. Its columns start with FlagGutterTitle.
func FlagGutterRow(cells []any, f RowFlags, cols []string) ui.TableRowSpec {
	return WithFlagGutterCell(ui.TableRowSpec{Cells: cells}, f, cols)
}

// WithFlagGutterCell is row with the gutter as its first cell, its other
// per-cell styles moved one cell right; cols none leaves row as it is.
func WithFlagGutterCell(row ui.TableRowSpec, f RowFlags, cols []string) ui.TableRowSpec {
	if len(cols) == 0 {
		return row
	}
	text, spans := FlagGutterText(f, cols, 0)
	shift := func(s []string) []string {
		if s == nil {
			return nil
		}
		return append([]string{""}, s...)
	}
	cellSpans := make([][]ui.ToneSpan, len(row.Cells)+1)
	copy(cellSpans[1:], row.CellSpans)
	cellSpans[0] = spans
	row.Cells = append([]any{text}, row.Cells...)
	row.CellTones, row.CellIcons, row.IconTones = shift(row.CellTones), shift(row.CellIcons), shift(row.IconTones)
	row.CellSpans = cellSpans
	return row
}

// FlagGutterTitles are a raw table's column titles with the untitled
// gutter column first when cols name any flag column.
func FlagGutterTitles(titles []any, cols []string) []any {
	if len(cols) == 0 {
		return titles
	}
	return append([]any{""}, titles...)
}

// FlagGutterPrefix is the gutter as a label prefix for a row that has no
// gutter cells of its own (a picker item): the cells and one space.
func FlagGutterPrefix(f RowFlags, opts StyleOptions) string {
	if !opts.FlagGutterOn() {
		return ""
	}
	return FlagGutterPrefixCols(f, opts.FlagGutter)
}

// FlagGutterPrefixCols is FlagGutterPrefix for a view that holds the
// gutter's columns itself (a spec's FlagGutter): none is no prefix.
func FlagGutterPrefixCols(f RowFlags, cols []string) string {
	if len(cols) == 0 {
		return ""
	}
	text, _ := FlagGutterText(f, cols, 0)
	return text + " "
}

// RowBadges are a row's status badges without the star and archive badges
// (StatusBadges) of a flag the gutter draws, when it is on.
func RowBadges(badges []ui.Badge, opts StyleOptions) []ui.Badge {
	if !opts.FlagGutterOn() {
		return badges
	}
	drawn := map[string]bool{
		starredBadgeText:  slices.Contains(opts.FlagGutter, data.WorkGutterStarred),
		archivedBadgeText: slices.Contains(opts.FlagGutter, data.WorkGutterArchived),
		pinnedBadgeText:   slices.Contains(opts.FlagGutter, data.WorkGutterPinned),
	}
	return slices.DeleteFunc(slices.Clone(badges), func(b ui.Badge) bool { return drawn[b.Text] })
}
