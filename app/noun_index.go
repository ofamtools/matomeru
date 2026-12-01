package app

import (
	"fmt"
	"strings"

	"ofam.dev/matomeru/data"
	mtmconfig "ofam.dev/matomeru/internal/config"
	"ofam.dev/matomeru/routes"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/modal"
	"ofam.dev/ochazuke/widgets/picker"
	"ofam.dev/ochazuke/widgets/table"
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

// openRouteIndex opens <scheme>:<kind> with the focused record revealed. No
// global archived toggle is flipped: the archived page's table query lists
// archived records.
func (a *App) openRouteIndex(s core.State, scheme, kind string, focus routeFocus, r routes.Route) core.State {
	return a.openNounIndex(s, scheme+":"+kind, focus, r)
}

// nounsPick lists every registered noun with its record count and opens the
// one picked at <route>:<kind> (route.open {pick: kinds}; route defaults to
// index, and archived opens its archived index, counting archived records).
// The registries the app runs on (inspect:) are listed too, as before. With a
// "kind" it opens that noun's page directly (openNamedKindIndex); "view"
// picks the layout (table, tree) or the archived page.
func (a *App) nounsPick(s core.State, c core.Command) core.StepResult {
	view := strings.TrimSpace(c.Arg("view"))
	scheme := c.Arg("route")
	if view == routes.ArchivedName {
		scheme = routes.ArchivedName
	}
	if scheme == "" {
		scheme = routeSchemeIndex
	}
	if name := strings.TrimSpace(c.Arg("kind")); name != "" {
		return core.Next(a.openNamedKindIndex(s, name, view, scheme))
	}
	open, _ := a.pageSpace(s.ActivePage)
	var items []picker.Item
	for _, schema := range a.Store.Registry().List() {
		item := picker.Item{ID: schema.Kind, Title: nounPlural(schema), Subtitle: scheme + ":" + schema.Kind, Keywords: []string{schema.Title, schema.Kind},
			Badges: []ui.Badge{{Text: fmt.Sprint(a.nounCount(schema.Kind, scheme))}}}
		if scheme+":"+schema.Kind == open.id {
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
// ones for archived, else the active ones (index:<kind> lists active records
// only, whatever the global archived toggle says). A sourced noun counts the
// records of its source.
func (a *App) nounCount(kind, scheme string) int {
	archived := scheme == routes.ArchivedName
	if recs, ok := a.externalRecords(kind); ok {
		n := 0
		for _, rec := range recs {
			if rec.IsArchived() == archived {
				n++
			}
		}
		return n
	}
	count := func(includeArchived bool) int {
		res, err := a.Store.Query(data.Query{Kind: kind, IncludeArchived: includeArchived, Limit: 1})
		if err != nil {
			a.fail("count "+kind, err)
		}
		return res.Total
	}
	if archived {
		return count(true) - count(false)
	}
	return count(false)
}

func (a *App) nounsPicked(id, scheme string) modal.Result {
	if what, ok := strings.CutPrefix(id, inspectPrefix); ok {
		return modal.Result{Handled: true, Close: true, CloseReason: modal.CloseSubmit,
			Emit: []core.Command{{ID: CmdInspectOpen, Args: map[string]any{"what": what}, Source: "nouns", Actor: User}}}
	}
	a.afterModal(func(st core.State) core.State { return a.openKindIndex(st, id, scheme) })
	return modal.Result{Handled: true, Close: true, CloseReason: modal.CloseSubmit}
}

// openKindIndex opens <scheme>:<kind> (no record to reveal).
func (a *App) openKindIndex(s core.State, kind, scheme string) core.State {
	return a.openNounIndex(a.dropModals(s), scheme+":"+kind, routeFocus{}, routes.Route{})
}

// nounsPickParams are the arguments nouns.pick (and route.open with
// pick=kinds) take to open a noun's page without the picker.
func nounsPickParams() []core.ParamSpec {
	return []core.ParamSpec{
		{Name: "kind", Type: core.ParamString, Description: "noun kind, or its singular or plural title (empty opens the picker)"},
		{Name: "view", Type: core.ParamString, Enum: []string{WorkTasksLayoutTable, WorkTasksLayoutTree, routes.ArchivedName},
			Description: "table or tree: the layout of a noun with a hierarchy; archived: its archived page"},
	}
}

// openNamedKindIndex opens <scheme>:<kind> for what the user typed (a kind,
// or its singular or plural title), in the given layout when the noun has a
// hierarchy. It is nouns.pick (route.open pick=kinds) with a "kind".
func (a *App) openNamedKindIndex(s core.State, name, view, scheme string) core.State {
	kind, ok := a.nounKind(name)
	if !ok {
		a.say("no noun %q · g n lists every noun", name)
		return s
	}
	hierarchical := a.schema(kind).EffectiveHierarchy() != nil
	if (view == WorkTasksLayoutTable || view == WorkTasksLayoutTree) && hierarchical && a.trees != nil {
		a.trees.layoutOverride[kind] = view
	}
	s = a.openKindIndex(s, kind, scheme)
	if view == WorkTasksLayoutTree && !hierarchical {
		a.say("%s has no hierarchy to display as a tree: showing its table", kind)
	}
	return s
}

// nounKind resolves what the user typed to a registered noun kind: the kind
// itself, or its singular or plural title in any case.
func (a *App) nounKind(name string) (string, bool) {
	if a.Store == nil {
		return "", false
	}
	schemas := a.Store.Registry().List()
	for _, schema := range schemas {
		if schema.Kind == name {
			return schema.Kind, true
		}
	}
	for _, schema := range schemas {
		if strings.EqualFold(schema.Kind, name) || strings.EqualFold(schema.Title, name) || strings.EqualFold(schema.Plural, name) {
			return schema.Kind, true
		}
	}
	return "", false
}

// indexView is the Index page of a noun around table tableID (a legacy
// space's or a page table's, such as index:<kind>), with the header
// "ui.nounIndexRichHeader" asks for.
func (a *App) indexView(schema data.Schema, tbl *table.Model, id, tableID string) ui.ViewNode {
	return views.IndexViewWith(schema, tbl, id, a.indexOptions(schema, tbl, tableID))
}

func (a *App) indexOptions(schema data.Schema, tbl *table.Model, tableID string) views.IndexOptions {
	if !a.cfg.Settings.Bool(SetNounIndexRichHeader, true) {
		return views.IndexOptions{}
	}
	opts := views.IndexOptions{
		RichHeader:    true,
		QuerySummary:  a.zeroFieldSpecs[tableID].FilterSummary(),
		Preset:        a.nav.activePreset[tableID],
		CustomColumns: a.customColumns(schema.Kind) != nil,
		Hierarchical:  a.isIndexTable(tableID) && schema.EffectiveHierarchy() != nil,
	}
	if opts.CustomColumns {
		opts.TotalColumns = len(a.tableKeys(tableID, tbl))
	}
	return opts
}
