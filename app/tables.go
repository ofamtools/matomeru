package app

import (
	"fmt"
	"slices"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/mcpui"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/query"
	"ofam.dev/ochazuke/traits"
	"ofam.dev/ochazuke/widgets/input"
	"ofam.dev/ochazuke/widgets/table"
)

// keep carries a table's own state (filter, sort, group, marks and the
// selected row) over to a model rebuilt from fresh records.
func keep(old, fresh *table.Model) *table.Model {
	if old == nil {
		fresh.FilterField = views.AnyField
		return fresh
	}
	selected := ""
	if row, ok := old.FocusedRow(); ok {
		selected = row.ID
	}
	fresh.Query, fresh.FilterField, fresh.MatchMode = old.Query, old.FilterField, old.MatchMode
	fresh.SortField, fresh.SortDir, fresh.SortKeys = old.SortField, old.SortDir, slices.Clone(old.SortKeys)
	fresh.GroupField, fresh.Collapsed, fresh.Marked = old.GroupField, old.Collapsed, old.Marked
	fresh.VisualActive, fresh.VisualAnchor = old.VisualActive, old.VisualAnchor
	fresh.SelectedIdx, fresh.Offset, fresh.PageSize = old.SelectedIdx, old.Offset, old.PageSize
	selectRow(fresh, selected)
	return fresh
}

// selectRow moves the selection to the row with the given ID, when it is shown.
func selectRow(tbl *table.Model, id string) bool {
	_, ok := selectTableRowID(tbl, id)
	return ok
}

// pageSize gives table id its margin and the rows it is drawn in, the values
// configureViewports gives every registered list. It sets the fields without
// the setters' re-clamp, because it runs on every build of a cached table and
// the table's View clamps anyway.
func (a *App) pageSize(tbl *table.Model, id string) {
	if tbl == nil {
		return
	}
	tbl.ScrollOff = a.viewportConfigFor(id)
	if h := a.viewportHeight(id); h > 3 {
		tbl.PageSize = h - 2 // the header and its rule
	}
}

