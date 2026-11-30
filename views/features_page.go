package views

import (
	"fmt"
	"maps"
	"path/filepath"
	"strings"

	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/layout"
	"ofam.dev/ochazuke/traits"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/tree"
)

// Scopes and node ID prefixes used by the self-hosted Features page.
const (
	ScopeFeaturesPage    = "features.page"
	ScopeFeaturesNav     = "features.nav"
	ScopeFeaturesContent = "features.content"
	ScopeFeaturesCapture = "features.capture"

	// FeaturesNavTreeID is the left rail's tree widget; its filter trait is
	// registered under the same id.
	FeaturesNavTreeID      = "features.nav.tree"
	FeaturesNavFilterID    = FeaturesNavTreeID
	FeaturesNavPrefix      = "features.nav."
	FeaturesGroupPrefix    = "features.nav.group."
	FeaturesThoughtInputID = "features.thoughts.input"
)

// FeaturesNavItem describes one selectable entry in the Features left rail.
type FeaturesNavItem struct {
	Key     string
	Section string
	Label   string
	Icon    string
	Badge   string
	Tone    string
	Count   int
	// Status is the noun's catalog status: "" (live), "existing" or "planned".
	Status  string
	Planned bool
	Active  bool
}

// FeaturesNavGroup describes one collapsible section of the Features left rail.
type FeaturesNavGroup struct {
	Key       string
	Title     string
	Collapsed bool
	Items     []FeaturesNavItem
}

// FeaturesVerbRow describes one implemented or planned domain verb for a noun.
type FeaturesVerbRow struct {
	ID          string
	Description string
	Keys        string // e.g. "p" or "(unbound)"
	Category    string // e.g. "execution", "lifecycle", "handoff"
	CLI         string
	MCP         string
	Implemented bool
}

// FeaturesLinkedItem describes a focusable linked record.
type FeaturesLinkedItem struct {
	ID       string
	Title    string
	Subtitle string
	Status   string
	Tone     string
	Ref      *core.Ref
	Badges   []ui.Badge
}

// FeaturesNoteBoxSpec configures the inline multiline note box rendered inside
// the Raw Captured Thoughts section on the Features page.
type FeaturesNoteBoxSpec struct {
	Enabled     bool
	Editing     bool
	Value       string
	Cursor      int
	Placeholder string
	Wrap        bool
	TargetLabel string
}

// FeaturesDetailSpec is the pure data contract for the right-hand detail panel.
type FeaturesDetailSpec struct {
	Kind               string
	Key                string
	Title              string
	Subtitle           string
	Summary            string
	Badges             []ui.Badge
	Highlights         []string             // high-level features / capabilities
	AcceptanceCriteria []string             // for Organized Feature Groups
	TargetTags         []string             // target pages/nouns for Organized Groups
	ImplementedVerbs   []FeaturesVerbRow    // for By Noun (live registered domain verbs)
	PlannedVerbs       []FeaturesVerbRow    // for By Noun (planned/gap verbs)
	LinkedGroups       []FeaturesLinkedItem // organized groups for Page/Noun
	LinkedLanes        []FeaturesLinkedItem // planned/running/done lanes
	RawThoughts        []FeaturesLinkedItem // raw captured thoughts (provenance or mentions)
	NoteBox            FeaturesNoteBoxSpec  // inline raw-note capture input
	Props              []FeaturesPropRow
	ItemizedNouns      []FeaturesItemizedNoun
	Views              []FeaturesViewRow
	DomainGroups       []DomainGroup
	Concepts           []FeaturesLinkedItem
	CanSuggestProp     bool
	CanSuggestView     bool
	OutlineNode        ui.ViewNode // unified interactive outline tree (features.outline.tree)
}

