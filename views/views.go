// Package views generates ui.ViewNode trees for Matomeru's records: an Index
// table, a Show page and an Edit form for any schema, the pane interactive
// site, and the task outline. Every view is plain data: nothing here reads
// keys, holds state or starts a program.
//
// views imports only the standard library, ofam.dev/matomeru/data and
// ofam.dev/ochazuke/{core,ui,layout,widgets/table,widgets/form,widgets/picker}.
// It never imports Bubble Tea.
package views

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/layout"
	"ofam.dev/ochazuke/traits"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/form"
	"ofam.dev/ochazuke/widgets/picker"
	"ofam.dev/ochazuke/widgets/table"
)

// containsFold reports whether haystack contains needle case-insensitively
// using Ochazuke's shared traits substring matcher.
func containsFold(haystack, needle string) bool {
	if needle == "" {
		return true
	}
	m, _ := traits.CompileFilter(needle, traits.MatchSubstring, traits.FilterConfig{})
	return m.Match(haystack)
}

// Commands named by the views' action hints. A host binds and runs them.
const (
	CmdEdit    = "record.edit"
	CmdStar    = "record.star"
	CmdUnstar  = "record.unstar"
	CmdArchive = "record.archive"
	CmdRestore = "record.restore"
	CmdOpen    = "record.open"
	CmdNew     = "record.new"
	// One key runs CmdSnooze when facts.snoozed is false and CmdUnsnooze when
	// it is true.
	CmdSnooze   = "record.snooze"
	CmdUnsnooze = "record.unsnooze"
)

// AnyField is the cell every table row carries with the text of all its
// fields, shown or not: filtering on it matches any field.
const AnyField = "*"

// FlagsField is the cell marking a row's flags: the left flag gutter
// (FlagGutterText) when it is on, else the last column's unread (●),
// starred (★), snoozed (z) and archived (▣) marks.
const FlagsField = "flags"

// The badges StatusBadges shows for a starred and an archived record; a row
// that draws the flag gutter leaves them out (RowBadges).
const (
	starredBadgeText  = "★ starred"
	archivedBadgeText = "archived"
	pinnedBadgeText   = "pinned" // a list's own pin badge (a page picker's)
)

// Scopes of the views themselves. A focused record always adds its own kind
// as the innermost scope.
const (
	ScopeIndex = "index"
	ScopeShow  = "show"
	// ScopeShowField is a record page's field row (a field, a part of an
	// object field or a record column; not a reference, which takes its
	// target's kind): its facts (field, column, empty) reach key guards.
	ScopeShowField = "show.field"
	ScopeEdit      = "edit"
	ScopeSite      = "site"
	ScopeTOC       = "toc"
	ScopeOutline   = "outline"
)

const timeLayout = "2006-01-02 15:04"