// records returns the table of a space's records, rebuilt from the store (or
// from the async ReadCache for a mounted external extension noun). For internal
// store kinds, the rebuilt table is memoized by (storeChangeSetNumber,
// showArchived, flagsColumn) so high-frequency live terminal frames do zero
// SQLite queries when the store has not changed.
func (a *App) records(id, kind string) *table.Model {
	styleOpts := a.styleOptions()
	var rev int64 // the store revision the rows are read at
	if !a.isExternalKind(kind) && a.Store != nil {
		rev = a.storeRev()
		key := fmt.Sprintf("%s|%s|%t|%t|%t|%t|%s|%t|%s%s", kind, a.tableArchiveKey(id), a.cfg.Settings.Bool(SetFlagsColumn, true), styleOpts.RowSemanticStyling, styleOpts.StatusIcons, a.showExtensionCatalog(), a.archiveAnimCacheKey(), styleOpts.FlagsOnLeft, styleOpts.ColorByRecency, a.scopeTableCacheKey(kind))
		key += a.pageColumnsCacheKey(id) + a.customColumnsCacheKey(kind) + "|" + a.Store.OrderingName(kind) + a.flagGutterCacheKey(styleOpts)
		if a.tableCached(id, key, rev) {
			a.pageSize(a.nav.tables[id], id)
			a.registerTableFilterable(id, a.nav.tables[id])
			return a.nav.tables[id]
		}
		defer func() {
			if a.nav.recCacheKeys == nil {
				a.nav.recCacheKeys = map[string]string{}
			}
			a.nav.recCacheKeys[id] = key
		}()
	}
	timing := a.startSlowRefresh()
	start := time.Now()
	schema := a.schema(kind)
	items := a.scopeTableRecords(schema, a.filterByTableQuery(id, schema, a.tableCandidatesFor(kind, a.tableArchiveStatus(id))))
	if !a.isExternalKind(kind) && a.Store != nil {
		deps := tableDepsOf(kind, rev, items, schema)
		defer func() { a.noteTableBuild(id, deps, timing, time.Since(start)) }()
	}
	// A noun that declares orderings lists its records in the one its
	// "<kind>.sort" setting picks; a table sort or group goes on top.
	a.orderTableRecords(kind, items)
	custom := a.customColumns(kind)
	fresh := views.TableFromRecordsColumns(schema, items, custom, styleOpts)
	a.applyTagCells(fresh, items)
	a.applyFilterValues(fresh, schema, items)
	// A chosen column of any property (a relation, the root, pin or mark)
	// shows the rows' values.
	a.fillPropertyCells(fresh, schema, columnKeysOf(fresh.Columns))
	// The columns the table has without the user's choice: what a reset returns to.
	fresh.Columns = views.ColumnsOfRecords(schema, items, styleOpts)
	// A reference shows the record it points at, not its ID.
	a.labelRefCells(schema, fresh.Rows, items)
	titleCol := schema.SummaryField
	if titleCol == "" {
		titleCol = "title"
	}
	for i, rec := range items {
		if a.openable(rec) {
			fresh.Rows[i].Facts[factOpenable] = true // "o" opens it; a row without the fact sorts
		}
		a.applyExtensionFacts(rec, fresh.Rows[i].Facts)
		col := titleCol
		if _, hasCol := fresh.Rows[i].Cells[col]; !hasCol && len(fresh.Columns) > 0 {
			col = fresh.Columns[0].Key
		}
		a.applyArchiveAnimToRow(&fresh.Rows[i], col, data.Text(fresh.Rows[i].Cells[col]), rec.Ref())
	}
	for _, sp := range spaces {
		if sp.table == id && sp.columns != nil {
			fresh.Columns = sp.columns
		}
	}
	fresh.Columns = a.pageColumns(id, fresh.Columns)
	if !a.cfg.Settings.Bool(SetFlagsColumn, true) {
		fresh.Columns = slices.DeleteFunc(slices.Clone(fresh.Columns), func(c table.Column) bool { return c.Key == views.FlagsField })
	}
	a.noteBaseColumns(id, fresh.Columns)
	fresh.Columns = a.applyCustomColumns(kind, schema, fresh.Columns)
	a.applyTableFlagGutter(fresh, styleOpts)
	tbl := keep(a.nav.tables[id], fresh)
	if a.nav.tables[id] == nil {
		tbl.MatchMode = a.matchMode()
		a.applyDefaultPreset(tbl, id)
	}
	a.pageSize(tbl, id)
	a.nav.tables[id] = tbl
	a.registerTableFilterable(id, tbl)
	return tbl
}

// tableCandidates returns the records a table of kind can show before any
// query narrows them: the mounted extension's, or the store's under the
// archive and hierarchy rules. The Zero-Field preview counts over this same
// collection, so its count is the row count the table will have.
func (a *App) tableCandidates(kind string) []data.Record {
	return a.tableCandidatesFor(kind, "")
}

// tableArchiveStatus is the archive status a table's query asks for (its
// page's props.query.archiveStatus: active or archived), "" when it follows
// the global archived toggle (A).
func (a *App) tableArchiveStatus(id string) string {
	props, _ := a.configuredTable(id)
	switch props.Query.ArchiveStatus {
	case data.ArchiveActive, data.ArchiveArchived:
		return props.Query.ArchiveStatus
	}
	return ""
}

func (a *App) tableArchiveKey(id string) string {
	return fmt.Sprintf("%s/%t", a.tableArchiveStatus(id), a.nav.showArchived)
}

// tableCandidatesFor is tableCandidates under an archive status: active
// lists the unarchived records and archived only the archived ones, whatever
// the global toggle says; "" follows the toggle.
func (a *App) tableCandidatesFor(kind, archiveStatus string) []data.Record {
	if extItems, ok := a.externalRecords(kind); ok {
		return archivedOnly(a.filterExtensionItems(kind, extItems), archiveStatus)
	}
	if a.Store == nil || kind == "" {
		return nil
	}
	showArchived := a.nav.showArchived
	if archiveStatus != "" {
		showArchived = archiveStatus == data.ArchiveArchived
	}
	// A kind with a hierarchy reads its archived records too, so the table
	// hides what its tree hides: everything under an archived one. A flat
	// kind does while one of its rows dissolves, so that row keeps its place
	// and the cursor lands on its neighbour when it leaves.
	withArchived := !showArchived && (a.schema(kind).EffectiveHierarchy() != nil || a.hasAnimatingKind(kind))
	res, err := a.Store.Query(data.Query{Kind: kind, IncludeArchived: showArchived || withArchived})
	if err != nil {
		a.fail("read "+kind, err)
	}
	items := res.Items
	if withArchived {
		items = a.activeRecordsFor(kind, items, showArchived)
	}
	return archivedOnly(a.filterExtensionItems(kind, items), archiveStatus)
}

