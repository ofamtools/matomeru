package app

import (
	"fmt"
	"strings"

	"ofam.dev/matomeru/data"
	mtmconfig "ofam.dev/matomeru/internal/config"
	"ofam.dev/matomeru/routes"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/modal"
	"ofam.dev/ochazuke/widgets/picker"
)

// The Dynamic Noun Index: one template page (defaults/pages/noun_index.json)
// opens index:<kind> and archived:<kind> for every registered noun, built-in,
// schemas.json, extension or meta-noun alike. Nothing here names a kind.

// templateVarKind is the pattern variable that binds a noun kind: it must
// name a registered noun, and binds schema.plural and schema.title with it.
const templateVarKind = "kind"

// templatePage is the app page a template's route pattern opens for route
// (its {{...}} expanded), registered with its tables so the page's tables
// resolve their noun; false when no template matches or the bound kind is not
// a registered noun.
func (a *App) templatePage(route string) (mtmconfig.PageDefinition, bool) {
	catalog := a.pageData
	if catalog == nil {
		return mtmconfig.PageDefinition{}, false
	}
	if page, ok := catalog.pages[route]; ok {
		return page, true
	}
	for _, tpl := range catalog.templates {
		r, vars, ok := tpl.MatchRoute(route)
		if !ok || !a.bindTemplateVars(vars, r, route) {
			continue
		}
		page, err := tpl.Instantiate(route, r, vars)
		if err != nil {
			a.pageWarning(route + ": " + err.Error())
			continue
		}
		if catalog.instances == nil {
			catalog.instances = map[string]bool{}
		}
		catalog.instances[route] = true
		a.addCatalogPage(page)
		return page, true
	}
	return mtmconfig.PageDefinition{}, false
}

// bindTemplateVars adds the route's params, the route itself, the bound
// noun's schema names and the instance title to vars; false when the kind
// variable names no registered noun.
func (a *App) bindTemplateVars(vars map[string]string, r mtmconfig.PageRoute, route string) bool {
	if kind, ok := vars[templateVarKind]; ok {
		if a.Store == nil {
			return false
		}
		schema, registered := a.Store.Registry().Get(kind)
		if !registered {
			return false
		}
		vars["schema.plural"], vars["schema.title"] = nounPlural(schema), schema.Title
	}
	for k, v := range r.Params {
		vars[k] = v
	}
	vars["route"] = route
	vars["title"] = mtmconfig.ExpandTemplate(r.Title, vars)
	return true
}

func nounPlural(schema data.Schema) string {
	if schema.Plural != "" {
		return schema.Plural
	}
	return schema.Kind
}

// templatePageTab is the unlisted top tab an open template page shows as.
func (a *App) templatePageTab(id string) (topTabDef, bool) {
	page, ok := a.templatePage(id)
	if !ok {
		return topTabDef{}, false
	}
	return topTabDef{id: id, title: page.Title, unlisted: true}, true
}

func (a *App) isTemplatePage(id string) bool {
	_, ok := a.templatePage(id)
	return ok
}

// openNounIndex opens a template page (index:<kind>, archived:<kind>) with
// its first focusable node focused the first time, then reveals the route's
// focus in it.
func (a *App) openNounIndex(s core.State, route string, focus routeFocus, r routes.Route) core.State {
	page, ok := a.templatePage(route)
	if !ok {
		a.say("no page %q: no template route matches it, or its kind is not a registered noun", route)
		return s
	}
	s = a.openSpace(s, route)
	if s.ActiveFrame().FocusID == "" {
		s = withPage(s, route, configuredSpace(page).focus, ModeNormal)
	}
	return a.revealRoute(s, focus, r)
}

// routeSchemeIndex is the route scheme of a noun's index page.
const routeSchemeIndex = "index"

// openRouteIndex opens <scheme>:<kind> with the focused record revealed: the
// Dynamic Noun Index page, or with ui.nounIndexDynamic off the legacy index
// in Work (archived records shown for the archived scheme). No global
// archived toggle is flipped on the dynamic page: its table's query lists
// archived records.
func (a *App) openRouteIndex(s core.State, scheme, kind string, focus routeFocus, r routes.Route) core.State {
	if a.settingBool(SetNounIndexDynamic) {
		return a.openNounIndex(s, scheme+":"+kind, focus, r)
	}
	if scheme == routes.ArchivedName && !a.nav.showArchived {
		a.nav.showArchived = true
	}
	return a.revealRoute(a.browse(s, kind), focus, r)
}

