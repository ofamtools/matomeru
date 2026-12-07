package ui

import (
	"fmt"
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

// Project compiles every Z layer (Z=0 the active tab, Z>=1 isolating
// overlays), then the chord bar and the toasts, outside the Z order and last.
func (p *Projector) Project(screen values.Screen) viewtree.ViewTree {
	var acc projection
	var kids []ochazukeui.ViewNode
	// Each layer resets the focus, so the highest Z ends up owning it.
	for _, layer := range screen.Layers() {
		acc.focusID = ""
		kids = append(kids, p.layerNode(screen, layer, &acc))
	}
	if !screen.Chord().Idle() {
		kids = append(kids, chordBar(screen.Chord()))
	}
	if toasts := screen.Notifications(); len(toasts) > 0 {
		kids = append(kids, p.toastStack(toasts))
	}
	root := ochazukeui.ViewNode{ID: "screen", Kind: ochazukeui.KindVStack, Scope: "screen", Ref: coreRef(screen.Ref()), Children: kids}
	chain := projectContext(screen, root, acc.focusID)
	warnings := append(acc.warnings, screen.Top().Page().Warnings()...)
	return viewtree.New(root, acc.focusID, chain, warnings, screen)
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
	prefix := fmt.Sprintf("z%d/", z)
	inOverlay := z > 0 && len(lp.Regions()) == 1
	page := p.pageNode(lp, prefix, inOverlay, acc)
	if z == 0 {
		page.Children = append([]ochazukeui.ViewNode{tabStrip(screen.Tabs()), trailNode(screen, layer)}, page.Children...)
		return page
	}
	return ochazukeui.ViewNode{
		ID: fmt.Sprintf("z%d", z), Kind: ochazukeui.KindOverlay, Title: lp.Title(), Border: true,
		Facts:    map[string]any{"isolate": true, "z": z},
		Children: []ochazukeui.ViewNode{page},
	}
}

func tabStrip(tabs values.TabBar) ochazukeui.ViewNode {
	pages := tabs.Pages()
	kids := make([]ochazukeui.ViewNode, 0, len(pages))
	for i, pg := range pages {
		tone := "muted"
		if i == tabs.Active() {
			tone = "accent"
		}
		kids = append(kids, textNode(fmt.Sprintf("tabs/%d", i), pg.Title(), tone))
	}
	return ochazukeui.ViewNode{
		ID: "tabs", Kind: ochazukeui.KindHStack, Gap: 2, Box: layout.Constraints{FixedH: 1}, Children: kids,
		Facts: map[string]any{"active": tabs.Active(), "tabs": len(pages)},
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

func (p *Projector) pageNode(page values.Page, prefix string, inOverlay bool, acc *projection) ochazukeui.ViewNode {
	regions := make([]ochazukeui.ViewNode, 0, len(page.Regions()))
	for _, r := range page.Regions() {
		regions = append(regions, p.regionNode(page, r, prefix, inOverlay, acc))
	}
	body := ochazukeui.ViewNode{ID: prefix + "regions", Kind: ochazukeui.KindVStack, Box: layout.Constraints{Flex: 1}, Children: regions}
	switch {
	case page.Layout() == "columns":
		body.Kind, body.Gap = ochazukeui.KindHStack, 1
	case page.Layout() == "" && len(regions) == 2:
		body.Kind = ochazukeui.KindSplit
		body.Ratio = float64(p.settings.Int("index.listWidth", 55)) / 100
		body.Gap = 1
	}
	return ochazukeui.ViewNode{
		ID: prefix + "page", Kind: ochazukeui.KindVStack, Scope: "page", Title: page.Title(),
		Box:      layout.Constraints{Flex: 1},
		Ref:      &core.Ref{Kind: "ui.page", ID: page.ID()},
		Facts:    map[string]any{"route": page.Route().Key()},
		Children: []ochazukeui.ViewNode{body},
	}
}

// followInput resolves a Follows region from its sibling's live selection:
// the record, the view drawing it, and the route that keys its scroll state.
func (p *Projector) followInput(page values.Page, r values.Region) (values.ViewInput, string, values.Route, bool) {
	src, ok := page.RegionByID(r.Follows())
	if !ok {
		return values.ViewInput{}, "", values.Route{}, false
	}
	rec, ok := src.Selected()
	if !ok {
		return values.ViewInput{}, "", values.Route{}, false
	}
	route := rec.DefaultRoute()
	view := r.ViewKey()
	if view == "" {
		view = route.View
	}
	if _, has := p.views.Lookup(view); !has {
		view = "show"
	}
	route.View = view
	return values.ViewInput{Record: &rec, Route: &route}, view, route, true
}

func (p *Projector) regionInput(page values.Page, r values.Region) (values.ViewInput, string, values.Route, bool) {
	if r.Follows() != "" && r.FollowMode() != values.FollowDebounced {
		return p.followInput(page, r)
	}
	nav := r.Nav()
	route := page.Route()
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

func (p *Projector) regionParams(r values.Region, contentID, routeKey string) values.Map {
	state := r.CachedState(routeKey)
	return values.Map{
		"id":       contentID,
		"layout":   p.settings.String("show.layout", "classic"),
		"markdown": r.Markdown(),
		"paneID":   r.PaneID(),
		"title":    r.Title(),
		"scroll":   state.Window.Offset,
		"active":   r.FormField(),
	}
}

func (p *Projector) regionContent(page values.Page, r values.Region, contentID string, acc *projection) ochazukeui.ViewNode {
	if kind, count, _, pending := r.PendingPreview(); pending {
		n := textNode(contentID, fmt.Sprintf("Loading %s (%s records)...", kind, values.FormatCount(count)), "muted")
		n.Facts = map[string]any{"loading": true, "nounKind": kind, "totalItems": count}
		return n
	}
	in, view, route, ok := p.regionInput(page, r)
	if !ok {
		return textNode(contentID, "Nothing is selected.", "muted")
	}
	in.Decorators = r.Decorators()
	in.Params = p.regionParams(r, contentID, route.Key())
	node, err := p.views.Build(view, in)
	if err != nil {
		acc.warnings = append(acc.warnings, err.Error())
		return textNode(contentID, err.Error(), "error")
	}
	if node.Props == nil {
		node.Props = map[string]any{}
	}
	// Scroll state is keyed by route so it never bleeds across selections.
	node.Props["scrollKey"] = r.ID() + "@" + route.Key()
	if node.Facts == nil {
		node.Facts = map[string]any{}
	}
	node.Facts["view"] = view
	return node
}

func (p *Projector) regionNode(page values.Page, r values.Region, prefix string, inOverlay bool, acc *projection) ochazukeui.ViewNode {
	id := prefix + r.ID()
	content := p.regionContent(page, r, id+"/view", acc)
	if rec, ok := r.Selected(); ok {
		content.Scope = rec.NounKind()
		content.Ref = coreRef(rec.Ref())
	}
	kids := []ochazukeui.ViewNode{content}
	focus := content.ID
	if ti, has := r.Input(); has {
		input := ochazukeui.ViewNode{
			ID: id + "/input", Kind: ochazukeui.KindInput, Focusable: true,
			Scope: ti.NounKind(), Ref: coreRef(ti.Ref()),
			Box:   layout.Constraints{FixedH: 1},
			Props: map[string]any{"value": ti.Value(), "prefix": ti.Label()},
			Facts: map[string]any{"mode": ti.Mode()},
		}
		kids = append([]ochazukeui.ViewNode{input}, kids...)
		focus = input.ID
	}
	focusedRegion, _ := page.FocusedRegion()
	focused := r.ID() == focusedRegion.ID()
	if focused {
		acc.focusID = focus
	}
	if inOverlay {
		return ochazukeui.ViewNode{
			ID: id, Kind: ochazukeui.KindVStack, Scope: r.NounKind(),
			Ref:      &core.Ref{Kind: r.NounKind(), ID: r.ID()},
			Facts:    map[string]any{"focusRegion": true, "regionKind": string(r.Kind()), "focused": focused},
			Children: kids,
		}
	}
	// A paged view's page label ("Page 1/20 · 1,000 total") rides the panel frame.
	var badges []ochazukeui.Badge
	if label, ok := content.Props["subtitle"].(string); ok && label != "" {
		badges = []ochazukeui.Badge{{Text: label, Tone: "muted"}}
	}
	return ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindPanel, Title: r.Title(), Border: true, Scope: r.NounKind(),
		Badges:   badges,
		Box:      layout.Constraints{Flex: 1},
		Ref:      &core.Ref{Kind: r.NounKind(), ID: r.ID()},
		Facts:    map[string]any{"focusRegion": true, "regionKind": string(r.Kind()), "focused": focused},
		Children: kids,
	}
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