// archivedOnly keeps the archived records when archiveStatus is archived.
func archivedOnly(items []data.Record, archiveStatus string) []data.Record {
	if archiveStatus != data.ArchiveArchived {
		return items
	}
	return slices.DeleteFunc(slices.Clone(items), func(r data.Record) bool { return !r.IsArchived() })
}

// tableQuery compiles the Zero-Field query applied to a table (none applied
// compiles to "every record matches"). Rows are rebuilt only when the store
// or the applied query changes, so this runs once per rebuild, never per row.
func (a *App) tableQuery(id string, schema data.Schema) data.CompiledQuery {
	return a.zeroFieldSpecs[id].Compile(schema)
}

// filterByTableQuery keeps the records of recs that table id's query
// matches, each answering the whole field set (relations and root read in
// one pass, only when the query filters).
func (a *App) filterByTableQuery(id string, schema data.Schema, recs []data.Record) []data.Record {
	c := a.tableQuery(id, schema)
	if !c.HasFilter() {
		return recs
	}
	keep := c.FilterWith(a.withWorkspaceStatuses(recs), a.Store.QueryExtrasFor(schema, recs))
	ids := make(map[string]bool, len(keep))
	for _, rec := range keep {
		ids[rec.ID] = true
	}
	return slices.DeleteFunc(slices.Clone(recs), func(r data.Record) bool { return !ids[r.ID] })
}

// attention reports whether a pane has something for the owner: an unread
// page, a question still waiting for an answer, a needs_you hook state, or a
// pending blocking permission request.
func (a *App) attention(pane string) bool {
	if a.paneHasAttention(pane) {
		return true
	}
	res, err := a.Router.ListPages(mcpui.ListPagesArgs{Pane: pane})
	if err != nil {
		return false
	}
	for _, p := range res.Pages {
		if p.Unread || slices.ContainsFunc(p.Questions, func(q mcpui.QuestionState) bool { return !q.Answered }) {
			return true
		}
	}
	return false
}

// rail returns the pane rail: the tiers panes.order names first, then the
// rest, each by the owner's last prompt, newest first. Agent input never
// moves promptedAt; an agent changing a pane's state moves it between tiers.
// Memoized by store change set + telemetry sequence + rail display settings so
// live terminal frames do zero SQLite queries when neither store nor telemetry
// changed.
func (a *App) rail() *table.Model {
	if a.Store != nil {
		rev := a.storeRev()
		key := fmt.Sprintf("%d|%d|%t|%s|%t|%s|%t|%t|%s%s%s",
			rev,
			a.telemetryViewSeq(),
			a.nav.showArchived,
			a.panesGroupMode(),
			a.panes.railGroupSet,
			a.panes.railCustomGroup,
			a.cfg.Settings.Bool(SetFlagsColumn, true),
			a.cfg.Settings.Bool(SetRailStateColumn, false),
			a.archiveAnimCacheKey(),
			a.focusProjectsKey(),
			a.orderTiersKey(SetPanesOrder),
		) + a.customColumnsCacheKey(a.kindOfTable(railTable))
		if key == a.panes.railCacheKey && a.nav.tables[railTable] != nil {
			a.pageSize(a.nav.tables[railTable], railTable)
			a.registerTableFilterable(railTable, a.nav.tables[railTable])
			return a.nav.tables[railTable]
		}
		tbl := a.buildRail()
		a.panes.railCacheKey = key
		return tbl
	}
	return a.buildRail()
}

func (a *App) spaceTable(space string) *table.Model {
	for _, sp := range a.spaceDefs() {
		if sp.id == space {
			if sp.id == SpacePanes {
				return a.rail()
			}
			return a.records(sp.table, sp.kind)
		}
	}
	return nil
}

func next(list []string, cur string) string {
	if len(list) == 0 {
		return ""
	}
	return list[(slices.Index(list, cur)+1)%len(list)]
}

