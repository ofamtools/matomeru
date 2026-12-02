package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/handlers"
	agentcfg "ofam.dev/matomeru/internal/config"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/config"
	"ofam.dev/ochazuke/core"
	otea "ofam.dev/ochazuke/tea"
	"ofam.dev/ochazuke/traits"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/form"
	"ofam.dev/ochazuke/widgets/modal"
	"ofam.dev/ochazuke/widgets/table"
	"ofam.dev/ochazuke/widgets/tree"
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
	SetPickerDefaultMode               = "ui.pickerDefaultMode"
	SetViewCycle                       = "ui.viewCycle"
	SetFormReactiveFields              = "edit.reactiveFields"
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
	SetTOCLivePreview                  = "panes.tocLivePreview"
	SetEdgeFocusSpill                  = "nav.edgeFocusSpill"
	SetLongJumpPolicy                  = "nav.longJumpPolicy"
	SetScrollFollowTrait               = "nav.scrollFollowTrait"
	SetVerboseHookBar                  = "panes.verboseHookBar"
	SetLaneInTOC                       = "panes.laneInTOC"
	SetCompactTOC                      = "panes.compactTOC"
	SetTOCGrouped                      = "panes.tocGrouped"
	SetModalEscapeGuard                = "modal.escapeGuard"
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
	SetExtensionsGoPrivate             = "extensions.goPrivate"
	SetExtensionsMountOnStart          = "extensions.mountOnStart"
	SetFocusHintsStyle                 = "hints.focusStyle"
	SetFocusHintsDrilldown             = "hints.focusDrilldown"
	SetFocusHintsScope                 = "hints.focusScope"
	SetHintsModifierActions            = "hints.modifierActions"
	SetComposerCompact                 = "panes.composerCompact"
	SetComposerWrap                    = "panes.composerWrap"
	SetArchiveAnimation                = "ui.archiveAnimation"
	SetArchiveAnimationMs              = "ui.archiveAnimationMs"
	SetTasksShowNoteIndicators         = "tasks.showNoteIndicators"
	SetTasksInlineNoteThreads          = "tasks.inlineNoteThreads"
	SetTasksLockThreadEdits            = "tasks.lockThreadEdits"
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
	SetFilterBarBottomLeft             = "ui.filterBarBottomLeft"
	SetShowLayout                      = "show.layout"
	SetShowHideEmptyRelations          = "show.hideEmptyRelations"
	SetTopChromeRedesign               = "ui.topChromeRedesign"
	SetHintsNounFirst                  = "ui.hintsNounFirst"
	SetDetachFocusTarget               = "terminal.detachFocusTarget"
	SetFlagsOnLeft                     = "ui.flagsOnLeft"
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
	SetFinalViewDimAncestors           = "ui.finalViewDimAncestors"
	SetOpenShowInTab                   = "ui.openShowInTab"
	SetContextualUndo                  = "ui.contextualUndo"
	SetUndoOnLater                     = "undo.onLater"
	SetUndoPickerStaysOpen             = "undo.pickerStaysOpen"
	SetScopeModeChrome                 = "ui.scopeModeChrome"
	SetScopeModeDefault                = "ui.scopeModeDefault"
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
	PickerDefaultModeNormal            = "normal"
	PickerDefaultModeAllNormal         = "all-normal"
	PickerDefaultModeFilter            = "filter"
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