// FeaturesPageSpec is the pure data contract for FeaturesPageView.
type FeaturesPageSpec struct {
	RepoPath  string
	ActiveKey string
	NavRatio  float64 // default 0.20 if <= 0
	NavGroups []FeaturesNavGroup
	// NavTree is the live left-rail tree model (selection, folds, filter). When
	// nil the view builds one from NavGroups.
	NavTree         *tree.Model
	Detail          FeaturesDetailSpec
	CaptureNode     ui.ViewNode // embedded clean-slate outline widget (features.capture.tree)
	ShowCapture     bool
	CaptureExpanded bool
	Facts           map[string]any
}

// FeaturesPageView renders the self-hosted Features page: a 20/80 horizontal split
// with grouped collapsible navigation on the left and a scrollable detail panel plus
// optional docked/expanded clean-slate capture outline on the right.
func FeaturesPageView(spec FeaturesPageSpec) ui.ViewNode {
	activeKey := strings.TrimSpace(spec.ActiveKey)
	if activeKey == "" {
		activeKey = strings.TrimSpace(spec.Detail.Key)
	}
	hasCapture := spec.ShowCapture && spec.CaptureNode.ID != ""
	captureExpanded := hasCapture && spec.CaptureExpanded
	planned := activeNavItemPlanned(spec.NavGroups, activeKey)

	navRatio := spec.NavRatio
	if navRatio <= 0 || navRatio >= 0.8 {
		navRatio = 0.20
	}

	navPanel := featuresNavPanel(spec, activeKey)
	rightPane := featuresRightPane(spec, activeKey, hasCapture, captureExpanded)

	split := ui.ViewNode{
		ID:       "features.split",
		Kind:     ui.KindSplit,
		Ratio:    navRatio,
		Gap:      1,
		Box:      layout.Constraints{Flex: 1},
		Children: []ui.ViewNode{navPanel, rightPane},
	}

	facts := map[string]any{
		"activeItem":       activeKey,
		"section":          spec.Detail.Kind,
		"planned":          planned,
		"verbCount":        len(spec.Detail.ImplementedVerbs),
		"plannedVerbCount": len(spec.Detail.PlannedVerbs),
		"hasCapture":       hasCapture,
		"captureExpanded":  captureExpanded,
	}
	if spec.Facts != nil {
		maps.Copy(facts, spec.Facts)
	}

	return ui.ViewNode{
		ID:       "features.page",
		Kind:     ui.KindVStack,
		Scope:    ScopeFeaturesPage,
		Box:      layout.Constraints{Flex: 1},
		Facts:    facts,
		Children: []ui.ViewNode{split},
	}
}

func activeNavItemPlanned(groups []FeaturesNavGroup, activeKey string) bool {
	for _, g := range groups {
		for _, item := range g.Items {
			if item.Active || (activeKey != "" && item.Key == activeKey) {
				return item.Planned
			}
		}
	}
	return false
}

// ConfigureFeaturesNavTree applies the Features left-rail tree layout: compact
// rows, an active-item gutter marker, and the group count shown as row meta.
func ConfigureFeaturesNavTree(tm *tree.Model) {
	tm.GapTopLevel, tm.ShowFoldCount, tm.ShowGutter = false, false, true
}

// FeaturesNavTreeNodes projects the grouped Features nav into tree nodes: one
// collapsible root per group and one leaf per item. Facts carry the guard data
// bindings read; SearchText carries the field-qualified filter text.
func FeaturesNavTreeNodes(groups []FeaturesNavGroup, activeKey string) []tree.Node {
	nodes := make([]tree.Node, 0, len(groups))
	for _, g := range groups {
		title := strings.TrimSpace(g.Title)
		if title == "" {
			title = g.Key
		}
		children := make([]tree.Node, 0, len(g.Items))
		for _, item := range g.Items {
			children = append(children, featuresNavItemNode(title, item, activeKey))
		}
		nodes = append(nodes, tree.Node{
			ID:         FeaturesGroupPrefix + g.Key,
			Label:      title,
			Scope:      ScopeFeaturesNav,
			Tone:       "muted",
			Meta:       []ui.TreeMeta{{Text: fmt.Sprintf("(%d)", len(g.Items)), Tone: "muted"}},
			SearchText: traits.FormatFilterableText("group", title),
			Facts: map[string]any{
				"navGroup": g.Key,
				"count":    len(g.Items),
			},
			Children: children,
		})
	}
	return nodes
}

