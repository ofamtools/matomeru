package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"ofam.dev/matomeru/data"
	settingsdefaults "ofam.dev/matomeru/defaults/settings"
	"ofam.dev/matomeru/handlers"
	mtmconfig "ofam.dev/matomeru/internal/config"
	"ofam.dev/matomeru/internal/configfile"
	"ofam.dev/ochazuke/config"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/form"
	"ofam.dev/ochazuke/widgets/modal"
)

// ConfigController owns user settings, theme overlay, file/URL handlers, and
// form draft persistence.
type ConfigController struct {
	Settings *config.Settings
	// Presentations are the nouns' declared presentation forms: the
	// embedded defaults with presentations.json laid over them.
	Presentations *data.PresentationRegistry
	userSettings  map[string]any
	themeOverlay  []byte
	paneAlert     paneAlertConfig // budget and pane style rules, parsed per Settings
	Handlers      *handlers.Registry
	drafts        *form.DraftStore
}

func newConfigController() *ConfigController {
	return &ConfigController{
		userSettings: map[string]any{},
		drafts:       form.NewDraftStore(),
	}
}

// loadConfig lays the user's JSONC files over the defaults.
func (a *App) loadConfig(dir string) {
	read := func(name string) ([]byte, bool) {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if errors.Is(err, os.ErrNotExist) {
			return nil, false
		}
		if err != nil {
			a.warn("%s: %v", name, err)
			return nil, false
		}
		return b, true
	}
	if b, ok := read("settings.json"); ok {
		if s, err := config.LoadSettings(b, DefaultSettings()); err != nil {
			a.warn("settings.json: %v", err)
		} else if user, err := readUserSettings(b); err != nil {
			a.warn("settings.json: %v", err)
		} else {
			a.cfg.Settings, a.cfg.userSettings = s, user
		}
	}
	if b, ok := read("themes.json"); ok {
		if _, err := config.LoadTheme(b, ui.DefaultDarkTheme()); err != nil {
			a.warn("themes.json: %v", err)
		} else {
			a.cfg.themeOverlay = b
		}
	}
	if b, ok := read(presentationsFileName); ok {
		a.loadPresentations(b)
	}
	if b, ok := read("bindings.json"); ok {
		user, err := config.LoadBindings(b)
		if err != nil {
			a.warn("bindings.json: %v", err)
			return
		}
		// A row that is not a valid binding is left out, so it can never
		// shadow a key that works. One warning says how many were, and why
		// the first one was: a file written for another version of mtm does
		// not fill the status line.
		bad, first := map[int]bool{}, ""
		for _, d := range config.CheckBindings(Modes(), user, a.bind.specs...) {
			if d.Severity != config.SevError {
				continue
			}
			if len(bad) == 0 {
				first = fmt.Sprintf("row %d: %s", d.Index+1, d.Message)
			}
			bad[d.Index] = true
		}
		var good []core.Binding
		for i, row := range user {
			if !bad[i] {
				good = append(good, row)
			}
		}
		if len(bad) > 0 {
			a.warn("bindings.json: %d of %d rows are not v2 bindings and were left out (%s)", len(bad), len(user), first)
		}
		a.bind.userBindingsRaw = slices.Clone(user)
		a.bind.userBindings = good
		a.bind.bindings = config.MergeBindings(a.baseBindings(), good)
	}
}

