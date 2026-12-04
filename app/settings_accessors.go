package app

import (
	"encoding/json"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/config"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/widgets/table"
)

func (a *App) showOptions() views.ShowOptions {
	showContent := a.cfg == nil || a.cfg.Settings == nil || a.cfg.Settings.Bool(SetShowContent, true)
	layout := views.ShowLayoutLedger
	hideEmpty, metadata := true, true
	if a.cfg != nil && a.cfg.Settings != nil {
		layout = a.cfg.Settings.String(SetShowLayout, views.ShowLayoutLedger)
		hideEmpty = a.cfg.Settings.Bool(SetShowHideEmptyRelations, true)
		metadata = a.cfg.Settings.Bool(SetShowMetadata, true)
	}
	chips := a.cfg == nil || a.cfg.Settings == nil || a.cfg.Settings.Bool(SetShowTitleAttachmentChips, true)
	opts := views.ShowOptions{
		FlagGutter:               flagGutterOf(a.styleOptions()),
		Pinned:                   a.isPinnedRef,
		TitleAttachmentChips:     chips,
		DeclarativePresentations: a.declarativePresentations(),

		Layout:          layout,
		GroupLabelsOnce: true,
		SectionTallies:  true,
		FilterSections:  a.showSectionFilterOn(),
		ShowMetadata:    metadata,
		ShowContent:     showContent,
		FieldGroups:     a.fieldGroups(),
		CellFocus:       a.cellFocusEnabled(),
	}
	if a.showEmptyMode() == ShowEmptyShow {
		// Every property and relation section, set or not.
		opts.ShowEmptyFields, opts.ShowEmptyRelations = true, true
		return opts
	}
	// Compact: only what holds a value; empty relation sections fold behind
	// one row (show.hideEmptyRelations) or are left out.
	// show.emptyRelations=false (the older knob) leaves them out too; it no
	// longer makes the page compact (only show.empty does).
	keepEmpty := a.cfg == nil || a.cfg.Settings == nil || a.cfg.Settings.Bool(SetShowEmpty, true)
	opts.HideEmptyRelations, opts.ShowEmptyRelations = hideEmpty, hideEmpty && keepEmpty
	return opts
}

// showSectionFilterOn is show.sectionFilter: relation sections declare the
// filter trait, so / narrows the section the focus is in.
func (a *App) showSectionFilterOn() bool {
	return a.cfg == nil || a.cfg.Settings == nil || a.cfg.Settings.Bool(SetShowSectionFilter, true)
}

func (a *App) editOptions() views.EditOptions {
	opts := views.EditOptions{ShowUniversalFields: a.cfg.Settings.Bool(SetEditUniversal, true), ShowExtraFields: a.cfg.Settings.Bool(SetEditExtra, true), FieldGroups: a.fieldGroups()}
	if a.Store != nil {
		opts.Universal = a.Store.Registry().UniversalFields() // recordKind lists the registered nouns
	}
	return opts
}

// Field order modes (setting show.fieldOrder).
const (
	// FieldOrderType groups the fields by type, in show.fieldGroups' order.
	FieldOrderType = "type"
	// FieldOrderSchema keeps the noun's field order alone.
	FieldOrderSchema = "schema"
)

// fieldGroups is the field group order the record page and the edit form
// follow: show.fieldGroups when show.fieldOrder is type (the default), nil
// (the noun's field order alone) when it is schema.
func (a *App) fieldGroups() []string {
	if a == nil || a.cfg == nil || a.cfg.Settings == nil {
		return data.DefaultFieldGroups
	}
	if a.cfg.Settings.String(SetShowFieldOrder, FieldOrderType) == FieldOrderSchema {
		return nil
	}
	return a.cfg.Settings.Strings(SetShowFieldGroups, data.DefaultFieldGroups)
}

// hostShowOptions fits opts to a host that draws a record page beside or
// over another page (an index pane, the record page modal): the title on
// one line (index.paneTitleLines) and long field values wrapped under their
// labels (index.paneWrapFields).
func (a *App) hostShowOptions(opts views.ShowOptions) views.ShowOptions {
	opts.TitleLines, opts.WrapFieldRows = 1, true
	if a != nil && a.cfg != nil && a.cfg.Settings != nil {
		opts.TitleLines = a.cfg.Settings.Int(SetIndexPaneTitleLines, 1)
		opts.WrapFieldRows = a.cfg.Settings.Bool(SetIndexPaneWrapFields, true)
	}
	return opts
}