func featuresNavItemNode(groupTitle string, item FeaturesNavItem, activeKey string) tree.Node {
	isActive := item.Active || (activeKey != "" && item.Key == activeKey)
	icon := strings.TrimSpace(item.Icon)
	if icon == "" {
		icon = "·"
	}
	badge := strings.TrimSpace(item.Badge)
	if badge == "" {
		if item.Planned {
			badge = "planned"
		} else if item.Count > 0 {
			badge = fmt.Sprintf("%d", item.Count)
		}
	}
	tone := strings.TrimSpace(item.Tone)
	if tone == "" {
		if isActive {
			tone = "accent"
		} else if item.Planned {
			tone = "warning"
		}
	}
	nd := tree.Node{
		ID:         FeaturesNavPrefix + item.Key,
		Label:      item.Label,
		Scope:      ScopeFeaturesNav,
		Tone:       tone,
		Icon:       icon,
		Badge:      badge,
		SearchText: traits.FormatFilterableText("group", groupTitle, "section", item.Section, "label", item.Label, "key", item.Key, "badge", item.Badge),
		Facts: map[string]any{
			"navItem":    item.Key,
			"section":    item.Section,
			"planned":    item.Planned,
			"existing":   item.Status == "existing",
			"nounStatus": item.Status,
			"active":     isActive,
			"count":      item.Count,
		},
	}
	if isActive {
		nd.Gutter, nd.GutterTone = "▸", "accent"
	}
	return nd
}

// NewFeaturesNavTree builds a Features nav tree model from pure spec data:
// collapsed groups folded and the active item selected.
func NewFeaturesNavTree(groups []FeaturesNavGroup, activeKey string) *tree.Model {
	tm := tree.New(FeaturesNavTreeNodes(groups, activeKey))
	ConfigureFeaturesNavTree(tm)
	for _, g := range groups {
		if g.Collapsed {
			if tm.Folded == nil {
				tm.Folded = map[string]bool{}
			}
			tm.Folded[FeaturesGroupPrefix+g.Key] = true
		}
	}
	if activeKey != "" {
		tm.Select(FeaturesNavPrefix + activeKey)
	}
	return tm
}

// featuresNavPanel renders the left rail as one tree widget inside a panel.
// Filtering, folding, selection and scrolling all belong to the tree's traits.
func featuresNavPanel(spec FeaturesPageSpec, activeKey string) ui.ViewNode {
	tm := spec.NavTree
	if tm == nil {
		tm = NewFeaturesNavTree(spec.NavGroups, activeKey)
	}
	var navBadges []ui.Badge
	var children []ui.ViewNode

	if repo := strings.TrimSpace(spec.RepoPath); repo != "" {
		base := filepath.Base(repo)
		if base != "" && base != "." && base != string(filepath.Separator) {
			navBadges = append(navBadges, ui.Badge{Text: base, Tone: "muted"})
		}
		children = append(children, ui.ViewNode{
			ID:    "features.nav.repo",
			Kind:  ui.KindText,
			Tone:  "muted",
			Box:   layout.Constraints{FixedH: 1},
			Props: map[string]any{"text": " " + repo},
		})
	}
	if tm.IsFiltered() {
		navBadges = append(navBadges, ui.Badge{Text: "/" + tm.FilterQuery(), Tone: "accent"})
	}

	totalItems := 0
	for _, g := range tm.Nodes {
		totalItems += len(g.Children)
	}

	treeNode := tm.View(FeaturesNavTreeID)
	treeNode.Scope = ScopeFeaturesNav
	treeNode.Box = layout.Constraints{Flex: 1}
	treeNode.Props["scrollKey"] = spec.RepoPath
	treeNode.Facts["hasFilter"] = tm.IsFiltered()
	children = append(children, treeNode)

	if treeNode.Facts["rowCount"] == 0 {
		emptyMsg := " No feature sections"
		if tm.IsFiltered() {
			emptyMsg = " No matching features"
		}
		children = append(children, ui.ViewNode{
			ID:    "features.nav.empty",
			Kind:  ui.KindText,
			Tone:  "muted",
			Box:   layout.Constraints{FixedH: 1},
			Props: map[string]any{"text": emptyMsg},
		})
	}

	return ui.ViewNode{
		ID:     "features.nav",
		Kind:   ui.KindPanel,
		Scope:  ScopeFeaturesNav,
		Filter: &ui.FilterSpec{ID: FeaturesNavFilterID, Prefix: "features "},
		Title:  "Features",
		Badges: navBadges,
		Border: true,
		Box:    layout.Constraints{Flex: 1},
		Facts: map[string]any{
			"activeItem": activeKey,
			"groupCount": len(tm.Nodes),
			"navCount":   totalItems,
			"hasFilter":  tm.IsFiltered(),
		},
		Children: children,
	}
}

