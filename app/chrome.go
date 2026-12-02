package app

import (
	"slices"
	"strings"

	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/layout"
	"ofam.dev/ochazuke/ui"
)

const CmdProjectSectionPick = "project.section.pick"

// chromeSeparatorNode builds the 1-line chrome separator placed between the
// top page tabs and page content when ui.topChromeRedesign is enabled:
// system stats (CPU/RAM/disk) on the left, context chain + MODE badge on the
// right, connected by a subtle horizontal hairline.
func (a *App) chromeSeparatorNode(s core.State, chain []core.ContextFrame, w int) ui.ViewNode {
	right := strings.TrimSpace(a.chromeContextAndMode(s, chain))
	maxLeft := max(w/2, 24)
	if w > 0 {
		maxLeft = max(w-visibleWidth(right)-6, 24)
	}
	left, statSegs := a.chromeStatsWithSegments(maxLeft)
	var text string
	switch {
	case left != "" && right != "" && w > 0:
		lw, rw := visibleWidth(left), visibleWidth(right)
		rem := w - lw - rw - 4
		if rem >= 3 {
			text = " " + left + " " + strings.Repeat("─", rem) + " " + right + " "
		} else {
			text = MergeChromeStatusLine(" "+left, right, w)
		}
	case right != "" && w > 0:
		rw := visibleWidth(right)
		rem := w - rw - 3
		if rem >= 3 {
			text = " " + strings.Repeat("─", rem) + " " + right + " "
		} else {
			text = " " + right
		}
	case left != "" && w > 0:
		lw := visibleWidth(left)
		rem := w - lw - 3
		if rem >= 3 {
			text = " " + left + " " + strings.Repeat("─", rem) + " "
		} else {
			text = " " + left
		}
	default:
		text = " " + strings.TrimSpace(left+" "+right)
	}
	if w > 0 {
		text = clip(text, w)
	}
	spans := buildChromeSepSpans(text, right, statSegs)
	sep := ui.ViewNode{
		ID:    "chrome.sep",
		Kind:  ui.KindText,
		Box:   layout.Constraints{Flex: 1, FixedH: 1},
		Props: map[string]any{"text": text, "spans": spans},
	}
	anchor := ui.ViewNode{
		ID:    reminderTopRightAnchorID,
		Kind:  ui.KindText,
		Box:   layout.Constraints{FixedW: 1, FixedH: 1},
		Props: map[string]any{"text": " "},
	}
	return ui.ViewNode{
		ID:       "chrome.sep.row",
		Kind:     ui.KindHStack,
		Box:      layout.Constraints{FixedH: 1},
		Children: []ui.ViewNode{sep, anchor},
	}
}

// chromeStats is the chrome's live strip: the active pinned agent chip, the
// Pomodoro countdown chip, and the system stats, as far as they fit in maxWidth.
func (a *App) chromeStats(maxWidth int) string {
	text, _ := a.chromeStatsWithSegments(maxWidth)
	return text
}

func (a *App) chromeStatsWithSegments(maxWidth int) (string, []chromeSysStatsSegment) {
	chip := a.chromeChips()
	if !a.chromeSystemStatsEnabled() || a.rt == nil || a.rt.live.sysStats == nil {
		return chip, nil
	}
	if chip == "" {
		segs := FormatChromeSysStatsSegments(a.rt.live.sysStats.Snapshot(), maxWidth)
		return joinSysStatsSegments(segs), segs
	}
	segs := FormatChromeSysStatsSegments(a.rt.live.sysStats.Snapshot(), maxWidth-visibleWidth(chip)-3)
	if stats := joinSysStatsSegments(segs); stats != "" {
		return chip + " · " + stats, segs
	}
	return chip, nil
}

func (a *App) chromeChips() string {
	var parts []string
	if scope := a.scopeModeChromeChip(); scope != "" {
		parts = append(parts, scope)
	}
	if pinned := a.pinnedAgentChromeChip(); pinned != "" {
		parts = append(parts, pinned)
	}
	if narrowed := a.focusProjectsChromeChip(); narrowed != "" {
		parts = append(parts, narrowed)
	}
	if focus := a.focusChromeChip(); focus != "" {
		parts = append(parts, focus)
	}
	return strings.Join(parts, " · ")
}

func (a *App) chromeContextAndMode(s core.State, chain []core.ContextFrame) string {
	scopes := make([]string, 0, len(chain))
	for _, f := range chain {
		if strings.HasPrefix(f.Scope, "trait.") {
			continue
		}
		scopes = append(scopes, f.Scope)
	}
	slices.Reverse(scopes)
	mode := strings.ToUpper(a.Engine.Mode(s))
	if l := s.Input.Layer; l != nil {
		mode += " · " + l.Name
	}
	out := strings.Join(scopes, " › ") + "  [" + mode + "]"
	if p := s.Input.Prefix; len(p) > 0 {
		out += " · " + strings.Join(p, " ") + "…"
	}
	return out
}

// bottomStatusLine builds the compact bottom-left status / kept-filter bar
// under the redesigned chrome (mode/context/stats live in the top separator).
func (a *App) bottomStatusLine(s core.State, root ui.ViewNode, w int) string {
	var parts []string
	typing := a.Engine.Mode(s) == ModeFilter
	if !typing || !a.filterBarBottomLeftEnabled() {
		if f, spec, _ := a.activeFilterTarget(s, &root); f != nil && (f.IsFiltered() || typing) {
			prefix := activeFilterPrefix(f, spec)
			q := f.FilterQuery()
			shownQuery := q
			if typing {
				a.nav.filterLine.Sync(q)
				rs := []rune(q)
				ci := min(max(a.nav.filterLine.Cursor, 0), len(rs))
				shownQuery = string(rs[:ci]) + "█" + string(rs[ci:])
			}
			parts = append(parts, prefix+"/"+shownQuery+" ("+string(f.FilterMode())+")")
		}
	}
	if a.Engine.Mode(s) != ModeSearch {
		if sb := a.pageSearchStatusBadge(); sb != "" {
			parts = append(parts, sb)
		}
	}
	if a.status != "" {
		parts = append(parts, a.status)
	}
	if len(parts) == 0 {
		if f, _, _ := a.activeFilterTarget(s, &root); f != nil {
			return " : command · / filter · ? help"
		}
		return " : command · ? help"
	}
	return clip(" "+strings.Join(parts, " · "), w)
}

func isSpaceScope(scope string) bool {
	switch scope {
	case SpacePanes, SpaceWork, SpaceRuns, SpaceExtensions, SpaceProjects, SpaceFeatures, views.ScopeProjectTab:
		return true
	}
	return false
}

// hintScopeRank ranks a binding's scope so actions unique to the focused noun
// or component come FIRST (0..99), enclosing space actions come SECOND (100..159),
// shared reusable trait actions come THIRD (160..199), and global ("", "app")
// actions come LAST (200+).
func hintScopeRank(scope string, chain []core.ContextFrame) int {
	if scope == "" || scope == "app" {
		return 200
	}
	if strings.HasPrefix(scope, "trait.") {
		for i, f := range chain {
			if f.Scope == scope {
				return 160 + i
			}
		}
		return 190
	}
	for i, f := range chain {
		if f.Scope == scope {
			if isSpaceScope(scope) {
				return 100 + i
			}
			return i
		}
	}
	if isSpaceScope(scope) {
		return 150
	}
	return 50
}