// The declared settings: each has a spec, so the Settings overlay (S) is a
// form over them and a change applies at once.
const (
	SetTheme                           = "ui.theme"
	SetFilesScanDepth                  = "files.scanDepth"
	SetFilesDefaultSort                = "files.defaultSort"
	SetFilesBrowseShowHidden           = "files.browseShowHidden"
	SetDensity                         = "ui.density"
	SetBorderStyle                     = "ui.borderStyle"
	SetShowMetadata                    = "show.metadata"
	SetShowSectionFilter               = "show.sectionFilter"
	SetShowEmpty                       = "show.emptyRelations"
	SetShowContent                     = "show.content"
	SetFlagsColumn                     = "index.flagsColumn"
	SetMatchMode                       = "index.defaultMatchMode"
	SetEditUniversal                   = "edit.showUniversalFields"
	SetEditExtra                       = "edit.showExtraFields"
	SetLaneBar                         = "panes.laneProgressBar"
	SetRailAutoWiden                   = "panes.railAutoWiden"
	SetRailStateColumn                 = "panes.railStateColumn"
	SetShowTOC                         = "panes.showTOC"
	SetPanesGroup                      = "panes.group"
	SetToast                           = "ui.toast"
	SetTreeGuides                      = "ui.treeGuides"
	SetConfirmQuit                     = "confirm.quit"
	SetConfirmDaemonReset              = "confirm.daemonReset"
	SetConfirmArchive                  = "confirm.archive"
	SetTablePresets                    = "table.presets"
	SetTableColumns                    = "table.columns"
	SetNounIndexRichHeader             = "ui.nounIndexRichHeader"
	SetWorkTasksLayout                 = "work.tasksLayout"
	SetWorkHierarchyLayout             = "work.hierarchyLayout"
	SetRowSemanticStyling              = "ui.rowSemanticStyling"
	SetStatusIcons                     = "ui.statusIcons"
	SetTreeTopLevelGap                 = "ui.treeTopLevelGap"
	SetAutoArchiveExited               = "terminal.autoArchiveOnExit"
	SetScrollOff                       = "ui.scrolloff"
	SetModalScrollOff                  = "ui.modalScrolloff"
	SetSideScrollOff                   = "ui.sidescrolloff"
	SetPickerDefaultMode               = "ui.pickerDefaultMode"
	SetPickerWrap                      = "ui.pickerWrap"
	SetPickerStart                     = "ui.pickerStart"
	SetModalFixedSize                  = "ui.modalFixedSize"
	SetModalSizes                      = "ui.modalSizes"
	SetViewCycle                       = "ui.viewCycle"
	SetFormReactiveFields              = "edit.reactiveFields"
	SetFormFilter                      = "form.filter"
	SetFormRefIDs                      = "form.refIds"
	SetSettingsLayout                  = "settings.layout"
	SetSettingsShortLabels             = "settings.shortLabels"
	SetSettingsFilterOnOpen            = "settings.filterOnOpen"
	SetSessionRecord                   = "session.record"
	SetSessionPromptSaveOnExit         = "session.promptSaveOnExit"
	SetToolsFDBinary                   = "tools.fdBinary"
	SetSearchFDMaxResults              = "search.fdMaxResults"
	SetSearchPanesIncludeTranscripts   = "search.panesIncludeTranscripts"
	SetSearchPanesIncludeArchived      = "search.panesIncludeArchived"
	SetSearchPanesMaxLogKB             = "search.panesMaxLogKB"
	SetSessionUXNotes                  = "session.uxNotes"
	SetPageLockScroll                  = "panes.pageLockScroll"
	SetInteractiveCanvas               = "panes.interactiveCanvas"
	SetCanvasRowMotions                = "page.canvasRowMotions"
	SetTOCLivePreview                  = "panes.tocLivePreview"
	SetEdgeFocusSpill                  = "nav.edgeFocusSpill"
	SetKindDefaultTraits               = "nav.kindDefaultTraits"
	SetLongJumpPolicy                  = "nav.longJumpPolicy"
	SetScrollFollowTrait               = "nav.scrollFollowTrait"
	SetVerboseHookBar                  = "panes.verboseHookBar"
	SetLaneInTOC                       = "panes.laneInTOC"
	SetCompactTOC                      = "panes.compactTOC"
	SetTOCGrouped                      = "panes.tocGrouped"
	SetModalEscapeGuard                = "modal.escapeGuard"
	SetFormBoolBadge                   = "form.boolBadge"
	SetFormEnumAutocomplete            = "form.enumAutocomplete"
	SetModalStackUnder                 = "modal.stackUnder"
	SetModalClickOutside               = "modal.clickOutside"
	SetRefPickerCloseOnPick            = "refPicker.closeOnPick"
	SetWrapInputs                      = "ui.wrapInputs"
	SetWrapOutline                     = "ui.wrapOutline"
	SetOutlineEnterNewline             = "outline.enterNewline"
	SetOutlineStartCollapsed           = "outline.startCollapsed"
	SetOutlineMarkdown                 = "outline.markdown"
	SetCardBorderStyle                 = "ui.cardBorderStyle"
	SetRailEnterMode                   = "panes.railEnterMode"
	SetSideTermSplit                   = "panes.sideTermSplit"
	SetInheritProjectTask              = "panes.inheritProjectTask"
	SetFocusRailOnExit                 = "terminal.focusRailOnExit"
	SetCloseOnExit                     = "terminal.closeOnExit"
	SetFocusRailOnDetach               = "terminal.focusRailOnDetach"
	SetExtensionsShowCatalog           = "extensions.showCatalog"
	SetExtensionCatalogDiagnostics     = "extensions.showCatalogDiagnostics"
	SetWebMDAutoRefresh                = "web.md.autoRefresh"
	SetWebMDSideBySide                 = "web.md.sideBySide"
	SetWebMDSideBySideProxy            = "web.md.sideBySideProxy"
	SetWebMDSideBySideProxyBar         = "web.md.sideBySideProxyBar"
	SetWebMDSideBySideProxyMode        = "web.md.sideBySideProxyMode"
	SetExtensionsGoPrivate             = "extensions.goPrivate"
	SetExtensionsMountOnStart          = "extensions.mountOnStart"
	SetFocusHintsStyle                 = "hints.focusStyle"
	SetFocusHintsDrilldown             = "hints.focusDrilldown"
	SetFocusHintsScope                 = "hints.focusScope"
	SetHintsFieldLabels                = "hints.fieldLabels"
	SetHintsFieldAlphabet              = "hints.fieldAlphabet"
	SetHintsModifierActions            = "hints.modifierActions"
	SetComposerCompact                 = "panes.composerCompact"
	SetComposerWrap                    = "panes.composerWrap"
	SetArchiveAnimation                = "ui.archiveAnimation"
	SetArchiveAnimationMs              = "ui.archiveAnimationMs"
	SetArchiveCursorNeighbour          = "ui.archiveCursorNeighbour"
	SetTasksShowNoteIndicators         = "tasks.showNoteIndicators"
	SetTasksInlineNoteThreads          = "tasks.inlineNoteThreads"
	SetTasksLockThreadEdits            = "tasks.lockThreadEdits"
	SetNotesSendToAgent                = "notes.sendToAgent"
	SetProjectWorkspaceInPanes         = "project.workspaceInPanes"
	SetProjectOutlineAsPage            = "project.outlineAsPage"
	SetProjectNavSections              = "project.navSections"
	SetContextAutoInject               = "context.autoInjectProjectContext"
	SetContextExtractCodeBlocks        = "context.extractCodeBlocks"
	SetProjectContextReview            = "project.contextReview"
	SetEnterOpensShow                  = "ui.enterOpensShow"
	SetTreeHLFolds                     = "tree.hlFolds"
	SetProjectsTopNavTab               = "projects.topNavTab.enabled"
	SetProjectsDynamicTabs             = "projects.dynamicTabs.enabled"
	SetProjectsChildPaneView           = "projects.childPaneView.enabled"
	SetProjectsNavTree                 = "projects.navTree"
	SetProjectsNavSurfaceUnread        = "projects.navSurfaceUnread"
	SetOutlineGutter                   = "outline.gutter"
	SetChromeSystemStats               = "ui.chromeSystemStats"
	SetSelfHostedFeaturesEnabled       = "selfHosted.featuresPage.enabled"
	SetSelfHostedFeaturesRepoPath      = "selfHosted.featuresPage.repoPath"
	SetFeaturesItemization             = "features.itemization"
	SetFeaturesCaptureDocked           = "features.captureDocked"
	SetFeaturesDomainNav               = "features.domainNav"
	SetHintsDefaultAction              = "hints.defaultAction"
	SetProjectHomeDashboard            = "project.homeDashboard"
	SetPanesCompactTopArea             = "panes.compactTopArea"
	SetFilterInPlaceTree               = "filter.inPlaceTree"
	SetAttachmentsEnabled              = "input.clipboardAttachments"
	SetAttachmentsDir                  = "attachments.dir"
	SetProjectsNavSurfaceContextUnread = "projects.navSurfaceContextUnread"
	SetProjectsNavUnreadDotOnly        = "projects.navUnreadDotOnly"
	SetProjectsNavLaneProgressBar      = "projects.navLaneProgressBar"
	SetProjectsNavSectionMaxItems      = "projects.navSectionMaxItems"
	SetProjectsNavRevealCurrent        = "projects.navRevealCurrent"
	SetFilterBarBottomLeft             = "ui.filterBarBottomLeft"
	SetShowLayout                      = "show.layout"
	SetShowHideEmptyRelations          = "show.hideEmptyRelations"
	SetShowEmptyMode                   = "show.empty"
	SetShowFieldGroups                 = "show.fieldGroups"
	SetShowFieldOrder                  = "show.fieldOrder"
	SetShowCellFocus                   = "show.cellFocus"
	SetEditSurface                     = "edit.surface"
	SetIndexEnterFocusesPage           = "index.enterFocusesPage"
	SetShowEnterEditsField             = "show.enterEditsField"
	SetShowInlineEdit                  = "show.inlineEdit"
	SetTopChromeRedesign               = "ui.topChromeRedesign"
	SetHintsNounFirst                  = "ui.hintsNounFirst"
	SetHelpGroupByVerb                 = "ui.helpGroupByVerb"
	SetHelpOrder                       = "ui.helpOrder"
	SetHelpShowOverridden              = "ui.helpShowOverridden"
	SetDetachFocusTarget               = "terminal.detachFocusTarget"
	SetFlagsOnLeft                     = "ui.flagsOnLeft"
	SetFlagGutterColumns               = "ui.flagGutterColumns"
	SetColorByRecency                  = "ui.colorByRecency"
	SetStickyTreeBreadcrumbs           = "ui.stickyTreeBreadcrumbs"
	DetachFocusLeft                    = "left"
	DetachFocusRail                    = "rail"
	DetachFocusStay                    = "stay"
	SetActionLogEnabled                = "ui.actionLogEnabled"
	SetActionLogDispatchFields         = "actionLog.dispatchFields"
	SetActionLogPage                   = "ui.actionLogPage"
	SetPageExportLive                  = "page.exportLive"
	SetPageExportDebounceMs            = "page.exportDebounceMs"
	SetProjectPortalOnP                = "project.portalOnP"
	SetPagedNoteComposer               = "ui.pagedNoteComposer"
	SetLivePointerChips                = "ui.livePointerChips"
	SetCompactTestOutput               = "runs.compactTestOutput"
	SetZeroFieldQueryDefault           = "ui.zeroFieldQueryDefault"
	SetProjectHomeQueueProgress        = "projects.homeQueueProgress"
	SetProjectsHomeStarredGrid         = "projects.homeStarredGrid"
	SetProjectsHomeCardMaxHeight       = "projects.homeCardMaxHeight"
	SetThreadsIMessageStyle            = "threads.imessageStyle"
	SetThreadsIndexShow                = "threads.indexShow"
	SetSessionsDeskChecklist           = "sessions.showChecklist"
	SetAnswerShowQuestion              = "questions.answerShowQuestion"
	SetProjectNavPreselectTask         = "projects.navPreselectTask"
	SetProjectNavShowNewItems          = "projects.navShowNewItems"
	SetShowTitleAttachmentChips        = "show.titleAttachmentChips"
	SetPanesKeepCompletedLaneBars      = "panes.keepCompletedLaneBars"
	SetFocusHideNonPriority            = "focus.hideNonPriorityProjects"
	SetFocusEnforceLocks               = "focus.enforceLocks"
	SetFocusChromeCountdown            = "focus.chromeCountdown"
	SetDeclarativePresentations        = "ui.declarativePresentations"
	SetInputReadlinePriority           = "input.readlinePriority"
	SetInputFilterScrollMotions        = "input.filterScrollMotions"
	SetSplitResize                     = "ui.splitResize"
	SetContextBudgetAlert              = "ui.contextBudgetAlert"
	SetProjectNavCompact               = "ui.projectNavCompact"
	SetProjectNavPriorityOrder         = "ui.projectNavPriorityOrder"
	SetBuiltinCustomActions            = "ui.builtinCustomActions"
	SetRepoAutoHarvestPanes            = "repo.autoHarvestPanes"
	SetRichAddToQueue                  = "ui.richAddToQueue"
	SetWorkSelectionShape              = "work.selectionShape"
	SetQueueGroupSelection             = "queue.groupSelection"
	SetPaletteRunRow                   = "ui.palette.runRow"
	SetRefPickerFromHere               = "ui.refPicker.fromHere"
	SetTOCStyle                        = "panes.tocStyle"
	SetSearchHighlight                 = "ui.searchHighlight"
	SetOutlineAutoSuggest              = "outline.autoSuggest"
	SetFeaturesOutline                 = "features.outline"
	SetProjectNavMode                  = "ui.projectNavMode"
	SetProjectSectionPickerNested      = "ui.projectSectionPickerNested"
	SetOutlineCleanSlateProjectPicker  = "outline.cleanSlateProjectPicker"
	SetActionsContextChainPicker       = "actions.contextChainPicker"
	SetActionsContextRelationsLimit    = "actions.contextRelationsLimit"
	SetCaptureComposeEnabled           = "ui.captureComposeEnabled"
	SetPinnedAgentChrome               = "ui.pinnedAgentChrome"
	SetYankDefaultFormat               = "yank.defaultFormat"
	SetPasteContextual                 = "paste.contextual"
	YankFormatRef                      = "ref"
	YankFormatTitle                    = "title"
	SetRemindersTopNavTab              = "ui.remindersTopNavTab"
	SetReminderToasts                  = "ui.reminderToasts"
	SetOutlineRescoping                = "ui.outlineRescoping"
	SetShowLegacyPanesWorkPages        = "ui.showLegacyPanesWorkPages"
	SetPageHydrateRefCards             = "pages.hydrateRefCards"
	SetPageSelectionShow               = "pages.selectionShow"
	SetIndexPaneLayout                 = "index.paneLayout"
	SetIndexPaneTitleLines             = "index.paneTitleLines"
	SetIndexPaneWrapFields             = "index.paneWrapFields"
	SetFinalViewDimAncestors           = "ui.finalViewDimAncestors"
	SetOpenShowInTab                   = "ui.openShowInTab"
	SetPagesKeepOpen                   = "pages.keepOpen"
	SetContextualUndo                  = "ui.contextualUndo"
	SetUndoOnLater                     = "undo.onLater"
	SetUndoPickerStaysOpen             = "undo.pickerStaysOpen"
	SetScopeModeChrome                 = "ui.scopeModeChrome"
	SetScopeModeDefault                = "ui.scopeModeDefault"
	SetDailyOutlineEnabled             = "dailyOutline.enabled"
	SetDailyOutlineProjectTitle        = "dailyOutline.projectTitle"
	SetDailyOutlineDateFormat          = "dailyOutline.dateFormat"
	HintsActionCopy                    = "copy"
	HintsActionInsert                  = "insert"
	HintsActionOpen                    = "open"
	HintsActionReveal                  = "reveal"
	HintsActionPick                    = "pick"
	SelfHostedFeaturesAuto             = "auto"
	SelfHostedFeaturesOn               = "on"
	SelfHostedFeaturesOff              = "off"
	FocusHintsInline                   = "inline"
	FocusHintsOverlay                  = "overlay"
	FocusHintsBoth                     = "both"
	FocusHintsScopeAll                 = "all"
	FocusHintsScopeLayout              = "layout"
	FocusHintsScopeStops               = "stops"
	RailEnterModeLive                  = "live"
	RailEnterModeTOC                   = "toc"
	PickerDefaultModeNormal            = modal.PickerStartOwn
	PickerDefaultModeAllNormal         = modal.PickerStartList
	PickerDefaultModeFilter            = modal.PickerStartFilter
	WorkTasksLayoutTree                = "tree"
	WorkTasksLayoutTable               = "table"
	WorkHierarchyLayoutAuto            = "auto"
	WorkHierarchyLayoutTree            = "tree"
	WorkHierarchyLayoutTable           = "table"
	PanesGroupProjectPane              = "project-pane"
	PanesGroupFlat                     = "flat"
	defaultThemeName                   = "ochazuke-dark"
	settingsFileName                   = "settings.json"
	bindingsFileName                   = "bindings.json"
	// setTerminalDaemon is read from settings.json only (it has no row in
	// the settings form): panes run in a daemon when one is reachable.
	setTerminalDaemon = "terminal.daemon"
	// factOpenable is set on a row whose record "o" can open.
	factOpenable      = "openable"
	themesFileName    = "themes.json"
	railRatio         = 0.23
	railRatioWidened  = 0.39
	laneBarHint       = "ctrl+a L"
	legacyMatchModeID = "matchMode"
)