// Label turns a field name into a column or row title ("workStatus" becomes
// "Work status").
func Label(name string) string {
	var b strings.Builder
	for i, r := range name {
		switch {
		case i == 0:
			b.WriteRune(unicode.ToUpper(r))
		case unicode.IsUpper(r):
			b.WriteByte(' ')
			b.WriteRune(unicode.ToLower(r))
		case r == '_' || r == '.' || r == '-':
			b.WriteByte(' ')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// fieldTitle is the title of a field: its status column's title when it is one.
func fieldTitle(schema data.Schema, name string) string {
	if col, ok := schema.StatusColumn(name); ok && col.Title != "" {
		return col.Title
	}
	if title := data.UniversalFieldTitle(name); title != "" {
		return title
	}
	return Label(name)
}

// Title is a record's display title: its schema's summary field, or its ID.
func Title(schema data.Schema, rec data.Record) string {
	for _, field := range []string{schema.SummaryField, "title", "name"} {
		if field != "" {
			if s := strings.TrimSpace(rec.Text(field)); s != "" {
				return s
			}
		}
	}
	return rec.ID
}

// KindLabel names what a record is. A root record of a hierarchical schema with
// RootTitle displays as that title (for example, a root task displays as a project).
func KindLabel(schema data.Schema, rec data.Record) string {
	if h := schema.EffectiveHierarchy(); h != nil && h.RootTitle != "" && h.ParentField != "" {
		if _, ok := rec.RefField(h.ParentField); !ok {
			return h.RootTitle
		}
	}
	if schema.Title != "" {
		return schema.Title
	}
	return rec.Kind
}

// schemaOf returns the registered schema for kind, or a bare one, so a kind
// nobody declared still renders.
func schemaOf(reg *data.Registry, kind string) data.Schema {
	if s, ok := reg.Get(kind); ok {
		return s
	}
	return data.Schema{Kind: kind, Title: kind, Plural: kind}
}

// badgeTone maps a status tone to the tone of its badge chip.
func badgeTone(tone string) string {
	switch tone {
	case "state.working", "state.review":
		return "accent"
	case "state.done", "state.done.dim":
		return "success"
	case "state.errored", "state.blocked":
		return "error"
	case "state.needs-input":
		return "warning"
	case "muted", "dim", "state.planned", "state.cancelled":
		return ""
	}
	return tone
}

// StatusBadges returns one badge per status column value the record has,
// plus declarative schema badge rules and its star, archive and snooze state.
func StatusBadges(schema data.Schema, rec data.Record) []ui.Badge {
	now := time.Now()
	var out []ui.Badge
	for _, col := range schema.StatusColumns {
		value := rec.Text(col.Name)
		if value == "" {
			continue
		}
		b := ui.Badge{Text: value}
		if sv, ok := col.Value(value); ok {
			b.Tone = badgeTone(sv.Tone)
			if sv.Label != "" {
				b.Text = strings.ToLower(sv.Label)
			}
		}
		out = append(out, b)
	}
	if len(schema.BadgeRules) > 0 {
		env := RecordExprEnv(schema, rec, now)
		for _, rule := range schema.BadgeRules {
			if rule.Text == "" {
				continue
			}
			if ok, err := EvalExpr(rule.When, env); err == nil && ok {
				out = append(out, ui.Badge{Text: rule.Text, Tone: rule.Tone})
			}
		}
	}
	if rec.IsStarred() {
		out = append(out, ui.Badge{Text: starredBadgeText, Tone: "warning"})
	}
	if rec.IsArchived() {
		out = append(out, ui.Badge{Text: archivedBadgeText})
	}
	if rec.IsSnoozed(now) {
		out = append(out, ui.Badge{Text: "snoozed until " + rec.SnoozedUntil.Local().Format(timeLayout)})
	}
	return out
}

// statusFacts exposes every status column and declared fact field to bindings
// and overlays.
func statusFacts(schema data.Schema, rec data.Record) map[string]any {
	return RecordFacts(schema, rec, time.Now())
}

func firstLine(s string, limit int) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	if r := []rune(s); len(r) > limit {
		return string(r[:limit-1]) + "…"
	}
	return s
}

// summaryOf is the one-line text shown under a record's title.
func summaryOf(schema data.Schema, rec data.Record) string {
	for _, field := range []string{"description", "summary", "body", "command", "filePath", "cwd", "cron", "outcomeStatus"} {
		if field == schema.SummaryField {
			continue
		}
		if s := firstLine(rec.Text(field), 120); s != "" {
			return s
		}
	}
	return ""
}

// RecordCard is the one card that shows a record wherever it appears: its
// title, kind and status badges, and a line of summary. The card carries the
// record's own Scope and Ref, so focusing it makes that record the subject
// of the context chain, whatever other kinds sit beside it.
func RecordCard(schema data.Schema, rec data.Record, id string) ui.ViewNode {
	ref := rec.Ref()
	card := ui.ViewNode{
		ID: id, Kind: ui.KindCard, Scope: rec.Kind, Ref: &ref, Focusable: true, Border: true,
		Title:  Title(schema, rec),
		Badges: append([]ui.Badge{{Text: strings.ToLower(KindLabel(schema, rec)), Tone: "info"}}, StatusBadges(schema, rec)...),
		Facts:  statusFacts(schema, rec),
	}
	if rec.IsUnreadBy(schema.UnreadField) {
		card.Unread = true
		card.Badges = append(card.Badges, ui.Badge{Text: "unread", Tone: "warning"})
	}
	if s := summaryOf(schema, rec); s != "" {
		card.Props = map[string]any{"summary": s}
	}
	return card
}

func text(id, s, tone string) ui.ViewNode {
	n := ui.ViewNode{ID: id, Kind: ui.KindText, Props: map[string]any{"text": s}}
	if tone != "" {
		n.Props["spans"] = []ui.ToneSpan{{From: 0, Tone: tone}}
	}
	return n
}

// --- Index --------------------------------------------------------------------

// cell is a field's value in a table: numbers and bools stay typed so they
// sort as such; references, lists and objects become text.
func cell(v any) any {
	switch v.(type) {
	case nil:
		return ""
	case string, bool, int, int64, float64:
		return v
	}
	return data.Text(v)
}

// TableFromRecords builds the Index table of any schema using default style
// options. See TableFromRecordsWith.
func TableFromRecords(schema data.Schema, recs []data.Record) *table.Model {
	return TableFromRecordsWith(schema, recs, DefaultStyleOptions())
}

// TableFromRecordsWith builds the Index table of any schema: its default
// columns (every field when it names none), one row per record carrying the
// record's Ref, scope, badges, status facts, and declarative semantic tones
// and status icons. Every field is a cell, shown or not, together with id,
// createdAt, updatedAt, archiveStatus and starStatus, so the table filters,
// sorts and groups on any of them. The AnyField cell holds the text of every
// field, for a filter over all of them.
func TableFromRecordsWith(schema data.Schema, recs []data.Record, opts StyleOptions) *table.Model {
	return TableFromRecordsColumns(schema, recs, nil, opts)
}

// FieldTitle is the column title of a field of schema: the status column's
// own title, else the label of the field name.
func FieldTitle(schema data.Schema, name string) string { return fieldTitle(schema, name) }

// ColumnFor is the table column of one key of schema: its title, and
// right-aligned when the field is a number.
func ColumnFor(schema data.Schema, name string) table.Column {
	col := table.Column{Key: name, Title: fieldTitle(schema, name)}
	if f, ok := schema.Field(name); ok && (f.Type == core.ParamInt || f.Type == core.ParamFloat) {
		col.Align = "right"
	}
	if name == FlagsField {
		col.Width = 5
	}
	return col
}

// DefaultColumns are the columns a table of schema shows when nothing names
// them: the schema's defaultColumns, else every field, else the ID, in the
// noun's field order (Schema.OrderFieldNames); and the flags column at the right end when flags are not drawn on the left.
func DefaultColumns(schema data.Schema, opts StyleOptions) []table.Column {
	names := schema.DefaultColumns
	if len(names) == 0 {
		for _, f := range schema.Fields {
			names = append(names, f.Name)
		}
	}
	if len(names) == 0 {
		names = []string{"id"}
	}
	names = schema.OrderFieldNames(names)
	cols := make([]table.Column, len(names))
	for i, name := range names {
		cols[i] = ColumnFor(schema, name)
	}
	if !opts.FlagsOnLeft {
		// Legacy opt-out: flags column at the right end.
		cols = append(cols, ColumnFor(schema, FlagsField))
	}
	return cols
}

// ColumnsOfRecords are DefaultColumns followed, when the schema names a
// ColumnsField, by the column keys the records list in it (first record
// first, each key once): a table of SQL rows shows the rows' own columns.
func ColumnsOfRecords(schema data.Schema, recs []data.Record, opts StyleOptions) []table.Column {
	cols := DefaultColumns(schema, opts)
	if schema.ColumnsField == "" {
		return cols
	}
	seen := map[string]bool{}
	for _, c := range cols {
		seen[c.Key] = true
	}
	for _, rec := range recs {
		v, _ := rec.Value(schema.ColumnsField)
		var list []string
		switch x := v.(type) {
		case []string:
			list = x
		case []any:
			for _, item := range x {
				if key, ok := item.(string); ok {
					list = append(list, key)
				}
			}
		}
		for _, key := range list {
			if seen[key] {
				continue
			}
			seen[key] = true
			cols = append(cols, ColumnFor(schema, key))
		}
	}
	return cols
}

// TableFromRecordsColumns is TableFromRecordsWith showing the named columns
// in the given order (any key a row carries: a field, a universal column, a
// timestamp, id, kind, flags). No names means DefaultColumns.
func TableFromRecordsColumns(schema data.Schema, recs []data.Record, names []string, opts StyleOptions) *table.Model {
	cols := ColumnsOfRecords(schema, recs, opts)
	if len(names) > 0 {
		cols = make([]table.Column, len(names))
		for i, name := range names {
			cols[i] = ColumnFor(schema, name)
		}
	}
	now := time.Now()
	rows := make([]table.Row, len(recs))
	for i, rec := range recs {
		rec = data.WithDerivedFields(schema, rec)
		ref := rec.Ref()
		cells := recordCells(schema, rec)
		st := ResolveRecordStyle(schema, rec, opts)
		cells[FlagsField] = flagMarks(st, rec, now)
		rows[i] = table.Row{
			ID: data.RefText(ref), Ref: &ref, Scope: rec.Kind, Cells: cells,
			Badges: RowBadges(StatusBadges(schema, rec), opts), Facts: RecordFacts(schema, rec, now),
			Unread:    st.Unread,
			Tone:      st.RowTone,
			CellTones: st.CellTones,
			CellIcons: st.CellIcons,
			IconTones: st.IconTones,
		}
		SetRowFlagGutter(&rows[i], opts.RowFlagsOf(rec, now), opts)
	}
	return table.New(cols, rows)
}

// recordCells are the cells of a record's row: every field, every
// universal property the record itself holds (data.UniversalFields; "kind"
// is the table's own key for recordKind), and the AnyField text of all of
// them. A two-state property (a bool, a badge-styled enum) is its toggle
// badge, as on the record page and in forms.
func recordCells(schema data.Schema, rec data.Record) map[string]any {
	cells := map[string]any{"kind": rec.Kind}
	all := []string{rec.ID}
	merged := rec.MergedFields()
	for _, name := range slices.Sorted(maps.Keys(merged)) {
		cells[name] = propertyCell(schema, name, merged[name])
		all = append(all, data.Text(merged[name]))
	}
	for name, v := range data.UniversalValues(rec, nil) {
		cells[name] = propertyCell(schema, name, v)
	}
	cells[AnyField] = strings.Join(all, "\n")
	return cells
}

// PropertyCell is the table cell of one property value of schema: what
// every record row shows for it (propertyCell).
func PropertyCell(schema data.Schema, name string, v any) any { return propertyCell(schema, name, v) }

// propertyCell is the table cell of one property value: the toggle badge of
// a two-state property, a time in local time, else the value.
func propertyCell(schema data.Schema, name string, v any) any {
	spec, _ := schema.Field(name)
	if on, ok := ToggleState(spec, v); ok {
		return ToggleText(spec, on, data.Text(v))
	}
	if spec.ShowFormat == data.ShowFormatTime {
		return shownValue(spec, v)
	}
	return cell(v)
}

// flagMarks is the text of a record's flags cell: unread, star, snooze, archive.
func flagMarks(st RecordStyle, rec data.Record, now time.Time) string {
	var flags []string
	for _, f := range []struct {
		on   bool
		mark string
	}{{st.Unread, "●"}, {st.Starred, "★"}, {rec.IsSnoozed(now), "z"}, {st.Archived, "▣"}} {
		if f.on {
			flags = append(flags, f.mark)
		}
	}
	return strings.Join(flags, "")
}

// --- Edit -----------------------------------------------------------------------

// EditOptions choose which fields an Edit form offers beyond the schema's own.
type EditOptions struct {
	// ShowUniversalFields adds the properties every record has
	// (data.UniversalFields): the ID, the kind, star, archive, snooze, pin,
	// mark, the timestamps and the revision.
	ShowUniversalFields bool
	// Universal are those properties' specs with recordKind's choices
	// filled in (data.Registry.UniversalFields); nil uses the bare list.
	Universal []data.FieldSpec
	// ShowExtraFields adds the fields the record holds that its schema does
	// not declare, in alphabetical order.
	ShowExtraFields bool
	// InitialRelations pre-populates declarative InForm relation fields on
	// edit forms, keyed by RelationSpec.Kind.
	InitialRelations map[string][]core.Ref
	// InitialStatuses are the record's workspace statuses (pinStatus,
	// markStatus) keyed by field; a missing one starts off.
	InitialStatuses map[string]any
	// FieldGroups orders the fields by field group (data.FieldGroupOf), the
	// noun's field order kept inside a group (setting show.fieldGroups); nil
	// keeps the noun's field order alone (show.fieldOrder=schema).
	FieldGroups []string
}

// DefaultEditOptions offers every field.
func DefaultEditOptions() EditOptions {
	return EditOptions{ShowUniversalFields: true, ShowExtraFields: true}
}

// universalSpecs are the form specs of the properties every record has.
func (o EditOptions) universalSpecs() []core.ParamSpec {
	fields := o.Universal
	if len(fields) == 0 {
		fields = data.UniversalFields()
	}
	out := make([]core.ParamSpec, len(fields))
	for i, f := range fields {
		out[i] = f.ParamSpec()
	}
	return out
}

// inferType is the ParamType of a field no schema declares, from its value.
func inferType(v any) core.ParamSpec {
	switch x := v.(type) {
	case bool:
		return core.ParamSpec{Type: core.ParamBool}
	case int, int64:
		return core.ParamSpec{Type: core.ParamInt}
	case float64:
		if x == float64(int64(x)) {
			return core.ParamSpec{Type: core.ParamInt}
		}
		return core.ParamSpec{Type: core.ParamFloat}
	case []any, []string:
		return core.ParamSpec{Type: core.ParamList}
	case core.Ref:
		return core.ParamSpec{Type: core.ParamRef, RefKinds: []string{x.Kind}}
	case map[string]any:
		if ref, ok := data.AsRef(x); ok && len(x) == 2 {
			return core.ParamSpec{Type: core.ParamRef, RefKinds: []string{ref.Kind}}
		}
		return core.ParamSpec{Type: core.ParamObject}
	}
	return core.ParamSpec{Type: core.ParamString}
}

func formRelationSpecs(schema data.Schema, has func(string) bool) []core.ParamSpec {
	var out []core.ParamSpec
	for _, rel := range schema.FormRelations() {
		if has(rel.FormField) {
			continue
		}
		out = append(out, core.ParamSpec{
			Name:        rel.FormField,
			Type:        core.ParamRef,
			RefKinds:    slices.Clone(rel.TargetKinds),
			Repeatable:  true,
			AddLabel:    rel.FormAddLabel,
			Description: rel.FormDescription,
		})
	}
	return out
}

func seedInitialRelations(initial map[string]any, schema data.Schema, rels map[string][]core.Ref) {
	for _, rel := range schema.FormRelations() {
		refs := rels[rel.Kind]
		if len(refs) == 0 {
			continue
		}
		vals := make([]string, 0, len(refs))
		for _, r := range refs {
			if r.Kind != "" && r.ID != "" {
				vals = append(vals, data.RefText(r))
			}
		}
		if len(vals) > 0 {
			initial[rel.FormField] = vals
		}
	}
}

// EditFields lists the specs of a record's Edit form: every schema
// field, then declarative InForm relation fields, then the universal fields,
// then the record's undeclared fields, in the noun's field order.
func EditFields(schema data.Schema, rec *data.Record, opts EditOptions) []core.ParamSpec {
	specs := make([]core.ParamSpec, 0, len(schema.Fields))
	for _, f := range schema.Fields {
		specs = append(specs, f.ParamSpec())
	}
	has := func(name string) bool {
		return slices.ContainsFunc(specs, func(p core.ParamSpec) bool { return p.Name == name })
	}
	specs = append(specs, formRelationSpecs(schema, has)...)
	if opts.ShowUniversalFields {
		for _, f := range opts.universalSpecs() {
			if !has(f.Name) {
				specs = append(specs, f)
			}
		}
	}
	if opts.ShowExtraFields && rec != nil {
		merged := rec.MergedFields()
		for _, name := range slices.Sorted(maps.Keys(merged)) {
			if _, declared := schema.Field(name); declared || has(name) {
				continue
			}
			spec := inferType(merged[name])
			spec.Name, spec.Description = name, "not declared by the schema"
			specs = append(specs, spec)
		}
	}
	return orderSpecs(schema, specs, opts.FieldGroups)
}

// orderSpecs puts specs in the noun's field order (Schema.OrderFieldNames),
// grouped by field group in the order groups lists (none: no grouping).
func orderSpecs(schema data.Schema, specs []core.ParamSpec, groups []string) []core.ParamSpec {
	names := make([]string, len(specs))
	byName := make(map[string]core.ParamSpec, len(specs))
	for i, sp := range specs {
		names[i], byName[sp.Name] = sp.Name, sp
	}
	out := make([]core.ParamSpec, 0, len(specs))
	groupOf := func(name string) string {
		if name == schema.SummaryField {
			return schema.FieldGroup(name, nil)
		}
		p := byName[name]
		spec, declared := schema.Field(name)
		if !declared {
			spec = data.FieldSpec{Name: p.Name, Type: p.Type, RefKinds: p.RefKinds}
		}
		if len(spec.Enum) == 0 {
			spec.Enum = p.Enum // the form's own choices (recordKind's registered nouns)
		}
		return data.FieldGroupOf(name, spec, nil)
	}
	for _, name := range data.GroupFieldNames(schema.OrderFieldNames(names), groups, groupOf) {
		out = append(out, byName[name])
	}
	return out
}

// FormForRecord builds the Edit form of a record from its schema's fields
// alone: each field's widget is inferred from its ParamSpec. A nil record
// gives the form for a new record, filled with the schema's defaults. It
// offers every field: see FormForRecordWith.
func FormForRecord(schema data.Schema, rec *data.Record) *form.Model {
	return FormForRecordWith(schema, rec, DefaultEditOptions())
}

// FormForRecordWith is FormForRecord with options: after the schema's fields
// come declarative InForm relations, the universal fields (star, archive,
// snooze) and the fields the record holds that the schema does not declare.
func FormForRecordWith(schema data.Schema, rec *data.Record, opts EditOptions) *form.Model {
	title, initial := "New "+strings.ToLower(schema.Title), map[string]any{}
	if rec != nil {
		title = "Edit " + Title(schema, *rec)
		for name, v := range rec.MergedFields() {
			initial[name] = formRefValue(schema, name, v)
		}
		for name, v := range data.UniversalValues(*rec, opts.InitialStatuses) {
			if n, isInt := v.(int64); isInt {
				v = int(n)
			}
			initial[name] = v
		}
	} else {
		initial[data.ColRecordKind] = schema.Kind
	}
	seedInitialRelations(initial, schema, opts.InitialRelations)
	fm := form.New(title, EditFields(schema, rec, opts), initial)
	fm.SubmitLabel = "Save"
	return fm
}

// formRefValue is a field's value as its form field holds it: a reference
// as itself (kind:id text, read back as a reference) and a list of
// references as their kind:id texts, so the form labels each one; any other
// value as it is.
func formRefValue(schema data.Schema, name string, v any) any {
	if ref, ok := data.AsRef(v); ok {
		return ref
	}
	list, isList := v.([]any)
	spec, _ := schema.Field(name)
	if refs := data.ValueRefs(spec, v); isList && len(refs) == len(list) && len(refs) > 0 {
		texts := make([]string, len(refs))
		for i, r := range refs {
			texts[i] = data.RefText(r)
		}
		return texts
	}
	return v
}

// EditView renders the Edit page of a record around its form. The form node
// is id+".form"; its context chain is the form, then the record being
// edited (or the bare type for a new record), then the app.
func EditView(schema data.Schema, rec *data.Record, fm *form.Model, id string) ui.ViewNode {
	return EditViewWith(schema, rec, fm, id, false)
}

// EditViewWith is EditView told whether the kind's record source has a
// writer (data.Store.SourceWrites): then edits of every field go to the
// source, so the badge names where they go instead of counting fields kept
// on the local shadow.
func EditViewWith(schema data.Schema, rec *data.Record, fm *form.Model, id string, sourceWrites bool) ui.ViewNode {
	ref := core.Ref{Kind: schema.Kind}
	facts := map[string]any{"kind": schema.Kind, "new": rec == nil, "dirty": fm.Dirty}
	var badges []ui.Badge
	if rec != nil {
		ref = rec.Ref()
		badges = append([]ui.Badge{{Text: data.RefText(ref), Tone: "accent"}}, StatusBadges(schema, *rec)...)
		if n := len(rec.Local); n > 0 {
			badges = append(badges, ui.Badge{Text: fmt.Sprintf("%d local", n)})
		}
		if sourceWrites && schema.RecordSource != "" {
			badges = append(badges, ui.Badge{Text: "edits write " + schema.RecordSource})
		}
	} else {
		badges = []ui.Badge{{Text: "new", Tone: "accent"}}
	}
	if fm.Dirty {
		badges = append(badges, ui.Badge{Text: "changed", Tone: "warning"})
	}
	return ui.ViewNode{
		ID: id, Kind: ui.KindPanel, Scope: ScopeEdit, Ref: &ref, Title: fm.Title, Border: true, Badges: badges, Facts: facts,
		Children: []ui.ViewNode{fm.View(id + ".form")},
	}
}

// --- pickers --------------------------------------------------------------------

// RecordValues are a record's values for its noun's whole query field set
// (data.QueryFieldSet: declared fields and the envelope), for a picker
// item's Fields, so "/status:open" or "/starStatus=starred" narrow a picker
// of records as they narrow the noun's list.
func RecordValues(schema data.Schema, rec data.Record) map[string]any {
	return data.QueryFieldValues(rec, data.QueryFieldSet(schema))
}

// PickerFromRecords builds a picker over records of any kinds (a pane's
// pages, the tasks to move under), unread items first, with default styling.
func PickerFromRecords(reg *data.Registry, title string, recs []data.Record) *picker.Model {
	return PickerFromRecordsWith(reg, title, recs, DefaultStyleOptions())
}

// PickerFromRecordsWith builds a picker over records of any kinds, unread
// items first, prepending each record's declarative status icon when
// opts.StatusIcons is enabled. Each item carries its record's Ref.
func PickerFromRecordsWith(reg *data.Registry, title string, recs []data.Record, opts StyleOptions) *picker.Model {
	items := make([]picker.Item, 0, len(recs))
	var read []picker.Item
	now := time.Now()
	for _, rec := range recs {
		schema := schemaOf(reg, rec.Kind)
		ref := rec.Ref()
		st := ResolveRecordStyle(schema, rec, opts)
		itemTitle := opts.label(schema, rec)
		if opts.StatusIcons && st.Icon != "" {
			itemTitle = st.Icon + " " + itemTitle
		}
		itemTitle = FlagGutterPrefix(opts.RowFlagsOf(rec, now), opts) + itemTitle
		item := picker.Item{ID: data.RefText(ref), Title: itemTitle, Subtitle: summaryOf(schema, rec), Ref: &ref,
			Scope: rec.Kind, Badges: RowBadges(StatusBadges(schema, rec), opts), Fields: RecordValues(schema, rec),
			Keywords: []string{rec.ID, data.RefText(ref)}} // a pasted id finds its record
		if st.Unread {
			item.Unread = true
			item.Badges = append(item.Badges, ui.Badge{Text: "unread", Tone: "warning"})
			items = append(items, item)
			continue
		}
		read = append(read, item)
	}
	return picker.New(title, append(items, read...))
}

// fixed pins a node's height to its content, so it does not take the space
// of the nodes after it.
func fixed(n ui.ViewNode, h int) ui.ViewNode {
	n.Box = layout.Constraints{FixedH: h}
	return n
}