func featuresRightPane(spec FeaturesPageSpec, activeKey string, hasCapture, captureExpanded bool) ui.ViewNode {
	children := make([]ui.ViewNode, 0, 2)
	children = append(children, featuresContentPanel(spec.Detail, activeKey, captureExpanded))
	if hasCapture {
		children = append(children, featuresCapturePanel(spec.CaptureNode, captureExpanded))
	}
	return ui.ViewNode{
		ID:       "features.right",
		Kind:     ui.KindVStack,
		Gap:      1,
		Box:      layout.Constraints{Flex: 1},
		Children: children,
	}
}

func featuresContentPanel(detail FeaturesDetailSpec, activeKey string, compact bool) ui.ViewNode {
	title := strings.TrimSpace(detail.Title)
	if title == "" {
		title = "Features"
	}

	facts := map[string]any{
		"activeItem":             activeKey,
		"section":                detail.Kind,
		"verbCount":              len(detail.ImplementedVerbs),
		"plannedVerbCount":       len(detail.PlannedVerbs),
		"featuresCanSuggestProp": detail.CanSuggestProp,
		"featuresCanSuggestView": detail.CanSuggestView,
	}

	if compact {
		return ui.ViewNode{
			ID:     "features.content",
			Kind:   ui.KindPanel,
			Scope:  ScopeFeaturesContent,
			Title:  title,
			Badges: detail.Badges,
			Border: true,
			Box:    layout.Constraints{FixedH: 4},
			Facts:  facts,
			Children: []ui.ViewNode{
				featuresHeaderCard(detail),
			},
		}
	}

	if detail.OutlineNode.ID != "" {
		facts["featuresOutline"] = true
		hdr := featuresHeaderCard(detail)
		hdr.Focusable = true
		hdr.Box = layout.Constraints{FixedH: featuresHeaderCardHeight(detail)}
		outline := detail.OutlineNode
		outline.Box = layout.Constraints{Flex: 1}
		return ui.ViewNode{
			ID:     "features.content",
			Kind:   ui.KindPanel,
			Scope:  ScopeFeaturesContent,
			Title:  title,
			Badges: detail.Badges,
			Border: true,
			Box:    layout.Constraints{Flex: 1},
			Facts:  facts,
			Children: []ui.ViewNode{{
				ID:       "features.content.outline.stack",
				Kind:     ui.KindVStack,
				Box:      layout.Constraints{Flex: 1},
				Children: []ui.ViewNode{hdr, outline},
			}},
		}
	}

	sections := []ui.ViewNode{featuresHeaderCard(detail)}

	if detail.Kind == "noun" {
		sections = append(sections,
			featuresImplementedVerbsSection(detail.ImplementedVerbs),
			featuresPlannedVerbsSection(detail.PlannedVerbs),
		)
	}
	if len(detail.Highlights) > 0 {
		sections = append(sections, featuresHighlightsSection(detail.Highlights))
	}
	if len(detail.AcceptanceCriteria) > 0 {
		sections = append(sections, featuresCriteriaSection(detail.AcceptanceCriteria))
	}
	if len(detail.LinkedGroups) > 0 {
		sections = append(sections, featuresLinkedSection("features.section.groups", "Organized Feature Groups", "features.group.", detail.LinkedGroups))
	}
	if len(detail.LinkedLanes) > 0 {
		sections = append(sections, featuresLinkedSection("features.section.lanes", "Linked Lanes", "features.lane.", detail.LinkedLanes))
	}
	sections = append(sections, featuresItemizedSections(detail)...)
	sections = append(sections, featuresDomainSections(detail.DomainGroups)...)
	if len(detail.Concepts) > 0 {
		sections = append(sections, featuresLinkedSection("features.section.concepts", "Concepts", "features.concept.", detail.Concepts))
	}
	sections = append(sections, featuresThoughtsSection(detail.RawThoughts, detail.NoteBox))

	return ui.ViewNode{
		ID:     "features.content",
		Kind:   ui.KindPanel,
		Scope:  ScopeFeaturesContent,
		Title:  title,
		Badges: detail.Badges,
		Border: true,
		Box:    layout.Constraints{Flex: 1},
		Facts:  facts,
		Children: []ui.ViewNode{
			{
				ID:    "features.content.scroll",
				Kind:  ui.KindScroll,
				Props: map[string]any{"scrollKey": activeKey},
				Box:   layout.Constraints{Flex: 1},
				Children: []ui.ViewNode{
					{
						ID:       "features.content.body",
						Kind:     ui.KindVStack,
						Gap:      1,
						Children: sections,
					},
				},
			},
		},
	}
}