// ThemeNames lists the built-in themes a user can pick.
func ThemeNames() []string {
	var out []string
	for _, t := range ui.ThemePresets() {
		out = append(out, t.Name)
	}
	return out
}

// SettingSpecs returns the settings shown in the Settings form, in display order.
func SettingSpecs() []core.ParamSpec {
	return settingsdefaults.MustLoad().Form(map[string]func() []string{"themePresets": ThemeNames})
}

// DefaultSettings returns the bundled defaults for every setting.
func DefaultSettings() map[string]any {
	return settingsdefaults.MustLoad().Defaults()
}

// readUserSettings parses the user's settings file into the keys it sets.
func readUserSettings(b []byte) (map[string]any, error) {
	out := map[string]any{}
	clean := config.StripJSONC(b)
	if len(slices.DeleteFunc(slices.Clone(clean), func(c byte) bool { return c == ' ' || c == '\n' || c == '\t' || c == '\r' })) == 0 {
		return out, nil
	}
	err := json.Unmarshal(clean, &out)
	return out, err
}

// reloadSettings rebuilds Settings from the keys the user set.
func (a *App) reloadSettings() {
	previousPathSort := a.filesDefaultSort()
	previousNavMode := a.defaultProjectNavMode()
	b, err := json.Marshal(a.cfg.userSettings)
	if err == nil {
		var s *config.Settings
		if s, err = config.LoadSettings(b, DefaultSettings()); err == nil {
			a.cfg.Settings = s
		}
	}
	if err != nil {
		a.warn("settings: %v", err)
	}
	if a.files != nil && a.files.sortMode == "" && previousPathSort != a.filesDefaultSort() {
		a.refreshFilesPaths()
	}
	if a.proj != nil && previousNavMode != a.defaultProjectNavMode() {
		clear(a.proj.navModeByProject)
	}
	a.syncToastSetting()
	a.syncSessionRecorder()
	a.syncOutlineRescopingSetting()
	a.syncStoreOrderings()
	a.applyRendererSettings()
	a.viewMemo.gen++
}