// --- filter ---------------------------------------------------------------------

func (a *App) filterStart(s core.State, _ core.Command) core.StepResult {
	f, spec, id := a.resolveFilterTarget(s, nil, "", true)
	if f == nil {
		// Focus is not inside a filterable view (a palette or CLI call, or a
		// user row outside trait.filter): filter the first one drawn on the
		// page; with none, do nothing.
		if pid := a.pageFilterID(s); pid != "" {
			f, spec, id = a.resolveFilterTarget(s, nil, pid, true)
		}
		if f == nil {
			return core.Next(s)
		}
	}
	curMode := a.Engine.Mode(s)
	if curMode == "" || curMode == ModeFilter {
		curMode = ModeNormal
	}
	a.nav.filterTarget = id
	a.nav.filterSpec = spec
	a.nav.filterModes.Push(curMode)
	a.filterRegistry().BeginEdit(id, curMode)
	a.beginFilterPreview(s, id, f)
	a.say("type to filter · enter keeps · esc cancels · ctrl+x clears · tab changes the match mode")
	a.viewMemo.gen++
	return core.Next(withMode(s, ModeFilter))
}

// readlineCommand gives an editing command (input.*, bound once on the
// text-entry base mode) to the text input of the active typing mode. Inline
// editors that the mode names run it first, so a modal behind them never takes
// it; the rest (form, picker, palette, command line, composer, note deck,
// bindings filter, code search, zero-field search) are modals that run it
// through input.Line.
func (a *App) readlineCommand(s core.State, c core.Command) core.StepResult {
	switch a.Engine.Mode(s) {
	case ModeFilter:
		return a.filterEdit(s, c)
	case ModeSearch:
		return a.screenSearchReadline(s, c)
	case ModeFieldEdit:
		a.fieldEditReadline(c)
		return core.Next(s)
	case ModeFeaturesNote:
		a.featuresNoteReadline(c)
		return core.Next(s)
	case ModeThreadsCompose:
		a.threadsComposeReadline(c)
		return core.Next(s)
	}
	if res, ok := a.modalHandled(s, c); ok {
		return res
	}
	if a.Engine.Mode(s) == ModeOutlineEdit {
		if tm, _, ok := a.activeEditTree(); ok {
			tm.HandleEditCommand(c)
		}
	}
	return core.Next(s)
}

func (a *App) finishFilterEdit(s core.State, id string) core.StepResult {
	if id != "" && !(s.ActiveFrame().FocusID == id && a.isSelfContainedFilterWidget(id)) {
		a.viewMemo.gen++
		prev := s.ActiveFrame().FocusID
		s = a.repairFilterFocus(s, id)
		if s.ActiveFrame().FocusID == prev {
			a.viewMemo.skipNextGen = true
		}
	}
	return core.Next(s)
}

func (a *App) filterEdit(s core.State, c core.Command) core.StepResult {
	f, _, id := a.activeFilterTarget(s, nil)
	switch c.ID {
	case CmdFilterCancel:
		retMode := a.nav.filterModes.Pop(ModeNormal)
		if snapMode, had := a.filterRegistry().CancelEdit(id); had && snapMode != "" {
			retMode = snapMode
		}
		a.nav.filterTarget = ""
		a.nav.filterSpec = nil
		a.endFilterPreview(f, false)
		a.say("")
		return a.finishFilterEdit(withMode(s, retMode), id)
	case CmdFilterClear:
		a.filterRegistry().ClearFilter(id)
		a.nav.filterLine.Set("")
		a.emptyFilterPreview()
		if a.Engine.Mode(s) != ModeFilter {
			a.nav.filterTarget = ""
			a.nav.filterSpec = nil
			a.say("filter cleared")
		}
		return a.finishFilterEdit(s, id)
	case CmdFilterAccept:
		a.endFilterPreview(f, true)
		if f != nil {
			if q := f.FilterQuery(); q != "" {
				a.nav.Registers.SetSpecial(core.RegSearch, q)
			}
		}
		retMode := a.nav.filterModes.Pop(ModeNormal)
		if snapMode := a.filterRegistry().AcceptEdit(id); snapMode != "" {
			retMode = snapMode
		}
		a.nav.filterTarget = ""
		a.nav.filterSpec = nil
		a.say("")
		return a.finishFilterEdit(withMode(s, retMode), id)
	}

	if f != nil {
		a.nav.filterLine.Sync(f.FilterQuery())
		a.editFilterLine(c)
		f.Filter(a.nav.filterLine.Value(), f.FilterMode())
		return a.finishFilterTyping(s, id)
	}
	return core.Next(s)
}

