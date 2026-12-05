package app

import (
	"maps"
	"strings"

	"ofam.dev/matomeru/data"
	mtmconfig "ofam.dev/matomeru/internal/config"
	"ofam.dev/matomeru/routes"
	"ofam.dev/ochazuke/layout"
	"ofam.dev/ochazuke/ui"
)

// Page composition: a selectionOf panel with selectionView "route" draws the
// page its selectionRoute opens for the bound table's focused record, the
// same page definition (node IDs, scopes, keys and table state) its own tab
// draws, so a page of regions is pages placed side by side. A composed page
// may itself hold such a panel: each region follows the cursor of the one
// before it.

// factDrivesRegion is true on a list whose cursor a route panel on its page
// follows: enter moves the focus into that region.
const factDrivesRegion = "drivesRegion"

// maxPageComposeDepth bounds pages composed inside pages (a page whose
// route panel opens itself stops here and draws the record's Show page).
const maxPageComposeDepth = 4

// bindSelectionRoute fills node with the data page the panel's route opens
// for rec, bound with the host page's focus and rects; false when the route
// opens no data page (a Show page, a pane, a verb) or the depth is reached.
func (a *App) bindSelectionRoute(node *ui.ViewNode, props mtmconfig.PagePanelProps, rec data.Record, b pageBinding) bool {
	if b.depth >= maxPageComposeDepth || props.SelectionRoute == "" {
		return false
	}
	page, ok := a.dataPage(a.selectionRouteTarget(rec, props.SelectionRoute))
	if !ok {
		return false
	}
	b.depth++
	node.Children = []ui.ViewNode{a.bindDataPage(page, b)}
	return true
}

// selectionRouteTarget is the page target the route named name opens for
// rec (following its fallback chain), "" when none resolves.
func (a *App) selectionRouteTarget(rec data.Record, name string) string {
	rc := a.routeContextOf(rec)
	res := routes.Resolve(rc.routes, rc.facts, name, a.defaultRouteOverride(rec.Kind), a.settingBool(SetRoutesArchivedFallback))
	if !res.OK {
		return ""
	}
	return routes.Expand(res.Route.PageTemplate, rc.subj)
}

// dataPage is the data page drawn at route: an app page or a template
// page's instance.
func (a *App) dataPage(route string) (mtmconfig.PageDefinition, bool) {
	if a.pageData == nil || route == "" {
		return mtmconfig.PageDefinition{}, false
	}
	if page, ok := a.pageData.pages[route]; ok {
		return page, true
	}
	return a.templatePage(route)
}

// withDrivesFact marks a bound list node whose cursor a route panel follows.
func withDrivesFact(node ui.ViewNode, drives bool) ui.ViewNode {
	if drives {
		node.Facts = mergePageValues(node.Facts, map[string]any{factDrivesRegion: true})
	}
	return node
}

// applyPageSettingProps sets every "<prop>Setting" of node from the setting
// it names ("ratio" and "gap" are the node's own fields; a ratio above 1 is
// a percentage), then lays a split with "stackBelow" out as rows while its
// width last frame was under that many columns, its first region taking
// "stackRatio" of the height when it names one.
func (a *App) applyPageSettingProps(node *ui.ViewNode, inner map[string]layout.Rect) {
	if len(node.Props) == 0 {
		return
	}
	if !hasSettingProps(node.Props) {
		return
	}
	props := maps.Clone(node.Props)
	for key, raw := range node.Props {
		if prop, value, ok := a.settingProp(key, raw); ok {
			setPageProp(node, props, prop, value)
		}
	}
	node.Props = props
	if stacked(node, inner) {
		props["axis"] = "vertical"
		if ratio := pageRatio(props["stackRatio"]); ratio > 0 {
			node.Ratio = ratio
		}
	}
}

// hasSettingProps reports whether props hold a "<prop>Setting" or
// stackBelow, the props applyPageSettingProps reads.
func hasSettingProps(props map[string]any) bool {
	for key := range props {
		if key == "stackBelow" || strings.HasSuffix(key, mtmconfig.SettingPropSuffix) {
			return true
		}
	}
	return false
}

// settingProp reads a "<prop>Setting" prop: the prop it sets and the named
// setting's value; false for any other prop or an unknown setting.
func (a *App) settingProp(key string, raw any) (string, any, bool) {
	prop, ok := strings.CutSuffix(key, mtmconfig.SettingPropSuffix)
	name, _ := raw.(string)
	if !ok || prop == "" || name == "" || a.cfg == nil || a.cfg.Settings == nil {
		return "", nil, false
	}
	value, found := a.cfg.Settings.Raw(name)
	return prop, value, found
}

// setPageProp sets prop of node to value: ratio and gap are the node's own
// fields, any other prop goes in props.
func setPageProp(node *ui.ViewNode, props map[string]any, prop string, value any) {
	switch prop {
	case "ratio":
		if r := pageRatio(value); r > 0 {
			node.Ratio = r
		}
	case "gap":
		if n, ok := pageNumber(value); ok && n >= 0 {
			node.Gap = int(n)
		}
	default:
		props[prop] = value
	}
}

// stacked reports whether a split with stackBelow was narrower than that
// last frame.
func stacked(node *ui.ViewNode, inner map[string]layout.Rect) bool {
	below, _ := pageNumber(node.Props["stackBelow"])
	r, drawn := inner[node.ID]
	return node.Kind == ui.KindSplit && below > 0 && drawn && r.W > 0 && float64(r.W) < below
}

// pageRatio reads a split ratio from a setting value: a fraction in (0, 1),
// or a percentage in (1, 100); 0 when it is neither.
func pageRatio(value any) float64 {
	n, ok := pageNumber(value)
	switch {
	case !ok || n <= 0 || n >= 100:
		return 0
	case n > 1:
		return n / 100
	case n < 1:
		return n
	}
	return 0
}

func pageNumber(value any) (float64, bool) {
	switch t := value.(type) {
	case float64:
		return t, true
	case int:
		return float64(t), true
	case int64:
		return float64(t), true
	}
	return 0, false
}
