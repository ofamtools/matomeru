package app

import (
	"fmt"
	"slices"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/modal"
	"ofam.dev/ochazuke/widgets/picker"
	"ofam.dev/ochazuke/widgets/table"
)

// The user's own columns: for each noun, the ordered list of column keys its
// tables show. Any key a row carries can be a column (a field, a universal
// column, a timestamp, id, kind, flags, a field no schema declares). The
// lists live in settings.json under "table.columns".
const (
	CmdTableColumnsPick       = "table.columns.pick"
	CmdTableColumnsSet        = "table.columns.set"
	CmdTableColumnsToggle     = "table.columns.toggle"
	CmdTableColumnsReset      = "table.columns.reset"
	CmdColumnsPickerMoveUp    = "table.columns.picker.move_up"
	CmdColumnsPickerMoveDown  = "table.columns.picker.move_down"
	CmdColumnsPickerReset     = "table.columns.picker.reset"
	tableColumnsModalID       = "table.columns"
	columnDescriptionWidth    = 32
	tableColumnsLastColumnMsg = "one column stays visible: show another before hiding this one"
)

func tableColumnsSpecs() []core.CommandSpec {
	target := []core.ParamSpec{
		{Name: "kind", Type: core.ParamString, Description: "noun kind (defaults to the focused table's noun)"},
		{Name: "table", Type: core.ParamString, Description: "target table ID (defaults to focused table)"},
	}
	with := func(first core.ParamSpec) []core.ParamSpec { return append([]core.ParamSpec{first}, target...) }
	return []core.CommandSpec{
		{ID: CmdTableColumnsPick, Description: "Choose and order the columns of the focused table: every field can be a column", Params: target[1:]},
		{ID: CmdTableColumnsSet, Description: "Set the exact ordered columns of a noun's tables",
			Params: with(core.ParamSpec{Name: "columns", Type: core.ParamString, Required: true, Description: "column keys in order, comma-separated"})},
		{ID: CmdTableColumnsToggle, Description: "Show or hide one column of a noun's tables",
			Params: with(core.ParamSpec{Name: "column", Type: core.ParamString, Required: true, Description: "column key"})},
		{ID: CmdTableColumnsReset, Description: "Return a noun's tables to their default columns", Params: target},
		{ID: CmdColumnsPickerMoveUp, Description: "Move the highlighted column earlier in the columns picker", Meta: map[string]any{"internal": true}},
		{ID: CmdColumnsPickerMoveDown, Description: "Move the highlighted column later in the columns picker", Meta: map[string]any{"internal": true}},
		{ID: CmdColumnsPickerReset, Description: "Return to the default columns from the columns picker", Meta: map[string]any{"internal": true}},
		{ID: CmdNounIndexOpen, Description: "Open the index of any noun in Work, by kind",
			Params: []core.ParamSpec{
				{Name: "kind", Type: core.ParamString, Description: "noun kind, or its singular or plural title (empty opens the nouns picker)"},
				{Name: "view", Type: core.ParamString, Enum: []string{WorkTasksLayoutTable, WorkTasksLayoutTree}, Description: "layout for a noun with a hierarchy"},
			}},
	}
}

// tableViewHandlers are the handlers of the verbs that shape a table's view
// (its saved presets and its columns) and of the verb that opens a noun's
// index. The picker verbs go to the open picker.
func (a *App) tableViewHandlers() map[string]func(core.State, core.Command) core.StepResult {
	return map[string]func(core.State, core.Command) core.StepResult{
		CmdTablePresetPick:       a.tablePresetPick,
		CmdTablePresetSave:       a.tablePresetSave,
		CmdTablePresetApply:      a.tablePresetApply,
		CmdTablePresetDefault:    a.tablePresetDefault,
		CmdTablePresetDelete:     a.tablePresetDelete,
		CmdPresetPickerSave:      a.handleModal,
		CmdPresetPickerDefault:   a.handleModal,
		CmdPresetPickerDelete:    a.handleModal,
		CmdTableColumnsPick:      a.tableColumnsPick,
		CmdTableColumnsSet:       a.tableColumnsSet,
		CmdTableColumnsToggle:    a.tableColumnsToggle,
		CmdTableColumnsReset:     a.tableColumnsReset,
		CmdColumnsPickerMoveUp:   a.handleModal,
		CmdColumnsPickerMoveDown: a.handleModal,
		CmdColumnsPickerReset:    a.handleModal,
		CmdNounIndexOpen:         a.nounIndexOpen,
	}
}