// SettingSpecs returns the declared settings in display order. Their
// defaults are part of DefaultSettings.
func SettingSpecs() []core.ParamSpec {
	enum := func(name, def, desc string, values ...string) core.ParamSpec {
		return core.ParamSpec{Name: name, Type: core.ParamString, Enum: values, Default: def, Description: desc}
	}
	flag := func(name string, def bool, desc string) core.ParamSpec {
		return core.ParamSpec{Name: name, Type: core.ParamBool, Default: def, Description: desc}
	}
	specs := append([]core.ParamSpec{
		enum(SetTheme, defaultThemeName, "colour theme", ThemeNames()...),
		enum(SetDensity, ui.DensityBalanced, "rows per form field and card spacing", ui.DensityCompact, ui.DensityBalanced, ui.DensitySpacious),
		enum(SetBorderStyle, ui.BorderRounded, "how panels and cards are framed", ui.BorderRounded, ui.BorderSharp, ui.BorderMinimal, ui.BorderNone),
		flag(SetShowMetadata, true, "Show pages list created, updated and revision"),
		flag(SetShowEmpty, true, "Show pages keep relation sections that hold nothing"),
		flag(SetFlagsColumn, true, "Index tables end with the flags column (unread, star, snooze, archive)"),
		enum(SetMatchMode, string(table.MatchSubstring), "how a new filter matches", string(table.MatchSubstring), string(table.MatchFuzzy), string(table.MatchRegex)),
		flag(SetEditUniversal, true, "Edit forms offer star, archive and snooze"),
		flag(SetEditExtra, true, "Edit forms offer fields the schema does not declare"),
		flag(SetLaneBar, false, "the lane progress bar above a pane's site (opt-in; lane appears in TOC by default)"),
		flag(SetRailAutoWiden, false, "the pane rail widens while it has the focus"),
		flag(SetRailStateColumn, false, "show a separate spelled-out State column in the left pane rail instead of an inline status icon"),
		flag(SetShowTOC, true, "the pane's Pages table of contents rail"),
		enum(SetPanesGroup, PanesGroupProjectPane, "how panes are grouped in the rail", PanesGroupProjectPane, PanesGroupFlat),
		flag(SetToast, true, "show transient toast notifications"),
		flag(SetTreeGuides, true, "draw box-drawing guide lines in tree views"),
		flag(SetRowSemanticStyling, true, "apply semantic row and cell tones from schema rules"),
		flag(SetStatusIcons, true, "show declarative status icons in tables, trees, and pickers"),
		flag(SetTreeTopLevelGap, true, "draw a blank line between top-level items in tree views"),
		flag(SetConfirmQuit, true, "prompt before quitting Matomeru"),
		flag(SetConfirmDaemonReset, true, "prompt before resetting the daemon and dropping all live panes"),
		flag(SetAutoArchiveExited, true, "auto-detach and archive panes when their process exits"),
		{Name: SetScrollOff, Type: core.ParamInt, Default: 5, Description: "context lines kept above and below the cursor when scrolling"},
		enum(SetWorkTasksLayout, WorkTasksLayoutTree, "how tasks are displayed in 2 Work (tree or table)", WorkTasksLayoutTree, WorkTasksLayoutTable),
		enum(SetWorkHierarchyLayout, WorkHierarchyLayoutAuto, "how hierarchical nouns are displayed in 2 Work (auto, tree, or table)", WorkHierarchyLayoutAuto, WorkHierarchyLayoutTree, WorkHierarchyLayoutTable),
		enum(SetPickerDefaultMode, PickerDefaultModeNormal, "initial mode when opening pickers (normal, all-normal, or filter)", PickerDefaultModeNormal, PickerDefaultModeAllNormal, PickerDefaultModeFilter),
		flag(SetViewCycle, true, "cycle focused component views, layouts, density, and saved presets with ( / ) (normal) / alt+v (insert)"),
		flag(SetFormReactiveFields, true, "evaluate reactive VisibleWhen predicates in forms (false shows all fields)"),
		flag(SetSessionRecord, true, "record session events into a bounded in-memory ring buffer"),
		flag(SetSessionPromptSaveOnExit, false, "prompt to save the session recording before quitting"),
		{Name: SetToolsFDBinary, Type: core.ParamString, Default: "", Description: "path or command name for fd/fdfind file search binary (empty auto-detects fd then fdfind)"},
		{Name: SetSearchFDMaxResults, Type: core.ParamInt, Default: defaultFDMaxResults, Description: "default maximum results returned by fd file search (0 = unlimited)"},
		flag(SetSearchPanesIncludeTranscripts, true, "include external agent session transcripts (Claude/Codex/Gemini) in global pane search (F)"),
		flag(SetSearchPanesIncludeArchived, false, "include archived panes by default in global pane search (F)"),
		{Name: SetSearchPanesMaxLogKB, Type: core.ParamInt, Default: defaultPaneSearchMaxLogKB, Description: "maximum tail size in KiB read per session transcript during global pane search"},
		flag(SetSessionUXNotes, true, "enable zero-interruption in-context UX note capture (alt+n) and session note replay"),
		flag(SetPageLockScroll, true, "lock reading and scrolling inside a ui.page until explicit detach (esc/q/ctrl+a d)"),
		flag(SetInteractiveCanvas, true, "make canvas tables, Markdown links, and checkboxes interactive in reading mode"),
		flag(SetTOCLivePreview, true, "live-preview the focused canvas in the right panel while moving through the middle rail"),
		flag(SetEdgeFocusSpill, false, "allow j/k at list or pane edges to silently spill focus to adjacent panes"),
		enum(SetLongJumpPolicy, traits.LongJumpHalfPage, "moving focus to an off-screen item first scrolls half a page toward it (half-page) or reveals it at once (jump)", traits.LongJumpHalfPage, traits.LongJumpDirect),
		flag(SetScrollFollowTrait, true, "scroll areas keep their offset and follow focus with ui.scrolloff rows of padding (off: the focused item is pinned flush to the bottom edge from the top)"),
		flag(SetVerboseHookBar, false, "show verbose tool, subagent, and summary text in the pane hook indicator"),
		flag(SetLaneInTOC, true, "show the pane's active lane and progress counter inside the pane TOC"),
		flag(SetCompactTOC, true, "render pane TOC entries as compact 1-line scannable rows"),
		flag(SetTOCGrouped, true, "group pane TOC entries into collapsible Pinned / Active / Pages sections"),
		enum(SetModalEscapeGuard, traits.EscapeGuardDouble, "guard against accidental esc modal close (double, cooloff, both, off)", traits.EscapeGuardDouble, traits.EscapeGuardCooloff, traits.EscapeGuardBoth, traits.EscapeGuardOff),
		flag(SetWrapInputs, true, "wrap long text in form inputs so overflow stays visible"),
		flag(SetWrapOutline, true, "wrap long titles and multiline items in trees and outline"),
		flag(SetOutlineEnterNewline, true, "pressing enter in inline outline edit commits the row and starts a new sibling below"),
		enum(SetOutlineMarkdown, OutlineMarkdownRendered, "how outline rows show inline Markdown (rendered, raw-on-cursor, off); the row being edited is always raw", OutlineMarkdownRendered, OutlineMarkdownRawOnCursor, OutlineMarkdownOff),
		flag(SetOutlineStartCollapsed, true, "Start outlines and hierarchical trees collapsed to reduce visual noise"),
		enum(SetCardBorderStyle, ui.CardBorderSubtle, "how cards are framed (subtle, rounded, minimal, none)", ui.CardBorderSubtle, ui.CardBorderRounded, ui.CardBorderMinimal, ui.CardBorderNone),
		enum(SetRailEnterMode, RailEnterModeLive, "what enter on a pane in the left rail does (live enters terminal, toc focuses pages)", RailEnterModeLive, RailEnterModeTOC),
		flag(SetSideTermSplit, true, "open ctrl+a t / ctrl+a v as a side-by-side split beside the active pane"),
		flag(SetInheritProjectTask, true, "auto-inherit the active top-level project task when creating records in 1 Panes"),
		flag(SetCloseOnExit, true, "when a terminal's process exits, close the scratch, side split or pane screen showing it (nothing is started again); off leaves it open showing the exited terminal"),
		flag(SetFocusRailOnExit, true, "when an active terminal or side split exits, detach, move focus to the left rail, and select the next pane"),
		flag(SetFocusRailOnDetach, true, "when detaching from a live terminal (ctrl+a d), move focus back to the left pane rail"),
		flag(SetExtensionsShowCatalog, true, "show uninstalled OFAM catalog tools as available in 4 Extensions"),
		{Name: SetExtensionsGoPrivate, Type: core.ParamString, Default: "ofam.dev", Description: "GOPRIVATE value used when installing OFAM extensions via go install"},
		enum(SetFocusHintsStyle, FocusHintsInline, "how focus jump hints (g f) display labels: inline on screen, overlay picker, or both", FocusHintsInline, FocusHintsOverlay, FocusHintsBoth),
		flag(SetFocusHintsDrilldown, false, "drill into focus hints from outside in (tabs & rails first, then items inside a chosen rail)"),
		enum(SetFocusHintsScope, FocusHintsScopeAll, "what focus jump hints (g f) label: all labels every panel, focus stop, row and field at once; layout labels panels first, then everything inside the picked panel; stops labels focus stops only (rows unlabelled). hints.focusDrilldown=true means layout", FocusHintsScopeAll, FocusHintsScopeLayout, FocusHintsScopeStops),
		flag(SetComposerCompact, true, "use a compact, focused modal size for the prompt composer (false uses the large modal)"),
		flag(SetComposerWrap, true, "soft-wrap long lines inside the prompt composer input"),
		flag(SetArchiveAnimation, true, "animate archived rows with a color-fade dissolve before removing them from lists"),
		{Name: SetArchiveAnimationMs, Type: core.ParamInt, Default: 2500, Description: "duration in milliseconds for the archive dissolve animation"},
		flag(SetTasksShowNoteIndicators, true, "show note-count, unread-agent-note, and attachment indicators on task tree rows"),
		flag(SetTasksInlineNoteThreads, true, "allow expanding note threads inline beneath task rows"),
		flag(SetTasksLockThreadEdits, false, "enforce append-only conversation lock on thread notes and tasks with active note threads"),
		flag(SetProjectWorkspaceInPanes, true, "show the full Project Page workspace with left nav on project headers and P"),
		flag(SetProjectOutlineAsPage, true, "render the Project Page Tasks section as an embedded outline todo page"),
		{Name: SetProjectNavSections, Type: core.ParamString, Default: "", Description: "comma-separated override list of Project Page left-nav sections (blank shows all 15)"},
		flag(SetContextAutoInject, true, "automatically include curated official project context in prompts and agent task dispatch"),
		flag(SetEnterOpensShow, false, "pressing enter on plain lists and tables opens the record's Show page (E always opens Show)"),
		flag(SetTreeHLFolds, true, "use h/l to smart-fold/unfold trees, outlines, and grouped headers (spilling to regions at the edge)"),
		flag(SetHintsModifierActions, true, "allow ctrl (open), Shift (insert into active/main input), and alt (reveal in Finder) modifiers on hint labels"),
		flag(SetProjectsTopNavTab, true, "show permanent 5 Projects tab in the top navigation bar"),
		flag(SetProjectsDynamicTabs, true, "open selected projects as dedicated 6+ tabs in the top navigation bar"),
		flag(SetProjectsChildPaneView, true, "open project panes inline inside a Project Tab's content area"),
		enum(SetSelfHostedFeaturesEnabled, SelfHostedFeaturesAuto, "enable the self-hosted Features page (auto detects local matomeru checkout, on forces visible, off hides)", SelfHostedFeaturesAuto, SelfHostedFeaturesOn, SelfHostedFeaturesOff),
		{Name: SetSelfHostedFeaturesRepoPath, Type: core.ParamString, Default: "", Description: "override path to local matomeru checkout for Features page auto-detection"},
		flag(SetProjectsNavTree, true, "allow expanding Project left-nav sections into interactive inline trees with live right-pane preview"),
		flag(SetOutlineGutter, true, "show a 1-character left gutter column on task outlines for queue, dispatch, and agent status indicators"),
		flag(SetChromeSystemStats, true, "show non-blocking CPU, RAM, and disk stats in the bottom chrome bar"),
		flag(SetShowContent, true, "Show pages render full Markdown body and long-text fields in readable panels"),
		flag(SetProjectsNavSurfaceUnread, true, "surface unread/new items visibly underneath collapsed Project left-nav sections and parents"),
		enum(SetHintsDefaultAction, HintsActionCopy, "default action when activating a lowercase hint label (copy, insert, open, reveal, or pick)", HintsActionCopy, HintsActionInsert, HintsActionOpen, HintsActionReveal, HintsActionPick),
		flag(SetProjectHomeDashboard, true, "show interactive Project Page Home dashboard with decisions, new items, panes, recent prompts, and recent questions"),
		flag(SetPanesCompactTopArea, true, "render a concise, prominent lane progress bar and trim verbose top-area chrome above live panes"),
		flag(SetFilterInPlaceTree, true, "filter task/pane/lane/outline trees in place as a tree instead of swapping 2 Work to a flat table"),
		enum(SetQueryTreeGroupPlacement, tree.GroupPlaceParent, "where a grouped tree draws its group nodes: parent (each parent's children grouped under it) or root (groups at the top, items with their path); query.treeGroupPlacement.<tree id> overrides it for one tree", tree.GroupPlaceParent, tree.GroupPlaceRoot),
		flag(SetAttachmentsEnabled, true, "paste clipboard images/files as @path attachments on ctrl+v in any text input"),
		{Name: SetAttachmentsDir, Type: core.ParamString, Default: "", Description: "directory for pasted attachments (empty = XDG data dir matomeru/attachments)"},
		flag(SetProjectsNavSurfaceContextUnread, false, "surface unread context items underneath the collapsed Context section in the Project left nav"),
		flag(SetProjectsNavUnreadDotOnly, true, "color only the unread dot (●) on unread Project left-nav rows instead of tinting the whole row"),
		flag(SetProjectsNavLaneProgressBar, true, "show a compact 4-character colored progress bar on lane rows in the Project left nav"),
		{Name: SetProjectsNavSectionMaxItems, Type: core.ParamInt, Default: 7, Description: "rows a Project left-nav section shows before it scrolls inside itself (0: unlimited)"},
		flag(SetFilterBarBottomLeft, true, "anchor the active filter input in a fixed bottom-left bar instead of inline in the status breadcrumb"),
		flag(SetProjectContextReview, true, "show new Context items in a review block above the full Project Context table"),
		enum(SetShowLayout, views.ShowLayoutLedger, "Show page layout: borderless single-column ledger outline, narrow stacked, or classic 2-column opt-out", views.ShowLayoutLedger, views.ShowLayoutStacked, views.ShowLayoutClassic),
		flag(SetShowHideEmptyRelations, true, "collapse empty Show page relation sections behind one focusable toggle row"),
		{Name: SetFilesScanDepth, Type: core.ParamInt, Default: defaultFilesDepth, Description: "default directory depth for Git repository auto-scan"},
		enum(SetFilesDefaultSort, string(data.PathSortRecent), "default sort order for Files & Frecency path picker", string(data.PathSortRecent), string(data.PathSortFrequent), string(data.PathSortFrecency), string(data.PathSortName)),
		flag(SetFilesBrowseShowHidden, false, "show dotfiles in the Files page Browse tab (. toggles them for the session)"),
		flag(SetTopChromeRedesign, true, "clean top chrome: unnumbered page tabs, system stats + context/mode separator bar, hints above bottom-left bar"),
		flag(SetHintsNounFirst, true, "sort footer key hints with focused noun/component actions first and shared global actions last"),
		enum(SetDetachFocusTarget, DetachFocusLeft, "where focus moves on terminal detach (ctrl+a d): one component left (TOC), pane rail, or stay", DetachFocusLeft, DetachFocusRail, DetachFocusStay),
		flag(SetNounIndexRichHeader, true, "Index headers show a badge for every active view control (filter, sort, group, columns, preset) and a hint for each of their keys"),
		flag(SetFlagsOnLeft, true, "place unread/star/snooze/archive flag marks on the left edge of tables beside focus"),
		enum(SetColorByRecency, views.RecencyCell, "color records by recency bucket (today/this week/last week/older): cell, row, or off", views.RecencyCell, views.RecencyRow, views.RecencyOff),
		flag(SetStickyTreeBreadcrumbs, true, "pin scrolled-off ancestor breadcrumb lines at the top of deep tree views"),
		flag(SetActionLogEnabled, true, "record executed actions, target, and context in the generic action log"),
		flag(SetPageExportLive, true, "rewrite a page's Markdown file for mtm web as the page changes, once web.open has exported it (off: only when web.open runs)"),
		{Name: SetPageExportDebounceMs, Type: core.ParamInt, Default: 500, Description: "milliseconds a live page export waits after a change before rewriting the file"},
		flag(SetActionLogPage, false, "show the Action Log page (one folded entry per action that ran) as a top tab; off by default so the number keys keep their tabs (g ; opens it either way)"),
		flag(SetActionLogDispatchFields, true, "action log entries also keep the mode, modal, arguments, count, targets, actor, change sets and context chain the dispatch already held (off: key, verb, page, target and outcome only)"),
		flag(SetFeaturesItemization, true, "show itemized schema props and page views and enable suggestions for them in Features"),
		flag(SetFeaturesCaptureDocked, false, "restore the legacy docked bottom Quick Capture outline on the Features page instead of the inline Raw Captured Thoughts note box"),
		flag(SetProjectPortalOnP, true, "pressing P or ctrl+a P opens the item's Project Portal tab (staying live from terminals)"),
		flag(SetPagedNoteComposer, true, "alt+n opens the floating paged Markdown Note Deck composer instead of the single-shot UX note form"),
		flag(SetLivePointerChips, true, "show focusable pointer chips on file, worktree, and context selections"),
		flag(SetCompactTestOutput, true, "summarize Go test events in Run output with one symbol per result"),
		flag(SetZeroFieldQueryDefault, true, "open the unified Zero-Field chip view by default on f / g s / g b (cycle views with ( / ))"),
		flag(SetProjectHomeQueueProgress, true, "show live segmented queue progress bars (queue, lanes, child lanes, AI checklist) on the Project Portal Homepage"),
		flag(SetProjectsHomeStarredGrid, true, "Project Portal Home shows starred items grouped by type in a 3-column grid on top and one height-capped scrolling list card per type below (off: the previous Home dashboard)"),
		{Name: SetProjectsHomeCardMaxHeight, Type: core.ParamInt, Default: defaultHomeCardMaxHeight, Description: "list rows shown in each Project Portal Home type card before it scrolls inside (0 = uncapped)"},
		flag(SetThreadsIMessageStyle, true, "show the Threads Page as a split rail and iMessage-style chat transcript (off: one compact linear thread list)"),
		flag(SetThreadsIndexShow, true, "show Threads as a Google-style snippet index that opens into a full-width chat Show view with an inline bottom composer (off: legacy split rail + transcript)"),
		flag(SetSessionsDeskChecklist, true, "show each session's live AI checklist (Progress bar and Active step columns) on the AI Sessions Control Desk"),
		flag(SetAnswerShowQuestion, true, "the answer modal shows the full question and its details above the answer fields"),
		flag(SetProjectNavPreselectTask, true, "moving over a task in the Project left nav keeps the full Tasks outline open with that task selected (off previews its Show page)"),
		flag(SetProjectNavShowNewItems, true, "the Project left nav auto-expands and lists new (unread) items; off keeps only the unread count badges"),
		flag(SetShowTitleAttachmentChips, true, "Show page headers lift @/path attachments out of a long title onto their own chip line"),
		flag(SetPanesKeepCompletedLaneBars, true, "keep the bars of a pane's finished lanes stacked above its site until dismissed (needs panes.laneProgressBar)"),
		flag(SetFocusHideNonPriority, true, "while today has priority projects (g Z), every project list (Tasks outline, Projects page, Panes rail, cross-project tables, Queue) hides the other projects; the capture bucket and records with no project stay (g * toggles)"),
		flag(SetFocusEnforceLocks, true, "refuse to open a project locked by a Pomodoro, a scheduled focus window or a time-budget cooldown (off: locks are shown but not enforced)"),
		flag(SetFocusChromeCountdown, true, "show a short Pomodoro countdown chip in the chrome while a Pomodoro runs"),
		flag(SetDeclarativePresentations, true, "draw references from each noun's declared presentation forms (chip, inline, row, card, detail; presentations.json) instead of raw kind:id text"),
		flag(SetContextExtractCodeBlocks, true, "extract fenced code blocks and inline code spans as code context items"),
		flag(SetInputReadlinePriority, true, "keep readline keys (ctrl+f/b/d/u/l) for editing and motions in text inputs instead of opening picker modals (use alt+p/alt+i/alt+o)"),
		flag(SetInputFilterScrollMotions, true, "use ctrl+f/b/d/u as page and half-page list motions while typing in filter fields (off: readline editing)"),
		flag(SetSplitResize, true, "allow resizing UI splits interactively with ctrl+w >/< / +/- / ="),
		flag(SetContextBudgetAlert, true, "style a pane's border and its nav rows when it crosses its model's context/prompt budget (agent.budgets); off keeps the budget facts and drops the styling"),
		flag(SetProjectNavCompact, true, "use a less dense Project Portal left nav: hide zero-count badges, cap auto-expanded unread previews, and add group spacing"),
		flag(SetRepoAutoHarvestPanes, true, "automatically register git repositories discovered from pane working directories"),
		flag(SetRichAddToQueue, true, "open the named-queue picker (Add / Add & Start / Add with Preset) when adding a task to the queue (off: instant enqueue to default queue)"),
		flag(SetPaletteRunRow, true, "show a Run row under the command palette's arguments: enter on a field picks or edits it, enter on Run runs the command (off: no Run row; ctrl+s or ctrl+enter runs)"),
		flag(SetRefPickerFromHere, true, "list the focused record, the selection and the focused record's refs first in record pickers, badged \"from here\" (off: one flat list)"),
		enum(SetTOCStyle, views.TOCStyleAuto, "pane Pages TOC style: auto (follows panes.compactTOC), compact (1-line rows), tight (compact bordered cards), or spacious (full bordered cards)", views.TOCStyleAuto, views.TOCStyleCompact, views.TOCStyleTight, views.TOCStyleSpacious),
		flag(SetSearchHighlight, true, "highlight matching spans inline during non-destructive in-page search (\\)"),
		flag(SetOutlineAutoSuggest, true, "suggest existing outline items while typing new items (re-anchors clean-slate top-level items to existing projects)"),
		flag(SetFeaturesOutline, true, "render the Features page content as a unified interactive clean-slate outline across Features, Concepts, Views, Props, and Raw Ideas"),
		flag(SetProjectNavPriorityOrder, true, "order Project Portal left nav as Home, Panes, Tasks, Lanes, Pages, Documents first (off restores legacy section grouping order)"),
		enum(SetProjectNavMode, views.ProjectNavModeSections, "Project Portal left-nav layout: sections (grouped by record type) or by-pane (panes as top-level items with pages, questions, lanes, and context grouped underneath)", views.ProjectNavModeSections, views.ProjectNavModeByPane),
		flag(SetOutlineCleanSlateProjectPicker, true, "start the Outline clean slate (b) from a nested project picker and root it at the picked project (off: instant blank canvas)"),
		flag(SetActionsContextChainPicker, true, "open record actions (;) on a picker of the context chain and each item's direct relations, then drill into the actions of the highlighted one (off: actions of the focused record only)"),
		{Name: SetActionsContextRelationsLimit, Type: core.ParamInt, Default: defaultContextRelationsLimit, Description: "most direct relations listed under each context-chain item in the record actions (;) picker (1 to 50)"},
		flag(SetProjectSectionPickerNested, true, "allow drilling down into section items inside the Project Portal g s picker (off: flat section-only picker)"),
		flag(SetCaptureComposeEnabled, true, "enable global dictation/compose capture modal (g i / alt+c) and persistent capture log"),
		flag(SetPinnedAgentChrome, true, "show active pinned agent indicator chip in the top chrome bar"),
		flag(SetFeaturesDomainNav, true, "show the Domain navigation group (Everything, Indicators, Components, etc.) and related Domain sections in Features"),
		enum(SetYankDefaultFormat, YankFormatRef, "what y y copies by default: canonical record ref (ref) or display title/primary field (title); y opens the picker for any field", YankFormatRef, YankFormatTitle),
		flag(SetPasteContextual, true, "enable contextual paste (p / P / g p) using typed registers (off: plain-text paste only)"),
		flag(SetRemindersTopNavTab, true, "show top-level Reminders tab in the top navigation bar"),
		flag(SetReminderToasts, true, "show top-right Matomeru reminder notifications (temporary 30s toasts and persistent alerts)"),
		flag(SetOutlineRescoping, true, "allow re-scoping outlines onto any subtask root, stepping up one level, and jumping back to root"),
		flag(SetShowLegacyPanesWorkPages, false, "show legacy Panes and Work spaces in the top navigation bar (off hides them from default chrome; still reachable via commands/palette)"),
		flag(SetPageHydrateRefCards, true, "hydrate noun/record reference cards inside ui.page views with live store data (off: render raw fallback cards)"),
		flag(SetBuiltinCustomActions, true, "include built-in parameterized custom action recipes (Google Search, MTM Web Viewer, g U Upgrade Preview) in the Custom Actions picker (g a)"),
		flag(SetFinalViewDimAncestors, true, "dim non-matching ancestor rows kept as hierarchy scaffolding in hide-final and only-final views"),
		flag(SetOpenShowInTab, true, "open full-page Show views in a new closable top-chrome tab (q closes back to previous page; off reuses 2 Work)"),
		flag(SetContextualUndo, true, "scope undo (u) and redo (ctrl+r) to the current screen and region instead of undoing edits from pages you left"),
		enum(SetUndoOnLater, data.UndoOnLaterKeep, "what undo (u, the g - picker, mtm undo --change, data.undo) does with a field a later change also wrote: keep the later value and report it, overwrite it, or refuse the undo", data.UndoOnLaterValues()...),
		flag(SetUndoPickerStaysOpen, true, "keep the undo picker (g -) open after an undo or redo so several changes can be taken back in a row (off: close it after one)"),
		flag(SetScopeModeChrome, true, "show active scope mode and pinned project indicator chip in the top chrome bar"),
		enum(SetScopeModeDefault, data.ScopeModeGlobal, "default scope mode on startup when no explicit scope mode is saved (global, today, or project)", data.ScopeModes...),
		queueAgentChipSetting(),
	}, append(workSettingSpecs(), routeSettingSpecs()...)...)
	// Wave 0 specs come after every earlier group.
	return append(specs,
		flag(SetExtensionCatalogDiagnostics, true, "show rejected extension catalog rows in About"),
		flag(SetWebMDAutoRefresh, true, "automatically refresh registered Markdown web index sources (applies when starting the server)"),
		flag(agentcfg.SetAgentAutoHandoff, agentcfg.DefaultAgentAutoHandoff, "keep each agent pane's handoff document current in the background with a cheap model (off: only pane.handoff.refresh and pane.rotate write it)"),
		core.ParamSpec{Name: agentcfg.SetAgentHandoffHarness, Type: core.ParamString, Default: agentcfg.DefaultAgentHandoffHarness, Description: "harness whose headless command writes pane handoff documents (any harness id of harnesses.json, e.g. claude-fable, claude-sonnet, codex-astra, codex-sol)"},
		core.ParamSpec{Name: agentcfg.SetAgentHandoffEveryTurns, Type: core.ParamInt, Default: agentcfg.DefaultAgentHandoffEveryTurns, Description: "finished agent turns between automatic handoff refreshes (0 turns the turn cadence off)"},
		flag(agentcfg.SetAgentHandoffOnBudgetWarn, agentcfg.DefaultAgentHandoffOnBudgetWarn, "refresh a pane's handoff document when it crosses its context budget warning"),
		flag(SetExtensionsMountOnStart, true, "mount healthy extension catalogs in the background at startup (off: only R on Extensions and installs mount them)"),
	)
}