// editFilterLine applies a typing command to the filter line: insert (or,
// with toggle, add or remove the text as a word), backspace, or a Readline
// editing command.
func (a *App) editFilterLine(c core.Command) {
	switch {
	case c.ID == CmdFilterInsert && c.Args["toggle"] == true:
		a.nav.filterLine.Set(query.ToggleWord(a.nav.filterLine.Value(), c.Arg("text")))
	case c.ID == CmdFilterInsert:
		a.nav.filterLine.Insert(c.Arg("text"))
	case c.ID == CmdFilterBack:
		a.nav.filterLine.HandleCommand(core.Command{ID: input.CmdBackspace})
	case input.IsReadlineCommand(c.ID):
		a.nav.filterLine.HandleCommand(c)
	}
}

// tableVerb runs the table commands that do not act on the list model
// itself: the columns verbs, and the match mode and filter field of a
// filterable that is not a table.
func (a *App) tableVerb(s core.State, c core.Command) (core.StepResult, bool) {
	if verb, ok := a.tableColumnsVerbs()[c.ID]; ok {
		return verb(s, c), true
	}
	if c.ID == CmdFilterMode {
		if f, _ := a.activeFilterable(s); f != nil {
			mode := a.cycleFilterableMode(f)
			a.say("filter matches by %s", mode)
			a.viewMemo.gen++
			return core.Next(s), true
		}
	}
	if c.ID == CmdFilterField {
		if f, _ := a.activeFilterable(s); f != nil {
			if ff, ok := f.(traits.FieldFilterable); ok {
				field := ff.CycleFilterField()
				if field == "" {
					a.say("filter: any field")
				} else {
					a.say("filter field: %s", field)
				}
				a.viewMemo.gen++
			}
			return core.Next(s), true
		}
	}
	return core.StepResult{}, false
}

func (a *App) tableCommand(s core.State, c core.Command) core.StepResult {
	if out, ok := a.tableVerb(s, c); ok {
		return out
	}
	tbl, id := a.activeListTable(s)
	if a.Modal() != "" {
		tbl = nil // the list is under an overlay
	}
	if tbl == nil {
		// No list on the page: the default keys are hidden (facts.listTarget)
		// and a palette or CLI call does nothing.
		return core.Next(s)
	}
	keys := a.tableKeys(id, tbl)
	switch c.ID {
	case CmdFilterMode:
		tbl.CycleMatchMode()
		a.say("filter matches by %s", tbl.MatchMode)
	case CmdFilterField:
		tbl.FilterField = next(append([]string{views.AnyField}, keys...), tbl.FilterField)
		if tbl.FilterField == views.AnyField {
			a.say("filter matches any field")
		} else {
			a.say("filter matches %s", tbl.FilterField)
		}
	case CmdSortCycle:
		tbl.CycleSort("")
		a.say("%s", sortText(tbl))
	case CmdSortField:
		tbl.SortField, tbl.SortDir = next(keys, tbl.SortField), table.SortAsc
		a.say("%s", sortText(tbl))
	case CmdGroupField:
		tbl.GroupField, tbl.Collapsed = next(append([]string{""}, keys...), tbl.GroupField), nil
		tbl.SelectedIdx, tbl.Offset = 0, 0
		if tbl.GroupField == "" {
			a.say("not grouped")
		} else {
			a.say("grouped by %s · space folds a group", tbl.GroupField)
		}
	case CmdGroupToggle:
		tbl.ToggleGroup()
	case CmdMarkToggle:
		tbl.ToggleMark()
		a.say("%d marked", len(tbl.Marked))
	}
	return core.Next(s)
}

func sortText(tbl *table.Model) string {
	switch tbl.SortDir {
	case table.SortAsc:
		return "sorted by " + tbl.SortField + ", ascending"
	case table.SortDesc:
		return "sorted by " + tbl.SortField + ", descending"
	}
	return "not sorted"
}