// --- state and persistence ------------------------------------------------------

// loadCustomColumns reads the "table.columns" setting.
func (a *App) loadCustomColumns() {
	a.nav.customColumns = map[string][]string{}
	raw, ok := a.cfg.Settings.Raw(SetTableColumns)
	if !ok || raw == nil {
		return
	}
	byKind, ok := raw.(map[string]any)
	if !ok {
		a.warn("%s: want an object of noun kind to column keys", SetTableColumns)
		return
	}
	for kind, v := range byKind {
		if keys := columnKeys(v); len(keys) > 0 {
			a.nav.customColumns[kind] = keys
		}
	}
}

// saveCustomColumns writes the lists into settings.json under "table.columns".
func (a *App) saveCustomColumns() (bool, error) {
	if len(a.nav.customColumns) == 0 {
		delete(a.cfg.userSettings, SetTableColumns)
	} else {
		obj := map[string]any{}
		for kind, keys := range a.nav.customColumns {
			list := make([]any, len(keys))
			for i, k := range keys {
				list[i] = k
			}
			obj[kind] = list
		}
		a.cfg.userSettings[SetTableColumns] = obj
	}
	a.reloadSettings()
	return a.writeConfig(settingsFileName, a.cfg.userSettings)
}

// columnKeys reads a list of column keys from a setting or a verb argument:
// a list, or one comma-separated string. Blanks and repeats are dropped.
func columnKeys(v any) []string {
	var parts []string
	switch x := v.(type) {
	case string:
		parts = strings.Split(x, ",")
	case []string:
		parts = x
	case []any:
		for _, e := range x {
			parts = append(parts, fmt.Sprint(e))
		}
	}
	var out []string
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

// customColumns is the user's column list of kind; nil when there is none.
func (a *App) customColumns(kind string) []string {
	if a.nav == nil || len(a.nav.customColumns[kind]) == 0 {
		return nil
	}
	return a.nav.customColumns[kind]
}

func (a *App) customColumnsCacheKey(kind string) string {
	return "|cols=" + strings.Join(a.customColumns(kind), ",")
}

func columnKeysOf(cols []table.Column) []string {
	keys := make([]string, len(cols))
	for i, c := range cols {
		keys[i] = c.Key
	}
	return keys
}

// noteBaseColumns remembers the columns table id has without the user's
// choice, so the picker and a reset know them while the choice is applied.
func (a *App) noteBaseColumns(id string, cols []table.Column) {
	if a.nav.baseColumns == nil {
		a.nav.baseColumns = map[string][]string{}
	}
	a.nav.baseColumns[id] = columnKeysOf(cols)
}

// applyCustomColumns replaces cols with the user's columns of kind, in the
// user's order. A column cols already defines keeps its definition (title,
// width, alignment); any other key gets its schema title, right-aligned when
// it is a number. Without a user list, cols is returned as it is.
func (a *App) applyCustomColumns(kind string, schema data.Schema, cols []table.Column) []table.Column {
	custom := a.customColumns(kind)
	if custom == nil {
		return cols
	}
	flags := a.cfg.Settings.Bool(SetFlagsColumn, true)
	out := make([]table.Column, 0, len(custom))
	for _, key := range custom {
		if key == views.FlagsField && !flags && len(custom) > 1 {
			continue // "index.flagsColumn" is off
		}
		if j := slices.IndexFunc(cols, func(c table.Column) bool { return c.Key == key }); j >= 0 {
			out = append(out, cols[j])
			continue
		}
		out = append(out, views.ColumnFor(schema, key))
	}
	return out
}

// visibleColumns are the column keys the tables of kind show now, in order:
// the user's list, else the table's own columns.
func (a *App) visibleColumns(kind, tableID string, tbl *table.Model) []string {
	if custom := a.customColumns(kind); custom != nil {
		return slices.Clone(custom)
	}
	if base := a.nav.baseColumns[tableID]; len(base) > 0 {
		return slices.Clone(base)
	}
	if tbl != nil && len(tbl.Columns) > 0 {
		return columnKeysOf(tbl.Columns)
	}
	return columnKeysOf(views.DefaultColumns(a.schema(kind), a.styleOptions()))
}

// setCustomColumns stores and saves the column list of kind (nil clears it).
func (a *App) setCustomColumns(kind string, keys []string) {
	if len(keys) == 0 {
		delete(a.nav.customColumns, kind)
	} else {
		a.nav.customColumns[kind] = keys
	}
	if _, err := a.saveCustomColumns(); err != nil {
		a.fail("save columns", err)
	}
	a.viewMemo.gen++
}

// toggleColumn shows or hides one column of kind and returns what to tell the
// user. The last visible column is never hidden.
func (a *App) toggleColumn(kind, tableID string, tbl *table.Model, key string) string {
	visible := a.visibleColumns(kind, tableID, tbl)
	title := views.FieldTitle(a.schema(kind), key)
	if i := slices.Index(visible, key); i >= 0 {
		if len(visible) == 1 {
			return tableColumnsLastColumnMsg
		}
		a.setCustomColumns(kind, slices.Delete(visible, i, i+1))
		return fmt.Sprintf("hid column %s · %d shown", title, len(visible)-1)
	}
	a.setCustomColumns(kind, append(visible, key))
	return fmt.Sprintf("showing column %s as #%d", title, len(visible)+1)
}

// moveColumn moves a visible column of kind one place earlier (delta -1) or
// later (delta 1).
func (a *App) moveColumn(kind, tableID string, tbl *table.Model, key string, delta int) string {
	visible := a.visibleColumns(kind, tableID, tbl)
	title := views.FieldTitle(a.schema(kind), key)
	i := slices.Index(visible, key)
	if i < 0 {
		return title + " is hidden: enter shows it, then J and K order it"
	}
	j := i + delta
	if j < 0 {
		return title + " is already the first column"
	}
	if j >= len(visible) {
		return title + " is already the last column"
	}
	visible[i], visible[j] = visible[j], visible[i]
	a.setCustomColumns(kind, visible)
	return fmt.Sprintf("column %s is now #%d", title, j+1)
}

// --- the picker -----------------------------------------------------------------

// columnDescription says what a column key is: its field's type and
// description, or where the key comes from when no schema declares it.
func columnDescription(schema data.Schema, key string) string {
	if f, ok := schema.Field(key); ok {
		parts := []string{key, string(f.Type)}
		if desc := []rune(f.Description); len(desc) > columnDescriptionWidth {
			// Room for the shown/hidden badge at the end of the row.
			parts = append(parts, string(desc[:columnDescriptionWidth-1])+"…")
		} else if len(desc) > 0 {
			parts = append(parts, f.Description)
		}
		return strings.Join(parts, " · ")
	}
	if _, ok := schema.StatusColumn(key); ok {
		return key + " · status column"
	}
	return key + " · every record has it, or its rows carry it"
}

// columnPickerItems lists every column the table can show: the visible ones
// first, in their order and numbered, then every other key.
func (a *App) columnPickerItems(kind, tableID string, tbl *table.Model) []picker.Item {
	schema := a.schema(kind)
	visible := a.visibleColumns(kind, tableID, tbl)
	keys := slices.Clone(visible)
	if tbl != nil {
		for _, k := range a.tableKeys(tableID, tbl) {
			if !slices.Contains(keys, k) {
				keys = append(keys, k)
			}
		}
	}
	items := make([]picker.Item, len(keys))
	for i, key := range keys {
		badge := ui.Badge{Text: "○ hidden", Tone: "muted"}
		if i < len(visible) {
			badge = ui.Badge{Text: fmt.Sprintf("✓ #%d", i+1), Tone: "accent"}
		}
		items[i] = picker.Item{ID: key, Title: views.FieldTitle(schema, key), Subtitle: columnDescription(schema, key),
			Keywords: []string{key}, Badges: []ui.Badge{badge}}
	}
	return items
}

// focusPickerItem puts the picker's cursor on the item with the given ID,
// when the picker shows it.
func focusPickerItem(m *modal.PickerModal, items []picker.Item, id string) {
	pm := m.Model()
	if i := slices.IndexFunc(pm.Filtered(), func(it picker.Item) bool { return it.ID == id }); i >= 0 {
		pm.SelectedIdx = i
		m.SetItems(items) // re-clamps the scroll offset around the cursor
	}
}

func (a *App) tableColumnsPick(s core.State, c core.Command) core.StepResult {
	tbl, tableID := a.focusedTableForPreset(s, c)
	if tbl == nil || tableID == "" {
		return core.Next(s)
	}
	kind := a.kindOfTable(tableID)
	if kind == "" {
		a.say("%s lists no noun: its columns are fixed", tableID)
		return core.Next(s)
	}
	title := a.schema(kind).Plural
	if title == "" {
		title = kind
	}
	pm := picker.New("Columns · "+title, a.columnPickerItems(kind, tableID, tbl))
	pm.Placeholder = "enter or space shows/hides · J K reorder · r resets"
	var m *modal.PickerModal
	refresh := func(focus, status string) modal.Result {
		items := a.columnPickerItems(kind, tableID, tbl)
		m.SetItems(items)
		focusPickerItem(m, items, focus)
		return modal.Result{Handled: true, Status: status, SetStatus: true}
	}
	m = a.newPickerModal(pm, modal.PickerOptions{
		ID:       tableColumnsModalID,
		PageSize: 14,
		Facts: func(*picker.Model) map[string]any {
			return map[string]any{"table": tableID, "kind": kind}
		},
		OnConfirm: func(picked picker.Item) modal.Result {
			return refresh(picked.ID, a.toggleColumn(kind, tableID, tbl, picked.ID))
		},
		OnCommand: func(p *picker.Model, cmd core.Command) (modal.Result, bool) {
			delta := 0
			switch cmd.ID {
			case CmdColumnsPickerReset:
				a.setCustomColumns(kind, nil)
				focus := ""
				if it, ok := p.Focused(); ok {
					focus = it.ID
				}
				return refresh(focus, "default columns restored"), true
			case CmdColumnsPickerMoveUp:
				delta = -1
			case CmdColumnsPickerMoveDown:
				delta = 1
			default:
				return modal.Result{}, false
			}
			it, ok := p.Focused()
			if !ok {
				return modal.Result{Handled: true, Status: "no column selected", SetStatus: true}, true
			}
			return refresh(it.ID, a.moveColumn(kind, tableID, tbl, it.ID, delta)), true
		},
	})
	a.say("columns of %s · enter or space shows/hides · J K reorder · r resets · esc closes", strings.ToLower(title))
	return core.Next(a.pushModal(s, m))
}

// --- the verbs ------------------------------------------------------------------

// columnsTarget is the noun a columns verb acts on: the "kind" argument, else
// the noun of the "table" argument or of the focused table.
func (a *App) columnsTarget(s core.State, c core.Command) (kind, tableID string, tbl *table.Model) {
	if kind = strings.TrimSpace(c.Arg("kind")); kind != "" && strings.TrimSpace(c.Arg("table")) == "" {
		return kind, "", nil
	}
	tbl, tableID = a.focusedTableForPreset(s, c)
	if kind == "" && tableID != "" {
		kind = a.kindOfTable(tableID)
	}
	return kind, tableID, tbl
}

func (a *App) tableColumnsSet(s core.State, c core.Command) core.StepResult {
	kind, _, _ := a.columnsTarget(s, c)
	if kind == "" {
		return core.Next(s)
	}
	keys := columnKeys(c.Args["columns"])
	if len(keys) == 0 {
		a.say("name at least one column, or run %s for the defaults", CmdTableColumnsReset)
		return core.Next(s)
	}
	a.setCustomColumns(kind, keys)
	a.say("%s columns: %s", kind, strings.Join(keys, ", "))
	return core.Next(s)
}

func (a *App) tableColumnsToggle(s core.State, c core.Command) core.StepResult {
	key := strings.TrimSpace(c.Arg("column"))
	if key == "" {
		return a.tableColumnsPick(s, c)
	}
	kind, tableID, tbl := a.columnsTarget(s, c)
	if kind == "" {
		return core.Next(s)
	}
	a.say("%s", a.toggleColumn(kind, tableID, tbl, key))
	return core.Next(s)
}

func (a *App) tableColumnsReset(s core.State, c core.Command) core.StepResult {
	kind, _, _ := a.columnsTarget(s, c)
	if kind == "" {
		return core.Next(s)
	}
	a.setCustomColumns(kind, nil)
	a.say("%s: default columns restored", kind)
	return core.Next(s)
}