// DefaultSettings are the settings and their defaults: the declared ones of
// SettingSpecs and the few read only from settings.json.
func DefaultSettings() map[string]any {
	out := map[string]any{
		"startSpace":   SpaceProjects,
		"snoozeHours":  24,
		"showArchived": false,
		"mouse":        true,
		"maxFPS":       otea.DefaultMaxFPS,
		// Directories searched for extensions before PATH.
		"extensionDirs": []any{},
	}
	for _, sp := range SettingSpecs() {
		out[sp.Name] = sp.Default
	}
	maps.Copy(out, paneAlertDefaultSettings())
	return out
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

// theme builds the theme the settings ask for: the named preset, the
// density, border style and card border style the user set over it,
// Matomeru's own tokens (theme_tokens.json), then the user's themes.json.
func (a *App) theme() ui.Theme {
	theme := ui.DefaultDarkTheme()
	name := a.cfg.Settings.String(SetTheme, defaultThemeName)
	for _, t := range ui.ThemePresets() {
		if t.Name == name {
			theme = t
		}
	}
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
	theme = withWorkMarkTheme(theme)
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
	return theme
}

// applySettings makes the settings take effect on what is already open: the
// theme of the shell and the view built from them.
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
	a.nav.recCacheKeys = map[string]string{}
	a.panes.railCacheKey = ""
	a.viewMemo.tabsKey = ""
	if a.features != nil {
		a.features.invalidateDetection()
	}
	a.viewMemo.gen++
}