func cardBorderStyleValue(v string) string {
	switch v {
	case ui.CardBorderSubtle:
		return ui.CardBorderSubtle
	case ui.CardBorderRounded:
		return ui.CardBorderRounded
	case ui.CardBorderMinimal:
		return ui.CardBorderMinimal
	case ui.CardBorderNone:
		return ui.CardBorderNone
	default:
		return ui.CardBorderSubtle
	}
}

// withUserThemeSettings lays the density, border style and card border
// style the user set over theme.
func (a *App) withUserThemeSettings(theme ui.Theme) ui.Theme {
	if v, ok := a.cfg.userSettings[SetDensity].(string); ok && v != "" {
		theme.Density = v
	}
	if v, ok := a.cfg.userSettings[SetBorderStyle].(string); ok && v != "" {
		theme.BorderStyle = v
	}
	theme.CardBorderStyle = cardBorderStyleValue(a.cfg.Settings.String(SetCardBorderStyle, ui.CardBorderSubtle))
	if v, ok := a.cfg.userSettings[SetCardBorderStyle].(string); ok && v != "" {
		theme.CardBorderStyle = cardBorderStyleValue(v)
	}
	return theme
}

// theme builds the theme the settings ask for: the named preset, the
// density, border style and card border style the user set over it,
// Matomeru's own tokens (theme_tokens.json), then the user's themes.json.
func (a *App) theme() ui.Theme {
	theme := ui.DefaultDarkTheme()
	name := a.cfg.Settings.String(SetTheme, defaultThemeName)
	presets := map[string]ui.Theme{}
	for _, t := range ui.ThemePresets() {
		presets[t.Name] = t
	}
	// A named theme of themes.json ("themes") starts from its base preset
	// and is laid over everything else, last.
	entry := mtmconfig.ThemeEntries(a.cfg.themeOverlay)[name]
	if t, ok := presets[mtmconfig.ThemeBase(name, entry, presets)]; ok {
		theme = t
	}
	theme = a.withUserThemeSettings(theme)
	// Matomeru's own tokens (theme_tokens.json) sit between the preset and
	// the user's themes.json, which can restyle or blank any of them.
	if t, err := config.LoadTheme(defaultThemeTokens, theme); err == nil {
		theme = t
	}
	if len(a.cfg.themeOverlay) > 0 {
		if t, err := config.LoadTheme(a.cfg.themeOverlay, theme); err == nil {
			theme = t
		}
	}
	if len(entry) > 0 {
		theme = mtmconfig.ApplyThemeEntry(theme, name, entry)
	}
	return theme
}