func featuresHeaderCardHeight(detail FeaturesDetailSpec) int {
	h := 3
	if strings.TrimSpace(detail.Subtitle) != "" {
		h++
	}
	if strings.TrimSpace(detail.Summary) != "" {
		h++
	}
	if len(detail.TargetTags) > 0 {
		h++
	}
	return min(h, 6)
}

func featuresHeaderCard(detail FeaturesDetailSpec) ui.ViewNode {
	title := strings.TrimSpace(detail.Title)
	if title == "" {
		title = "Select a feature"
	}

	var rows []ui.ViewNode
	if sub := strings.TrimSpace(detail.Subtitle); sub != "" {
		rows = append(rows, ui.ViewNode{
			ID:    "features.detail.subtitle",
			Kind:  ui.KindText,
			Tone:  "muted",
			Box:   layout.Constraints{FixedH: 1},
			Props: map[string]any{"text": sub},
		})
	}
	if sum := strings.TrimSpace(detail.Summary); sum != "" {
		rows = append(rows, ui.ViewNode{
			ID:    "features.detail.summary",
			Kind:  ui.KindText,
			Props: map[string]any{"text": sum},
		})
	}
	if len(detail.TargetTags) > 0 {
		rows = append(rows, ui.ViewNode{
			ID:    "features.detail.targets",
			Kind:  ui.KindText,
			Tone:  "info",
			Box:   layout.Constraints{FixedH: 1},
			Props: map[string]any{"text": "Targets: " + strings.Join(detail.TargetTags, " · ")},
		})
	}

	props := map[string]any{}
	if len(rows) == 0 && strings.TrimSpace(detail.Summary) != "" {
		props["summary"] = detail.Summary
	}

	return ui.ViewNode{
		ID:        "features.detail.header",
		Kind:      ui.KindCard,
		Scope:     ScopeFeaturesContent,
		Title:     title,
		Badges:    detail.Badges,
		Border:    true,
		Focusable: detail.CanSuggestProp || detail.CanSuggestView,
		Props:     props,
		Children:  rows,
	}
}

