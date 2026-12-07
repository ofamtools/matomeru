package ui

import (
	"fmt"
	"maps"
	"strings"

	"ofam.dev/matomeru/subsystems/values"
	"ofam.dev/matomeru/subsystems/viewtree"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

// Projector compiles a Screen into a ViewTree through the view registry.
type Projector struct {
	views    *ViewRegistry
	settings values.SettingsReader
}

// NewProjector returns a Projector drawing with views and settings.
func NewProjector(views *ViewRegistry, settings values.SettingsReader) *Projector {
	return &Projector{views: views, settings: settingsOrDefault(settings)}
}

// projection accumulates the focus target and warnings while compiling.
type projection struct {
	focusID  string
	warnings []string
}

func (p *projection) focus(id string) { p.focusID = id }

func (p *projection) warn(err error) { p.warnings = append(p.warnings, err.Error()) }

func (p *projection) tree(root ochazukeui.ViewNode, screen values.Screen) viewtree.ViewTree {
	chain := projectContext(screen, root, p.focusID)
	warnings := append(p.warnings, screen.Top().Page().Warnings()...)
	return viewtree.New(root, p.focusID, chain, warnings, screen)
}

// Project compiles every Z layer (Z=0 the active tab, Z>=1 isolating
// overlays), then the chord bar and the toasts, outside the Z order and last.
func (p *Projector) Project(screen values.Screen) viewtree.ViewTree {
	var acc projection
	var kids []ochazukeui.ViewNode
	// Each layer resets the focus, so the highest Z ends up owning it.
	for _, layer := range screen.Layers() {
		acc.focus("")
		kids = append(kids, p.layerNode(screen, layer, &acc))
	}
	if !screen.Chord().Idle() {
		kids = append(kids, chordBar(screen.Chord()))
	}
	if toasts := screen.Notifications(); len(toasts) > 0 {
		kids = append(kids, p.toastStack(toasts))
	}
	root := ochazukeui.ViewNode{ID: "screen", Kind: ochazukeui.KindVStack, Scope: "screen", Ref: coreRef(screen.Ref()), Children: kids}
	return acc.tree(root, screen)
}

func projectContext(screen values.Screen, root ochazukeui.ViewNode, focusID string) []core.ContextFrame {
	projected := ochazukeui.ContextChain(root, focusID, map[string]any{"z": screen.Top().Z(), "theme": screen.Theme()})
	path := screen.ResponderPath(nil)
	chain := make([]core.ContextFrame, 0, len(path))
	for _, responder := range path {
		chain = append(chain, responderFrame(responder, projected))
	}
	return chain
}

func responderFrame(responder values.Capable, projected []core.ContextFrame) core.ContextFrame {
	ref := coreRef(responder.Ref())
	scope := responder.NounKind()
	for _, frame := range projected {
		if frame.Scope == scope && (frame.Subject == nil || *frame.Subject == *ref) {
			frame.Subject = ref
			return frame
		}
	}
	frame := core.ContextFrame{Scope: scope, Subject: ref}
	if instance, ok := responder.(values.Instance); ok {
		frame.Label = instance.Title()
	}
	if _, screen := responder.(values.Screen); screen {
		frame.NodeID = "screen"
	}
	return frame
}

func (p *Projector) layerNode(screen values.Screen, layer values.Layer, acc *projection) ochazukeui.ViewNode {
	z, lp := layer.Z(), layer.Page()
	prefix := values.LayerNodePrefix(z)
	inOverlay := z > 0 && len(lp.Regions()) == 1
	page := p.pageNode(screen, lp, prefix, z, inOverlay, true, acc)
	if z == 0 {
		page.Children = append([]ochazukeui.ViewNode{tabStrip(screen.Tabs(), "tabs", false), trailNode(screen, layer)}, page.Children...)
		return page
	}
	return ochazukeui.ViewNode{
		ID: fmt.Sprintf("z%d", z), Kind: ochazukeui.KindOverlay, Title: lp.Title(), Border: true,
		Facts:    map[string]any{"isolate": true, "z": z},
		Children: []ochazukeui.ViewNode{page}, Badges: page.Badges,
	}
}

func tabStrip(tabs values.TabBar, id string, inner bool) ochazukeui.ViewNode {
	pages := tabs.Pages()
	facts := map[string]any{"active": tabs.Active(), "tabs": len(pages)}
	if inner {
		runs := make([]ochazukeui.InlineRun, 0, len(pages))
		for i, page := range pages {
			label, tone := page.Title(), "muted"
			if i == tabs.Active() {
				label, tone = label+" *", "accent"
			}
			label = "[" + label + "]"
			if i > 0 {
				label = "  " + label
			}
			runs = append(runs, ochazukeui.InlineRun{Text: label, Tone: tone})
		}
		return ochazukeui.ViewNode{
			ID: id, Kind: ochazukeui.KindText, Box: layout.Constraints{FixedH: 1},
			Props: map[string]any{"runs": runs}, Facts: facts,
		}
	}
	kids := make([]ochazukeui.ViewNode, 0, len(pages))
	for i, page := range pages {
		tone := "muted"
		if i == tabs.Active() {
			tone = "accent"
		}
		kids = append(kids, textNode(fmt.Sprintf("%s/%d", id, i), page.Title(), tone))
	}
	return ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindHStack, Gap: 2, Box: layout.Constraints{FixedH: 1}, Children: kids,
		Facts: facts,
	}
}