// drawTheme is the theme the screen draws with: the shell's, else the one
// the settings ask for. Text styled outside the renderer (terminal copy
// mode, hint dimming) takes its tones from it.
func (a *App) drawTheme() ui.Theme {
	if a.Shell != nil && len(a.Shell.Theme.Roles) > 0 {
		return a.Shell.Theme
	}
	return a.theme()
}

// applySettings makes the settings take effect on what is already open: the
// theme of the shell, every open form and the view built from them.
func (a *App) applySettings() {
	if a.trees != nil {
		clear(a.trees.syncCache)
	}
	if a.Shell != nil {
		theme := a.theme()
		theme.Version = a.Shell.Theme.Version + 1 // drops the renderer's caches
		a.Shell.Theme = theme
	}
	a.syncSessionRecorder()
	a.syncStoreLinkSettings()
	ui.KindDefaultTraits = a.settingBoolOr(SetKindDefaultTraits, true)
	a.applyOpenFormSettings()
	a.nav.recCacheKeys = map[string]string{}
	a.panes.railCacheKey = ""
	a.viewMemo.tabsKey = ""
	if a.features != nil {
		a.features.invalidateDetection()
	}
	a.viewMemo.gen++
}

// writeConfig writes one of the user's configuration files atomically, after
// a dated backup of the old one (configfile.Save). Without a
// configuration directory (the smoke run, the tutorial) nothing is written
// and it reports false.
func (a *App) writeConfig(name string, v any) (bool, error) {
	dir := a.opts.ConfigDir
	if dir == "" {
		return false, nil
	}
	_, err := configfile.Save(filepath.Join(dir, name), v, 0o600, time.Now())
	return true, err
}