func featuresSectionHeading(id, title string, count int, tone string) ui.ViewNode {
	label := title
	if count >= 0 {
		label = fmt.Sprintf("%s (%d)", title, count)
	}
	if tone == "" {
		tone = "accent"
	}
	return ui.ViewNode{
		ID:    id,
		Kind:  ui.KindText,
		Tone:  tone,
		Box:   layout.Constraints{FixedH: 1},
		Props: map[string]any{"text": label},
	}
}

func featuresImplementedVerbsSection(verbs []FeaturesVerbRow) ui.ViewNode {
	children := []ui.ViewNode{
		featuresSectionHeading("features.section.verbs.implemented.title", "Implemented Domain Verbs (Live Registered)", len(verbs), "accent"),
	}
	if len(verbs) == 0 {
		children = append(children, ui.ViewNode{
			ID:    "features.section.verbs.implemented.empty",
			Kind:  ui.KindText,
			Tone:  "muted",
			Box:   layout.Constraints{FixedH: 1},
			Props: map[string]any{"text": "  No live domain verbs registered for this noun yet."},
		})
	} else {
		for _, v := range verbs {
			keys := strings.TrimSpace(v.Keys)
			if keys == "" {
				keys = "(unbound)"
			}
			line := fmt.Sprintf("  %-26s  [%-10s]  %s", v.ID, keys, v.Description)
			children = append(children, ui.ViewNode{
				ID:        "features.verb.impl." + v.ID,
				Kind:      ui.KindText,
				Scope:     ScopeFeaturesContent,
				Focusable: true,
				Box:       layout.Constraints{FixedH: 1},
				Props:     map[string]any{"text": line, "focusedText": "▸ " + strings.TrimSpace(line)},
				Facts: map[string]any{
					"verbId":      v.ID,
					"implemented": true,
					"keys":        keys,
					"category":    v.Category,
				},
			})
			if surface := verbSurfaceLine(v); surface != "" {
				children = append(children, ui.ViewNode{
					ID:    "features.verb.impl." + v.ID + ".surface",
					Kind:  ui.KindText,
					Tone:  "muted",
					Box:   layout.Constraints{FixedH: 1},
					Props: map[string]any{"text": "    " + surface},
				})
			}
		}
	}
	return ui.ViewNode{
		ID:       "features.section.verbs.implemented",
		Kind:     ui.KindVStack,
		Children: children,
	}
}

func featuresPlannedVerbsSection(verbs []FeaturesVerbRow) ui.ViewNode {
	children := []ui.ViewNode{
		featuresSectionHeading("features.section.verbs.planned.title", "Planned / Gap Verbs", len(verbs), "warning"),
	}
	if len(verbs) == 0 {
		children = append(children, ui.ViewNode{
			ID:    "features.section.verbs.planned.empty",
			Kind:  ui.KindText,
			Tone:  "muted",
			Box:   layout.Constraints{FixedH: 1},
			Props: map[string]any{"text": "  No planned gap verbs remaining."},
		})
	} else {
		for _, v := range verbs {
			cat := strings.TrimSpace(v.Category)
			if cat == "" {
				cat = "domain"
			}
			line := fmt.Sprintf("  %-26s  [planned · %s]  %s", v.ID, cat, v.Description)
			children = append(children, ui.ViewNode{
				ID:        "features.verb.planned." + v.ID,
				Kind:      ui.KindText,
				Scope:     ScopeFeaturesContent,
				Focusable: true,
				Tone:      "muted",
				Box:       layout.Constraints{FixedH: 1},
				Props:     map[string]any{"text": line, "focusedText": "▸ " + strings.TrimSpace(line)},
				Facts: map[string]any{
					"verbId":      v.ID,
					"implemented": false,
					"planned":     true,
					"category":    cat,
				},
			})
			if surface := verbSurfaceLine(v); surface != "" {
				children = append(children, ui.ViewNode{
					ID:    "features.verb.planned." + v.ID + ".surface",
					Kind:  ui.KindText,
					Tone:  "muted",
					Box:   layout.Constraints{FixedH: 1},
					Props: map[string]any{"text": "    " + surface},
				})
			}
		}
	}
	return ui.ViewNode{
		ID:       "features.section.verbs.planned",
		Kind:     ui.KindVStack,
		Children: children,
	}
}