// trailNode draws the breadcrumbs of the base layer (its own focus, not the top's).
func trailNode(screen values.Screen, layer values.Layer) ochazukeui.ViewNode {
	crumbs := values.NewScreen(layer.Page(), screen.Theme(), screen.Size()).Trail()
	labels := make([]string, len(crumbs))
	for i, c := range crumbs {
		labels[i] = c.Label
	}
	n := textNode("trail", strings.Join(labels, " › "), "muted")
	n.Box = layout.Constraints{FixedH: 1}
	return n
}

func (p *Projector) pageNode(screen values.Screen, page values.Page, prefix string, z int, bare, active bool, acc *projection) ochazukeui.ViewNode {
	regions := page.Regions()
	projected := make([]ochazukeui.ViewNode, 0, len(regions))
	rp := RegionProjector{projector: p, page: page, screen: screen, prefix: prefix, z: z, bare: bare, active: active, output: acc}
	for _, r := range regions {
		projected = append(projected, rp.Project(r))
	}
	body := ochazukeui.ViewNode{ID: prefix + "regions", Kind: ochazukeui.KindVStack, Box: layout.Constraints{Flex: 1}, Children: projected}
	switch {
	case page.Layout() == "columns":
		body.Kind, body.Gap = ochazukeui.KindHStack, 1
	case page.Layout() == "" && len(regions) == 2:
		body.Kind = ochazukeui.KindSplit
		ratio := p.settings.Int("index.listWidth", 55)
		if key := page.SplitRatioSetting(); key != "" {
			ratio = p.settings.Int(key, ratio)
		}
		body.Ratio = float64(ratio) / 100
		body.Gap = 1
	}
	var badges []ochazukeui.Badge
	if bare && len(projected) == 1 {
		badges = projected[0].Badges
	}
	return ochazukeui.ViewNode{
		ID: prefix + "page", Kind: ochazukeui.KindVStack, Scope: "page", Title: page.Title(),
		Box:      layout.Constraints{Flex: 1},
		Ref:      &core.Ref{Kind: "ui.page", ID: page.ID()},
		Facts:    map[string]any{"route": page.Route().Key()},
		Children: []ochazukeui.ViewNode{body}, Badges: badges,
	}
}

// RegionProjector draws a page's regions and tracks their focus and warnings.
type RegionProjector struct {
	projector *Projector
	page      values.Page
	screen    values.Screen
	prefix    string
	z         int
	bare      bool
	active    bool
	output    *projection
}

// Project draws a region's content and places the focus for its input.
func (p RegionProjector) Project(r values.Region) ochazukeui.ViewNode {
	id := p.prefix + r.ID()
	region, _ := p.page.FocusedRegion()
	focused := p.active && region.ID() == r.ID()
	if r.HasInnerTabs() {
		return p.projectInnerTabs(r, id, focused)
	}
	content := withRegionSubject(p.BuildContent(r, id+"/view"), r)
	if terminal, ok := p.page.TerminalRegion(r); ok {
		r = terminal
	}
	kids, focusID := p.AttachInput(r, id, content)
	if focused {
		p.output.focus(focusID)
	}
	return p.WrapContainer(r, id, content, kids, focused)
}

func (p RegionProjector) projectInnerTabs(r values.Region, id string, focused bool) ochazukeui.ViewNode {
	tabs := r.InnerTabs()
	strip := tabStrip(tabs, id+"/inner-tabs", true)
	content := textNode(id+"/view", "No tabs open.", "muted")
	if child, ok := tabs.ActivePage(); ok {
		prefix := values.InnerRegionPrefix(id)
		p.output.warnings = append(p.output.warnings, child.Warnings()...)
		content = p.projector.pageNode(p.screen, child, prefix, p.z, len(child.Regions()) == 1, focused, p.output)
	} else if focused {
		p.output.focus(content.ID)
	}
	node := p.WrapContainer(r, id, content, []ochazukeui.ViewNode{strip, content}, focused)
	node.Badges = append(node.Badges, content.Badges...)
	return node
}

