package app

import (
	"ofam.dev/matomeru/data"
	agentcfg "ofam.dev/matomeru/internal/config"
)

// Setting keys and values used by the Work views, marks and refiner.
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
	SetWorkTaskLaneStrip      = "work.taskLaneStrip"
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

// workTaskLaneStripEnabled reports whether task rows draw their lane strip.
func (a *App) workTaskLaneStripEnabled() bool { return a.workFlag(SetWorkTaskLaneStrip, true) }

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