// settingValues are the current values of the declared settings, with the
// density and border style the theme really has.
func (a *App) settingValues() map[string]any {
	out := map[string]any{}
	for _, sp := range SettingSpecs() {
		if v, ok := a.cfg.Settings.Raw(sp.Name); ok {
			out[sp.Name] = v
		}
	}
	theme := a.theme()
	out[SetDensity], out[SetBorderStyle] = theme.EffectiveDensity(), theme.EffectiveBorderStyle()
	out[SetCardBorderStyle] = cardBorderStyleValue(theme.CardBorderStyle)
	out[SetMatchMode] = string(a.matchMode())
	return out
}

func (a *App) settingsOpen(s core.State, _ core.Command) core.StepResult {
	fm := form.New("Settings", SettingSpecs(), a.settingValues())
	fm.SubmitLabel = "change · applied and saved as you go"
	m := modal.NewFormModal(fm, modal.FormOptions{
		ID:            settingsModalID,
		Scope:         settingsModalID,
		DisableDrafts: true,
		DisableSubmit: true,
		OnChange: func(fm *form.Model, field string) modal.Result {
			a.commitSetting(fm, field)
			return modal.Result{Handled: true}
		},
	})
	where := "not saved: this session has no configuration directory"
	if dir := a.opts.ConfigDir; dir != "" {
		where = "saved to " + filepath.Join(dir, settingsFileName)
	}
	a.say("space and h/l change · applied at once · %s", where)
	s = a.pushModal(s, m) // formOpened gives it its layout and filter
	if a.formOpenOnFilter(settingsModalID, fm) {
		return a.filterStart(s, core.Command{ID: CmdFilterStart})
	}
	return core.Next(s)
}

