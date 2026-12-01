package app

import (
	"strings"

	"ofam.dev/matomeru/data"
	agentcfg "ofam.dev/matomeru/internal/config"
	"ofam.dev/ochazuke/core"
)

// The Work Unification settings, declared once: the keys, their defaults and
// the accessors the unified Work views, marks and the refiner read. Every
// one is an opt-out; nothing here branches on a noun.
const (
	SetUnifiedWorkNav         = "ui.unifiedWorkNav"
	SetWorkDefaultGrouping    = "work.defaultGrouping"
	SetWorkShowExtrasInline   = "work.showExtrasInline"
	SetWorkQueueInherited     = "work.queueInheritedBadge"
	SetWorkUnreviewedDoneDot  = "work.unreviewedDoneDot"
	SetWorkHideFinalStatuses  = "work.hideFinalStatuses"
	SetWorkMarkGutter         = "work.markGutter"
	SetWorkMarkBadge          = "work.markBadge"
	SetWorkMarkGutterDedupe   = "work.markGutterDedupe"
	SetWorkNeedsMeStrip       = "work.needsMeStrip"
	SetWorkTaskIdeas          = "work.taskIdeas"
	SetWorkIdeasShowPromoted  = "work.ideasShowPromoted"
	SetWorkNavLanes           = "work.navLanes"
	SetWorkShowExtraViews     = "work.showExtraViews"
	SetRefinerAutoAccept      = agentcfg.RefinerAutoAcceptKey
	SetRefinerAgentProfile    = agentcfg.RefinerAgentProfileKey
	SetRefinerPromptSegment   = agentcfg.RefinerPromptSegmentKey
	SetRefinerFoldOriginals   = agentcfg.RefinerFoldOriginalsKey
	SetLineageJoinPlacement   = agentcfg.LineageJoinPlacementKey
	SetLineagePlaceAtSource   = agentcfg.LineagePlaceAtSourceKey
	SetLineageRelateAuthor    = agentcfg.LineageRelateAuthorPaneKey
	WorkGroupingDomainFeature = "domain_feature"
	WorkGroupingProjectTree   = "project_tree"
	WorkGroupingQueue         = "queue"
	defaultRefinerProfile     = agentcfg.DefaultRefinerAgentProfile
)

// WorkGroupings lists the groupings the unified Work outline offers, default
// first.
var WorkGroupings = []string{WorkGroupingDomainFeature, WorkGroupingProjectTree, WorkGroupingQueue}

// workSettingSpecs returns the Work Unification settings in display order.
func workSettingSpecs() []core.ParamSpec {
	flag := func(name string, def bool, desc string) core.ParamSpec {
		return core.ParamSpec{Name: name, Type: core.ParamBool, Default: def, Description: desc}
	}
	text := func(name, def, desc string) core.ParamSpec {
		return core.ParamSpec{Name: name, Type: core.ParamString, Default: def, Description: desc}
	}
	return []core.ParamSpec{
		flag(SetUnifiedWorkNav, true, "show one Work entry in the Project Portal nav (off restores the separate Tasks, Lanes, Queues and Threads entries)"),
		{Name: SetWorkDefaultGrouping, Type: core.ParamString, Enum: WorkGroupings, Default: WorkGroupingDomainFeature, Description: "how the unified Work outline groups items when it opens (domain_feature, project_tree, or queue)"},
		flag(SetWorkShowExtrasInline, true, "show a work item's lanes, panes and notes inline beneath it in the Work outline"),
		flag(SetWorkQueueInherited, true, "show the queue an item inherits from its parent as a badge beside the item"),
		flag(SetWorkUnreviewedDoneDot, true, "mark finished work the owner has not reviewed yet with a ◦ badge"),
		flag(SetWorkHideFinalStatuses, false, "hide done and cancelled work items from the Work outline by default"),
		flag(SetWorkNeedsMeStrip, true, "show the what-needs-me strip on Work and Ideas"),
		flag(SetWorkTaskIdeas, true, "include task ideas alongside concept ideas on Ideas"),
		flag(SetWorkIdeasShowPromoted, false, "show retained task ideas that have already been promoted"),
		flag(SetWorkNavLanes, true, "keep the Lanes entry and its lane rows (unread dots, progress, mark-read, previews) in the Project Portal nav beside the unified Work entry"),
		flag(SetWorkShowExtraViews, true, "show the Lanes and Threads views in the Work tab strip and the alt+v cycle (off keeps them reachable by alt+4, alt+5 and work.view.set only)"),
		{Name: SetWorkDefaultCaptureReadiness, Type: core.ParamString, Enum: WorkCaptureReadiness, Default: data.ReadinessRaw, Description: "default readiness stamped on newly captured tasks (raw or refined); legacy empty tasks continue reading as refined"},
		flag(SetWorkMarkGutter, true, "draw the Work gutter: fixed one-character columns (attention, refinement, pipeline, flags, subtasks) at the left of every outline row"),
		text(SetWorkGutterColumns, strings.Join(data.WorkGutterColumnNames(), ","), "the Work gutter's columns, left to right, comma-separated (attention, refinement, pipeline, flags, subtasks); a column left out is not drawn"),
		flag(SetWorkMarkBadge, true, "show the work mark as a readable word (raw, idea, proposal, queued, sent, running, needs you, ready) beside each outline row"),
		flag(SetWorkMarkGutterDedupe, true, "leave the pipeline gutter cell blank when the row's status icon is already the same glyph (a done row's ✓), so a row never shows the same symbol twice; the attention column is never blanked"),
		flag(SetRefinerAutoAccept, agentcfg.DefaultRefinerAutoAccept, "accept the refiner's proposed items at once instead of waiting for the owner"),
		flag(agentcfg.RefinerPreviewPromptKey, agentcfg.DefaultRefinerPreviewPrompt, "preview and edit the refiner prompt before sending it"),
		text(SetRefinerAgentProfile, defaultRefinerProfile, "agent profile (an id in agent_profiles.json) that refines raw items"),
		text(SetRefinerPromptSegment, agentcfg.DefaultRefinerPromptSegment, "prompt segment id the refiner uses (empty uses the profile's own prompt)"),
		flag(SetRefinerFoldOriginals, agentcfg.DefaultRefinerFoldOriginals, "archive raw originals once their rewrite, split or join is accepted (refiner approve, or task.rewrite/split/join)"),
		flag(SetLineagePlaceAtSource, agentcfg.DefaultLineagePlaceAtSource, "put rewritten, split, joined and refined tasks directly before their source in the outline (off puts them at the end)"),
		{Name: SetLineageJoinPlacement, Type: core.ParamString, Enum: agentcfg.LineageJoinPlacements, Default: agentcfg.DefaultLineageJoinPlacement, Description: "where a joined task goes: first (the place of the source that comes first in the outline) or shared (parent and project only when every source shares them)"},
		flag(SetLineageRelateAuthor, agentcfg.DefaultLineageRelateAuthor, "relate the pane that rewrote, split, joined or refined a task to the new task"),
	}
}