func withRegionSubject(content ochazukeui.ViewNode, r values.Region) ochazukeui.ViewNode {
	if rec, ok := r.Selected(); ok {
		content.Scope = rec.NounKind()
		content.Ref = coreRef(rec.Ref())
	}
	return content
}

// followInput resolves a Follows region from its sibling's live selection:
// the record, the view drawing it, and the route that keys its scroll state.
func (p RegionProjector) followInput(r values.Region) (values.ViewInput, string, values.Route, bool) {
	rec, ok := p.page.FollowedRecord(r)
	if !ok {
		return values.ViewInput{}, "", values.Route{}, false
	}
	route := rec.DefaultRoute()
	view := r.ViewKey()
	if view == "" {
		view = route.View
	}
	if _, has := p.projector.views.Lookup(view); !has {
		view = "show"
	}
	route.View = view
	return values.ViewInput{Record: &rec, Route: &route}, view, route, true
}

// ResolveInput selects the source and view for a region.
func (p RegionProjector) ResolveInput(r values.Region) (values.ViewInput, string, values.Route, bool) {
	if r.Follows() != "" && r.FollowMode() != values.FollowDebounced && !r.IsCollectionFollower() {
		return p.followInput(r)
	}
	nav := r.Nav()
	route := p.page.Route()
	if r.FollowMode() == values.FollowDebounced {
		// A debounced follower draws the preview its own Nav holds, keyed by
		// the noun it previews; with none loaded there is nothing to draw.
		if r.PreviewKind() == "" {
			return values.ViewInput{}, "", values.Route{}, false
		}
		route = values.Route{View: "index", SetSpec: &values.QuerySpec{Kind: r.PreviewKind()}}
	}
	in := values.ViewInput{Nav: &nav, Route: &route}
	if rec, ok := nav.Selected(); ok {
		in.Record = &rec
	}
	return in, r.ViewKey(), route, true
}

func (p RegionProjector) regionParams(r values.Region, contentID, routeKey string) values.Map {
	focused, _ := p.page.FocusedRegion()
	_, hasInput := r.Input()
	params := values.Map{
		"layout":         p.projector.settings.String("show.layout", "classic"),
		"markdown":       r.Markdown(),
		"paneID":         r.PaneID(),
		"title":          r.Title(),
		"columns":        r.Columns(),
		"scroll":         r.ScrollOffset(routeKey),
		"active":         r.FormField(),
		"terminalBadges": p.projector.settings.Bool("terminal.badges", true),
		"scopeRef":       p.page.ScopeForRegion(r),
	}
	maps.Copy(params, r.ViewParams())
	params["id"] = contentID
	params["focused"] = focused.ID() == r.ID() && p.z == p.screen.Top().Z() && !hasInput
	return params
}

// BuildContent draws the region's configured view or its loading state.
func (p RegionProjector) BuildContent(r values.Region, contentID string) ochazukeui.ViewNode {
	if kind, count, _, pending := r.PendingPreview(); pending {
		return loadingPreview(contentID, r.PreviewLoadingLabel(), kind, count)
	}
	in, view, route, ok := p.ResolveInput(r)
	if !ok {
		return textNode(contentID, "Nothing is selected.", "muted")
	}
	return p.buildView(r, contentID, in, view, route.Key())
}

func (p RegionProjector) terminalInput(r values.Region, in values.ViewInput) values.ViewInput {
	terminal, ok := p.page.TerminalRegion(r)
	if !ok {
		return in
	}
	in.Params["paneID"] = terminal.PaneID()
	if buffer, ok := p.screen.TerminalBuffer(terminal.PaneID()); ok {
		in.Terminal = &buffer
	}
	viewport, _ := p.screen.Layout().InnerRectOf(p.prefix + r.ID() + "/view")
	in.TerminalSize = values.Size{Width: viewport.W, Height: viewport.H}
	focus, _ := p.page.FocusedRegion()
	if p.active && p.z == p.screen.Top().Z() && focus.ID() == r.ID() {
		in.TerminalInput = terminal.PassThroughKeys()
		in.Params["terminalMode"] = terminal.LocalMode()
	}
	return in
}

func loadingPreview(contentID, label, kind string, count int) ochazukeui.ViewNode {
	n := textNode(contentID, label, "muted")
	n.Facts = map[string]any{"loading": true, "nounKind": kind, "totalItems": count}
	return n
}

func (p RegionProjector) buildView(r values.Region, contentID string, in values.ViewInput, view, routeKey string) ochazukeui.ViewNode {
	in.Decorators = r.Decorators()
	in.Params = p.regionParams(r, contentID, routeKey)
	in = p.terminalInput(r, in)
	node, err := p.projector.views.Build(view, in)
	if err != nil {
		p.output.warn(err)
		return textNode(contentID, err.Error(), "error")
	}
	// Scroll state is keyed by route so it never bleeds across selections.
	return newNodeBuilder(node).WithProp("scrollKey", r.ID()+"@"+routeKey).WithFact("view", view).Node()
}