// commitSetting applies and saves the changed field of the Settings form.
func (a *App) commitSetting(fm *form.Model, name string) {
	if fm == nil {
		return
	}
	if name == "" {
		name = fm.ActiveFieldName()
		if name == "" {
			return
		}
	}
	value, has := fm.TypedValues()[name]
	if !has {
		return
	}
	if old, set := a.cfg.Settings.Raw(name); set && old == value && name != SetDensity && name != SetBorderStyle && name != SetCardBorderStyle {
		return
	}
	a.cfg.userSettings[name] = value
	if name == SetTheme {
		// A preset brings its own density and border style.
		delete(a.cfg.userSettings, SetDensity)
		delete(a.cfg.userSettings, SetBorderStyle)
	}
	a.reloadSettings()
	a.applySettings()
	if name == SetTheme {
		theme := a.theme()
		fm.SetValue(SetDensity, theme.EffectiveDensity())
		fm.SetValue(SetBorderStyle, theme.EffectiveBorderStyle())
	}
	if name == SetMatchMode {
		for _, tbl := range a.nav.tables {
			if tbl.Query == "" {
				tbl.MatchMode = a.matchMode()
			}
		}
	}
	if name == SetPanesGroup {
		a.panes.railGroupSet = false
		a.panes.railCustomGroup = ""
		a.rail()
	}
	if (name == SetWorkHierarchyLayout || name == SetWorkTasksLayout) && a.trees != nil {
		clear(a.trees.layoutOverride)
	}
	if name == SetOutlineStartCollapsed && a.trees != nil {
		a.applyStartCollapsedSetting()
	}
	if name == SetModalEscapeGuard {
		a.resetEscapeGuard()
	}
	if name == SetSelfHostedFeaturesEnabled || name == SetSelfHostedFeaturesRepoPath {
		a.featuresCtrl().invalidateDetection()
		a.viewMemo.gen++
	}
	saved, err := a.writeConfig(settingsFileName, a.cfg.userSettings)
	switch {
	case err != nil:
		a.fail("save settings", err)
	case saved:
		a.say("%s = %s · saved", name, data.Text(value))
	default:
		a.say("%s = %s · for this session", name, data.Text(value))
	}
}

// toggleSetting flips a boolean setting (def is its default), applies it and
// saves it like the settings form does. It returns the new value.
func (a *App) toggleSetting(name string, def bool) bool {
	next := !a.cfg.Settings.Bool(name, def)
	a.cfg.userSettings[name] = next
	a.reloadSettings()
	a.applySettings()
	if _, err := a.writeConfig(settingsFileName, a.cfg.userSettings); err != nil {
		a.fail("save "+name, err)
	}
	return next
}