func (a *App) styleOptions() views.StyleOptions {
	opts := views.DefaultStyleOptions()
	if a.cfg.Settings != nil {
		opts = views.StyleOptions{
			RowSemanticStyling: a.cfg.Settings.Bool(SetRowSemanticStyling, true),
			StatusIcons:        a.cfg.Settings.Bool(SetStatusIcons, true),
			FlagsOnLeft:        a.cfg.Settings.Bool(SetFlagsOnLeft, true),
			ColorByRecency:     a.cfg.Settings.String(SetColorByRecency, views.RecencyCell),
			FlagGutter:         a.flagGutterColumns(),
		}
	}
	opts.Pinned, opts.Flags, opts.Label = a.isPinnedRef, a.refRowFlags, a.recordLabel
	return opts
}

func (a *App) topChromeRedesignEnabled() bool {
	return a == nil || a.cfg == nil || a.cfg.Settings == nil || a.cfg.Settings.Bool(SetTopChromeRedesign, true)
}

func (a *App) hintsNounFirstEnabled() bool {
	return a == nil || a.cfg == nil || a.cfg.Settings == nil || a.cfg.Settings.Bool(SetHintsNounFirst, true)
}

func (a *App) stickyTreeBreadcrumbsEnabled() bool {
	return a == nil || a.cfg == nil || a.cfg.Settings == nil || a.cfg.Settings.Bool(SetStickyTreeBreadcrumbs, true)
}

func (a *App) outlineRescopingEnabled() bool {
	return a == nil || a.cfg == nil || a.cfg.Settings == nil || a.cfg.Settings.Bool(SetOutlineRescoping, true)
}

func (a *App) extractCodeBlocksEnabled() bool {
	return a == nil || a.cfg == nil || a.cfg.Settings == nil || a.cfg.Settings.Bool(SetContextExtractCodeBlocks, true)
}

func (a *App) inputReadlinePriorityEnabled() bool {
	return a == nil || a.cfg == nil || a.cfg.Settings == nil || a.cfg.Settings.Bool(SetInputReadlinePriority, true)
}

func (a *App) inputFilterScrollMotionsEnabled() bool {
	return a != nil && a.cfg != nil && a.cfg.Settings != nil && a.cfg.Settings.Bool(SetInputFilterScrollMotions, false)
}

func (a *App) splitResizeEnabled() bool {
	return a == nil || a.cfg == nil || a.cfg.Settings == nil || a.cfg.Settings.Bool(SetSplitResize, true)
}

func (a *App) projectNavCompactEnabled() bool {
	return a == nil || a.cfg == nil || a.cfg.Settings == nil || a.cfg.Settings.Bool(SetProjectNavCompact, true)
}

func (a *App) projectNavPriorityOrderEnabled() bool {
	return a == nil || a.cfg == nil || a.cfg.Settings == nil || a.cfg.Settings.Bool(SetProjectNavPriorityOrder, true)
}

func (a *App) repoAutoHarvestPanesEnabled() bool {
	return a == nil || a.cfg == nil || a.cfg.Settings == nil || a.cfg.Settings.Bool(SetRepoAutoHarvestPanes, true)
}

func (a *App) richAddToQueueEnabled() bool {
	return a == nil || a.cfg == nil || a.cfg.Settings == nil || a.cfg.Settings.Bool(SetRichAddToQueue, true)
}

func (a *App) detachFocusTarget() string {
	if a == nil || a.cfg == nil || a.cfg.Settings == nil {
		return DetachFocusLeft
	}
	// Honor legacy terminal.focusRailOnDetach=false if user explicitly turned it
	// off and did not override terminal.detachFocusTarget.
	if raw, set := a.cfg.userSettings[SetDetachFocusTarget]; set {
		if s, ok := raw.(string); ok && s != "" {
			return s
		}
	}
	if raw, set := a.cfg.userSettings[SetFocusRailOnDetach]; set {
		if b, ok := raw.(bool); ok && !b {
			return DetachFocusStay
		}
	}
	return a.cfg.Settings.String(SetDetachFocusTarget, DetachFocusLeft)
}

func (a *App) hintsDefaultAction() string {
	if a.cfg == nil || a.cfg.Settings == nil {
		return HintsActionCopy
	}
	switch a.cfg.Settings.String(SetHintsDefaultAction, HintsActionCopy) {
	case HintsActionInsert, HintsActionOpen, HintsActionReveal, HintsActionPick:
		return a.cfg.Settings.String(SetHintsDefaultAction, HintsActionCopy)
	default:
		return HintsActionCopy
	}
}

func (a *App) projectHomeQueueProgressEnabled() bool {
	return a.cfg == nil || a.cfg.Settings == nil || a.cfg.Settings.Bool(SetProjectHomeQueueProgress, true)
}