// AttachInput places a region's active input in front of its content.
func (p RegionProjector) AttachInput(r values.Region, id string, content ochazukeui.ViewNode) ([]ochazukeui.ViewNode, string) {
	chips := collectionFilterChips(r.Nav(), id)
	ti, has := r.Input()
	if !has {
		focusID := content.ID
		if target, _ := content.Props["focusTarget"].(string); target != "" {
			focusID = target
		}
		return append(chips, content), focusID
	}
	input := ochazukeui.ViewNode{
		ID: id + "/input", Kind: ochazukeui.KindInput, Focusable: true,
		Scope: ti.NounKind(), Ref: coreRef(ti.Ref()),
		Box:   layout.Constraints{FixedH: 1},
		Props: map[string]any{"value": ti.Value(), "prefix": ti.Label(), "cursor": ti.Cursor()},
		Facts: map[string]any{"mode": ti.Mode(), "empty": ti.Value() == ""},
	}
	if ti.IsCollectionQuery() {
		return append(chips, queryBar(r.Nav(), id, input), content), input.ID
	}
	return append(chips, input, content), input.ID
}

func queryBar(nav values.Nav, id string, input ochazukeui.ViewNode) ochazukeui.ViewNode {
	operation := "Filter"
	if nav.Searching() {
		operation = "Search"
	}
	label := fmt.Sprintf("%s · %s /", operation, nav.FilterMode())
	chrome := textNode(id+"/query-label", label, "accent")
	chrome.Box = layout.Constraints{FixedW: len([]rune(label))}
	input.Box.Flex = 1
	input.Facts["operation"] = operation
	input.Facts["matchMode"] = string(nav.FilterMode())
	return ochazukeui.ViewNode{
		ID: id + "/query", Kind: ochazukeui.KindHStack,
		Box: layout.Constraints{FixedH: 1}, Children: []ochazukeui.ViewNode{chrome, input},
	}
}

// WrapContainer supplies the region context and, outside a single-region
// overlay, a panel frame with the title and any pagination badge.
func (p RegionProjector) WrapContainer(r values.Region, id string, content ochazukeui.ViewNode, kids []ochazukeui.ViewNode, focused bool) ochazukeui.ViewNode {
	node := ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindVStack, Scope: r.NounKind(),
		Ref:      &core.Ref{Kind: r.NounKind(), ID: r.ID()},
		Facts:    map[string]any{"focusRegion": true, "regionKind": string(r.Kind()), "focused": focused},
		Children: kids,
	}
	node.Badges, _ = content.Props["panelBadges"].([]ochazukeui.Badge)
	if p.bare {
		return node
	}
	node.Kind, node.Title, node.Border = ochazukeui.KindPanel, r.Title(), true
	node.Box = layout.Constraints{Flex: 1}
	if label, ok := content.Props["subtitle"].(string); ok && label != "" {
		node.Badges = append(node.Badges, ochazukeui.Badge{Text: label, Tone: "muted"})
	}
	return node
}

func chordBar(c values.Chord) ochazukeui.ViewNode {
	hints := c.Hints()
	kids := []ochazukeui.ViewNode{textNode("chord/prefix", strings.Join(c.Keys(), " "), "accent")}
	for i, h := range hints {
		n := textNode(fmt.Sprintf("chord/%d", i), h.Label, "")
		n.Badges = []ochazukeui.Badge{{Text: h.Key, Tone: "accent"}}
		kids = append(kids, n)
	}
	return ochazukeui.ViewNode{ID: "chord", Kind: ochazukeui.KindHStack, Gap: 2, Box: layout.Constraints{FixedH: 1}, Children: kids, Facts: map[string]any{"chord": true}}
}

func (p *Projector) toastStack(toasts []values.Toast) ochazukeui.ViewNode {
	kids := make([]ochazukeui.ViewNode, 0, len(toasts))
	for i, t := range toasts {
		in := values.ViewInput{Params: values.Map{"id": fmt.Sprintf("toasts/%d", i), "message": t.Message, "tone": t.Tone}}
		node, err := p.views.Build("toast", in)
		if err != nil {
			node = textNode(fmt.Sprintf("toasts/%d", i), t.Message, "error")
		}
		kids = append(kids, node)
	}
	return ochazukeui.ViewNode{ID: "toasts", Kind: ochazukeui.KindVStack, Box: layout.Constraints{FixedH: len(toasts)}, Facts: map[string]any{"notifications": len(toasts)}, Children: kids}
}