// nounsPick lists every registered noun with its record count and opens the
// one picked at <route>:<kind> (route.open {pick: kinds}; route defaults to
// index, and archived opens its archived index, counting archived records).
// With ui.nounIndexDynamic off it opens the legacy index in Work. The
// registries the app runs on (inspect:) are listed too, as before.
func (a *App) nounsPick(s core.State, c core.Command) core.StepResult {
	scheme := c.Arg("route")
	if scheme == "" {
		scheme = routeSchemeIndex
	}
	var items []picker.Item
	for _, schema := range a.Store.Registry().List() {
		item := picker.Item{ID: schema.Kind, Title: nounPlural(schema), Subtitle: scheme + ":" + schema.Kind, Keywords: []string{schema.Title, schema.Kind},
			Badges: []ui.Badge{{Text: fmt.Sprint(a.nounCount(schema.Kind, scheme))}}}
		if scheme+":"+schema.Kind == a.openIndexRoute(s) {
			item.Badges = append(item.Badges, ui.Badge{Text: "open", Tone: "accent"})
		}
		items = append(items, item)
	}
	for _, what := range []string{InspectActions, InspectModes} {
		count := len(a.inspectItems(what))
		items = append(items, picker.Item{ID: inspectPrefix + what, Title: strings.ToUpper(what[:1]) + what[1:], Subtitle: "inspect " + what,
			Keywords: []string{"registry"}, Badges: []ui.Badge{{Text: fmt.Sprint(count)}, {Text: "inspect", Tone: "info"}}})
	}
	pm := picker.New("Nouns · "+scheme, items)
	pm.Placeholder = "any noun: its " + scheme + " page opens"
	m := a.newPickerModal(pm, modal.PickerOptions{
		ID:        "nouns",
		PageSize:  10,
		OnConfirm: func(picked picker.Item) modal.Result { return a.nounsPicked(picked.ID, scheme) },
	})
	return core.Next(a.pushModal(s, m))
}

// nounCount is how many records the kind's <scheme> page lists: archived
// ones for archived, else those the global toggle shows.
func (a *App) nounCount(kind, scheme string) int {
	count := func(archived bool) int {
		res, err := a.Store.Query(data.Query{Kind: kind, IncludeArchived: archived, Limit: 1})
		if err != nil {
			a.fail("count "+kind, err)
		}
		return res.Total
	}
	if scheme == routes.ArchivedName {
		return count(true) - count(false)
	}
	return count(a.nav.showArchived)
}

func (a *App) nounsPicked(id, scheme string) modal.Result {
	if what, ok := strings.CutPrefix(id, inspectPrefix); ok {
		return modal.Result{Handled: true, Close: true, CloseReason: modal.CloseSubmit,
			Emit: []core.Command{{ID: CmdInspectOpen, Args: map[string]any{"what": what}, Source: "nouns", Actor: User}}}
	}
	a.afterModal(func(st core.State) core.State { return a.openKindIndex(st, id, scheme) })
	return modal.Result{Handled: true, Close: true, CloseReason: modal.CloseSubmit}
}

// openKindIndex opens <scheme>:<kind> (no record to reveal), or with
// ui.nounIndexDynamic off the legacy index in Work (archived records shown
// for the archived scheme).
func (a *App) openKindIndex(s core.State, kind, scheme string) core.State {
	if !a.settingBool(SetNounIndexDynamic) {
		if scheme == routes.ArchivedName && !a.nav.showArchived {
			a.nav.showArchived = true
		}
		return a.browse(s, kind)
	}
	return a.openNounIndex(a.dropModals(s), scheme+":"+kind, routeFocus{}, routes.Route{})
}

// openIndexRoute is the index page open now (index:<kind> for the Work
// table's noun with ui.nounIndexDynamic off).
func (a *App) openIndexRoute(s core.State) string {
	if !a.settingBool(SetNounIndexDynamic) {
		return routeSchemeIndex + ":" + a.workKind()
	}
	return s.ActivePage
}