func verbSurfaceLine(v FeaturesVerbRow) string {
	var parts []string
	if cli := strings.TrimSpace(v.CLI); cli != "" {
		parts = append(parts, "CLI: "+cli)
	}
	if mcp := strings.TrimSpace(v.MCP); mcp != "" {
		parts = append(parts, "MCP: "+mcp)
	}
	return strings.Join(parts, " · ")
}

func featuresHighlightsSection(highlights []string) ui.ViewNode {
	children := make([]ui.ViewNode, 0, len(highlights)+1)
	children = append(children, featuresSectionHeading("features.section.highlights.title", "High-Level Features & Capabilities", len(highlights), "accent"))
	for i, h := range highlights {
		children = append(children, ui.ViewNode{
			ID:    fmt.Sprintf("features.highlight.%d", i),
			Kind:  ui.KindText,
			Box:   layout.Constraints{FixedH: 1},
			Props: map[string]any{"text": "  • " + h},
		})
	}
	return ui.ViewNode{
		ID:       "features.section.highlights",
		Kind:     ui.KindVStack,
		Children: children,
	}
}

func featuresCriteriaSection(criteria []string) ui.ViewNode {
	children := make([]ui.ViewNode, 0, len(criteria)+1)
	children = append(children, featuresSectionHeading("features.section.criteria.title", "Acceptance Criteria", len(criteria), "info"))
	for i, c := range criteria {
		text := strings.TrimSpace(c)
		if !strings.HasPrefix(text, "[") && !strings.HasPrefix(text, "☐") && !strings.HasPrefix(text, "☑") {
			text = "☐ " + text
		}
		children = append(children, ui.ViewNode{
			ID:    fmt.Sprintf("features.criteria.%d", i),
			Kind:  ui.KindText,
			Box:   layout.Constraints{FixedH: 1},
			Props: map[string]any{"text": "  " + text},
		})
	}
	return ui.ViewNode{
		ID:       "features.section.criteria",
		Kind:     ui.KindVStack,
		Children: children,
	}
}

func featuresLinkedSection(id, title, itemPrefix string, items []FeaturesLinkedItem) ui.ViewNode {
	children := make([]ui.ViewNode, 0, len(items)+1)
	children = append(children, featuresSectionHeading(id+".title", title, len(items), "accent"))
	for _, item := range items {
		children = append(children, featuresLinkedCard(itemPrefix+item.ID, item))
	}
	return ui.ViewNode{
		ID:       id,
		Kind:     ui.KindVStack,
		Children: children,
	}
}