// workFlag reads a Work Unification bool, falling back to def when no
// settings are loaded.
func (a *App) workFlag(name string, def bool) bool {
	if a == nil || a.cfg == nil || a.cfg.Settings == nil {
		return def
	}
	return a.cfg.Settings.Bool(name, def)
}

func (a *App) workText(name, def string) string {
	if a == nil || a.cfg == nil || a.cfg.Settings == nil {
		return def
	}
	return a.cfg.Settings.String(name, def)
}

func (a *App) unifiedWorkNavEnabled() bool { return a.workFlag(SetUnifiedWorkNav, true) }

func (a *App) workNavLanes() bool { return a.workFlag(SetWorkNavLanes, true) }

func (a *App) workShowExtraViews() bool { return a.workFlag(SetWorkShowExtraViews, true) }

func (a *App) workShowExtrasInline() bool { return a.workFlag(SetWorkShowExtrasInline, true) }

func (a *App) workQueueInheritedBadge() bool { return a.workFlag(SetWorkQueueInherited, true) }

func (a *App) workUnreviewedDoneDot() bool { return a.workFlag(SetWorkUnreviewedDoneDot, true) }

func (a *App) workHideFinalStatuses() bool { return a.workFlag(SetWorkHideFinalStatuses, false) }

func (a *App) workMarkGutterEnabled() bool { return a.workFlag(SetWorkMarkGutter, true) }

func (a *App) workMarkBadgeEnabled() bool { return a.workFlag(SetWorkMarkBadge, true) }

func (a *App) workMarkGutterDedupe() bool { return a.workFlag(SetWorkMarkGutterDedupe, true) }

func (a *App) refinerAutoAccept() bool { return a.workFlag(SetRefinerAutoAccept, false) }

func (a *App) refinerFoldOriginals() bool { return a.workFlag(SetRefinerFoldOriginals, true) }

// lineageOptions is the lineage writes' options from the settings; pane is
// the authoring pane ("" for none).
func (a *App) lineageOptions(pane string) data.LineageOptions {
	return agentcfg.NewLineageSettings(a.workText, a.workFlag).Options(a.refinerFoldOriginals(), pane)
}

// workDefaultGrouping is the configured grouping, or the default when the
// stored value is not one of WorkGroupings.
func (a *App) workDefaultGrouping() string {
	g := a.workText(SetWorkDefaultGrouping, WorkGroupingDomainFeature)
	for _, known := range WorkGroupings {
		if g == known {
			return g
		}
	}
	return WorkGroupingDomainFeature
}

// refinerAgentProfile is the agent profile id the refiner runs as.
func (a *App) refinerAgentProfile() string {
	if p := a.workText(SetRefinerAgentProfile, defaultRefinerProfile); p != "" {
		return p
	}
	return defaultRefinerProfile
}

// refinerPromptSegment is the prompt segment id the refiner uses; empty means
// the profile's own prompt.
func (a *App) refinerPromptSegment() string { return a.workText(SetRefinerPromptSegment, "") }