func (a *App) projectHomeDashboardEnabled() bool {
	return a.cfg == nil || a.cfg.Settings == nil || a.cfg.Settings.Bool(SetProjectHomeDashboard, true)
}

func (a *App) panesCompactTopAreaEnabled() bool {
	return a.cfg == nil || a.cfg.Settings == nil || a.cfg.Settings.Bool(SetPanesCompactTopArea, true)
}

func (a *App) hierarchyLayout() string {
	if a.cfg.Settings == nil {
		return WorkHierarchyLayoutAuto
	}
	if v, ok := a.cfg.userSettings[SetWorkHierarchyLayout].(string); ok && v != "" {
		switch v {
		case WorkHierarchyLayoutAuto, WorkHierarchyLayoutTree, WorkHierarchyLayoutTable:
			return v
		}
	}
	if v, ok := a.cfg.userSettings[SetWorkTasksLayout].(string); ok && v != "" {
		switch v {
		case WorkTasksLayoutTree:
			return WorkHierarchyLayoutTree
		case WorkTasksLayoutTable:
			return WorkHierarchyLayoutTable
		}
	}
	if v := a.cfg.Settings.String(SetWorkHierarchyLayout, WorkHierarchyLayoutAuto); v != "" {
		return v
	}
	return WorkHierarchyLayoutAuto
}

// matchMode is how a table's filter matches until the owner changes it.
func (a *App) matchMode() table.MatchMode {
	if v, ok := a.cfg.userSettings[legacyMatchModeID].(string); ok && v != "" {
		if _, set := a.cfg.userSettings[SetMatchMode]; !set {
			return table.MatchMode(v)
		}
	}
	return table.MatchMode(a.cfg.Settings.String(SetMatchMode, string(table.MatchSubstring)))
}

func (a *App) wrapInputs() bool {
	if a == nil || a.cfg == nil || a.cfg.Settings == nil {
		return true
	}
	return a.cfg.Settings.Bool(SetWrapInputs, true)
}

func (a *App) enterOpensShow() bool {
	if a == nil || a.cfg == nil || a.cfg.Settings == nil {
		return false
	}
	return a.cfg.Settings.Bool(SetEnterOpensShow, false)
}

func (a *App) featuresCaptureDockedEnabled() bool {
	if a == nil || a.cfg == nil || a.cfg.Settings == nil {
		return false
	}
	return a.cfg.Settings.Bool(SetFeaturesCaptureDocked, false)
}

func (a *App) threadsIndexShowEnabled() bool {
	return a == nil || a.cfg == nil || a.cfg.Settings == nil || a.cfg.Settings.Bool(SetThreadsIndexShow, true)
}

func (a *App) treeHLFolds() bool {
	if a == nil || a.cfg == nil || a.cfg.Settings == nil {
		return true
	}
	return a.cfg.Settings.Bool(SetTreeHLFolds, true)
}

func (a *App) yankDefaultFormat() string {
	if a == nil || a.cfg == nil || a.cfg.Settings == nil {
		return YankFormatRef
	}
	if a.cfg.Settings.String(SetYankDefaultFormat, YankFormatRef) == YankFormatTitle {
		return YankFormatTitle
	}
	return YankFormatRef
}

func (a *App) pasteContextualEnabled() bool {
	return a == nil || a.cfg == nil || a.cfg.Settings == nil || a.cfg.Settings.Bool(SetPasteContextual, true)
}

func (a *App) remindersTopNavTabEnabled() bool {
	return a == nil || a.cfg == nil || a.cfg.Settings == nil || a.cfg.Settings.Bool(SetRemindersTopNavTab, true)
}

func (a *App) reminderToastsEnabled() bool {
	return a == nil || a.cfg == nil || a.cfg.Settings == nil || a.cfg.Settings.Bool(SetReminderToasts, true)
}

func (a *App) builtinCustomActionsEnabled() bool {
	return a == nil || a.cfg == nil || a.cfg.Settings == nil || a.cfg.Settings.Bool(SetBuiltinCustomActions, true)
}

func (a *App) scopeModeChromeEnabled() bool {
	return a == nil || a.cfg == nil || a.cfg.Settings == nil || a.cfg.Settings.Bool(SetScopeModeChrome, true)
}

func (a *App) scopeModeDefault() string {
	if a == nil || a.cfg == nil || a.cfg.Settings == nil {
		return data.ScopeModeGlobal
	}
	return data.NormalizeScopeMode(a.cfg.Settings.String(SetScopeModeDefault, data.ScopeModeGlobal))
}