// writeConfig writes one of the user's configuration files. Without a
// configuration directory (the smoke run, the tutorial) nothing is written
// and it reports false.
func (a *App) writeConfig(name string, v any) (bool, error) {
	dir := a.opts.ConfigDir
	if dir == "" {
		return false, nil
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return false, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false, err
	}
	return true, os.WriteFile(filepath.Join(dir, name), append(b, '\n'), 0o600)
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
	fm.Wrap = a.wrapInputs()
	fm.SubmitLabel = "change · applied and saved as you go"
	m := modal.NewFormModal(fm, modal.FormOptions{
		ID:            "settings",
		Scope:         "settings",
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
	return core.Next(a.pushModal(s, m))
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
	if name == SetFormReactiveFields {
		showAll := !a.cfg.Settings.Bool(SetFormReactiveFields, true)
		fm.ShowAllFields = showAll
		if rf := a.activeRecordForm(); rf != nil {
			rf.Model().ShowAllFields = showAll
		}
		if lf := a.activeLaunchForm(); lf != nil {
			lf.Model().ShowAllFields = showAll
		}
		if ff := a.activeForm(fdSearchModalID); ff != nil {
			ff.Model().ShowAllFields = showAll
		}
	}
	if name == SetWrapInputs {
		wrap := a.wrapInputs()
		fm.Wrap = wrap
		if rf := a.activeRecordForm(); rf != nil {
			rf.Model().Wrap = wrap
		}
		if lf := a.activeLaunchForm(); lf != nil {
			lf.Model().Wrap = wrap
		}
		if af := a.activeAnswerForm(); af != nil {
			af.Model().Wrap = wrap
		}
		if ff := a.activeForm(fdSearchModalID); ff != nil {
			ff.Model().Wrap = wrap
		}
		if uf := a.activeForm(uxNoteModalID); uf != nil {
			uf.Model().Wrap = wrap
		}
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