func featuresThoughtsSection(thoughts []FeaturesLinkedItem, noteBox FeaturesNoteBoxSpec) ui.ViewNode {
	children := make([]ui.ViewNode, 0, len(thoughts)+3)
	children = append(children, featuresSectionHeading("features.section.thoughts.title", "Raw Captured Thoughts", len(thoughts), "info"))
	if noteBox.Enabled {
		title := "Raw Capture Note"
		if lbl := strings.TrimSpace(noteBox.TargetLabel); lbl != "" {
			title += " · " + lbl
		}
		placeholder := strings.TrimSpace(noteBox.Placeholder)
		var badges []ui.Badge
		if noteBox.Editing {
			badges = []ui.Badge{
				{Text: "TYPING", Tone: "accent"},
				{Text: "ctrl+s save · esc save & exit · ctrl+c cancel · ctrl+g bigger modal", Tone: "muted"},
			}
			if placeholder == "" {
				placeholder = "Type raw feature thought… (enter newline · ctrl+s save · esc save & exit · ctrl+g bigger modal)"
			}
		} else {
			badges = []ui.Badge{
				{Text: "enter / o type here · n bigger modal", Tone: "muted"},
			}
			if placeholder == "" {
				placeholder = "Press enter or o to type a raw feature thought here, or n for the bigger modal…"
			}
		}
		children = append(children, ui.ViewNode{
			ID:        FeaturesThoughtInputID,
			Kind:      ui.KindInput,
			Scope:     ScopeFeaturesContent,
			Title:     title,
			Badges:    badges,
			Focusable: true,
			Border:    true,
			Box:       layout.Constraints{FixedH: 7},
			Props: map[string]any{
				"value":       noteBox.Value,
				"cursor":      noteBox.Cursor,
				"multiline":   true,
				"wrap":        noteBox.Wrap,
				"placeholder": placeholder,
			},
			Facts: map[string]any{
				"featuresThoughtBox":     true,
				"featuresThoughtEditing": noteBox.Editing,
			},
		})
	}
	if !noteBox.Enabled && len(thoughts) == 0 {
		children = append(children, ui.ViewNode{
			ID:    "features.section.thoughts.empty",
			Kind:  ui.KindText,
			Tone:  "muted",
			Box:   layout.Constraints{FixedH: 1},
			Props: map[string]any{"text": "  Press n or o to capture a raw thought into Features Wishlist"},
		})
	} else {
		for _, item := range thoughts {
			children = append(children, featuresLinkedCard("features.thought."+item.ID, item))
		}
	}
	return ui.ViewNode{
		ID:       "features.section.thoughts",
		Kind:     ui.KindVStack,
		Children: children,
	}
}

func featuresLinkedCard(nodeID string, item FeaturesLinkedItem) ui.ViewNode {
	badges := make([]ui.Badge, 0, len(item.Badges)+1)
	if status := strings.TrimSpace(item.Status); status != "" {
		badges = append(badges, ui.Badge{Text: status, Tone: item.Tone})
	}
	badges = append(badges, item.Badges...)

	facts := map[string]any{
		"itemId": item.ID,
		"status": item.Status,
	}
	var refCopy *core.Ref
	if item.Ref != nil {
		r := *item.Ref
		refCopy = &r
		facts["recordRef"] = r.Kind + ":" + r.ID
	}

	var props map[string]any
	if sub := strings.TrimSpace(item.Subtitle); sub != "" {
		props = map[string]any{"summary": sub}
	}

	return ui.ViewNode{
		ID:        nodeID,
		Kind:      ui.KindCard,
		Scope:     ScopeFeaturesContent,
		Ref:       refCopy,
		Focusable: true,
		Border:    true,
		Title:     item.Title,
		Tone:      item.Tone,
		Badges:    badges,
		Props:     props,
		Facts:     facts,
	}
}

func featuresCapturePanel(captureNode ui.ViewNode, expanded bool) ui.ViewNode {
	box := layout.Constraints{FixedH: 9}
	modeBadge := ui.Badge{Text: "docked", Tone: "muted"}
	if expanded {
		box = layout.Constraints{Flex: 1}
		modeBadge = ui.Badge{Text: "expanded", Tone: "accent"}
	}
	return ui.ViewNode{
		ID:     "features.capture",
		Kind:   ui.KindPanel,
		Scope:  ScopeFeaturesCapture,
		Title:  "Quick Capture · Features Wishlist",
		Badges: []ui.Badge{modeBadge},
		Border: true,
		Box:    box,
		Facts: map[string]any{
			"captureExpanded": expanded,
		},
		Children: []ui.ViewNode{captureNode},
	}
}