// ConfigExport is the configuration in effect: the defaults with the user's
// files laid over them.
type ConfigExport struct {
	ConfigDir    string         `json:"configDir"`
	Settings     map[string]any `json:"settings"`     // every setting and its value
	UserSettings map[string]any `json:"userSettings"` // only what settings.json sets
	Bindings     []core.Binding `json:"bindings"`     // the whole keymap, the user's rows first
	UserBindings []core.Binding `json:"userBindings"` // only the rows of bindings.json
	Warnings     []string       `json:"warnings,omitempty"`
}

// ExportConfig reads the configuration directory and returns what is in
// effect, as indented JSON or, with jsonl, as JSON lines: one {"key","value"}
// object per setting, then one binding per line in keymap order.
func ExportConfig(configDir string, jsonl bool) ([]byte, error) {
	store, err := data.Open(":memory:")
	if err != nil {
		return nil, err
	}
	defer store.Close()
	a, err := New(store, Options{ConfigDir: configDir})
	if err != nil {
		return nil, err
	}
	if jsonl {
		settings, err := config.ExportSettingsJSONL(a.cfg.Settings.Merged())
		if err != nil {
			return nil, err
		}
		rows, err := config.ExportBindingsJSONL(a.bind.bindings)
		if err != nil {
			return nil, err
		}
		return append(settings, rows...), nil
	}
	out := ConfigExport{ConfigDir: configDir, Settings: a.cfg.Settings.Merged(), UserSettings: a.cfg.userSettings, Bindings: a.bind.bindings,
		UserBindings: a.bind.userBindings, Warnings: a.Warnings}
	if out.UserBindings == nil {
		out.UserBindings = []core.Binding{}
	}
	b, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

// projectNavSectionMaxItems is the number of rows a Project left-nav section
// shows before it scrolls inside itself; 0 means unlimited.
func (a *App) projectNavSectionMaxItems() int {
	if a == nil || a.cfg == nil || a.cfg.Settings == nil {
		return 7
	}
	return max(0, a.cfg.Settings.Int(SetProjectsNavSectionMaxItems, 7))
}

func (a *App) showLegacyPanesWorkPages() bool {
	return a != nil && a.cfg != nil && a.cfg.Settings != nil && a.cfg.Settings.Bool(SetShowLegacyPanesWorkPages, false)
}

// defaultHomeCardMaxHeight is the default row cap of a Project Portal Home
// type card (projects.homeCardMaxHeight).
const defaultHomeCardMaxHeight = 8

func (a *App) projectsHomeStarredGridEnabled() bool {
	return a.cfg == nil || a.cfg.Settings == nil || a.cfg.Settings.Bool(SetProjectsHomeStarredGrid, true)
}

// projectsHomeCardMaxHeight is the row cap of each Home type card; 0 means
// uncapped, and a negative value falls back to the default.
func (a *App) projectsHomeCardMaxHeight() int {
	if a.cfg == nil || a.cfg.Settings == nil {
		return defaultHomeCardMaxHeight
	}
	if n := a.cfg.Settings.Int(SetProjectsHomeCardMaxHeight, defaultHomeCardMaxHeight); n >= 0 {
		return n
	}
	return defaultHomeCardMaxHeight
}

func (a *App) finalViewDimAncestorsEnabled() bool {
	return a == nil || a.cfg == nil || a.cfg.Settings == nil || a.cfg.Settings.Bool(SetFinalViewDimAncestors, true)
}

// contextualUndoEnabled reports whether undo/redo are scoped to the current screen and region.
func (a *App) contextualUndoEnabled() bool {
	if a == nil || a.cfg == nil || a.cfg.Settings == nil {
		return true
	}
	return a.cfg.Settings.Bool(SetContextualUndo, true)
}

// undoOnLater is the undo.onLater rule: keep, overwrite or refuse.
func (a *App) undoOnLater() string {
	if a == nil || a.cfg == nil || a.cfg.Settings == nil {
		return data.UndoOnLaterKeep
	}
	return a.cfg.Settings.String(SetUndoOnLater, data.UndoOnLaterKeep)
}

// undoPickerStaysOpen reports whether the undo picker stays open after an action.
func (a *App) undoPickerStaysOpen() bool {
	if a == nil || a.cfg == nil || a.cfg.Settings == nil {
		return true
	}
	return a.cfg.Settings.Bool(SetUndoPickerStaysOpen, true)
}

func (a *App) paletteRunRowEnabled() bool {
	return a == nil || a.cfg == nil || a.cfg.Settings == nil || a.cfg.Settings.Bool(SetPaletteRunRow, true)
}

func (a *App) refPickerFromHereEnabled() bool {
	return a == nil || a.cfg == nil || a.cfg.Settings == nil || a.cfg.Settings.Bool(SetRefPickerFromHere, true)
}
