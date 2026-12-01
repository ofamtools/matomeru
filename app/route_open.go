package app

import (
	"fmt"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/routes"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/modal"
	"ofam.dev/ochazuke/widgets/picker"
)

// route.open is the one navigation primitive: every "go to this record"
// resolves a route record (routes/, defaults/routes/*.json, the user's
// routes.json) and opens the page it names. Which route a kind uses is data:
// the routes.default.<kind> setting, then the kind's isDefault route, then
// show. Nothing here branches on a noun kind.
const (
	CmdRouteOpen = "route.open"

	routePickRoutes = "routes"
	routePickKinds  = "kinds"
	routesModalID   = "routes"

	// factHasRef is true when the focus has a record (a subject) to jump from.
	factHasRef = "hasRef"

	SetRoutesArchivedFallback   = "routes.archivedFallback"
	SetRoutesRevealClearsFilter = "routes.revealClearsFilter"
	SetRoutesJumpStatusLine     = "routes.jumpStatusLine"
	SetNounIndexDynamic         = "ui.nounIndexDynamic"
	setRoutesDefaultPrefix      = "routes.default."
)

// routeState is the router's state: the loaded routes and the page params a
// route wrote for each page (R1's transitional page-params store).
type routeState struct {
	set        *routes.Set
	pageParams map[string]map[string]string
}

func routeSettingSpecs() []core.ParamSpec {
	flag := func(name string, def bool, desc string) core.ParamSpec {
		return core.ParamSpec{Name: name, Type: core.ParamBool, Default: def, Description: desc}
	}
	return []core.ParamSpec{
		flag(SetRoutesArchivedFallback, true, "@ on an archived record whose start route's guard fails tries the archived route before show, when that route declares no fallback (off: straight to show)"),
		flag(SetRoutesRevealClearsFilter, true, "a route that selects a record hidden by a list filter clears the filter (off: the filter stays and the status line says so)"),
		flag(SetRoutesJumpStatusLine, true, "after @ or g @, the status line says which route opened and which routes were skipped and why"),
		flag(SetNounIndexDynamic, true, "g n opens a per-noun Dynamic Noun Index page (off: the legacy index inside 2 Work); until that page ships both open the legacy index"),
	}
}

// routeSet is the loaded routes, read once from the embedded defaults and the
// user's routes.json.
func (a *App) routeSet() routes.Set {
	if a.nav.routing.set == nil {
		set, err := routes.Load(a.opts.ConfigDir)
		if err != nil {
			a.warn("routes: %v", err)
		}
		a.nav.routing.set = &set
	}
	return *a.nav.routing.set
}

// PageParams returns the params a route wrote for a page (nil when none).
func (a *App) PageParams(pageID string) map[string]string {
	return a.nav.routing.pageParams[pageID]
}

func (a *App) setPageParams(pageID string, params map[string]string) {
	if a.nav.routing.pageParams == nil {
		a.nav.routing.pageParams = map[string]map[string]string{}
	}
	if len(params) == 0 {
		delete(a.nav.routing.pageParams, pageID)
		return
	}
	a.nav.routing.pageParams[pageID] = params
}

// hasRefFact reads the last drawn view (facts are read while drawing, so
// drawing again here would recurse): true when the focus has a subject.
func (a *App) hasRefFact(s core.State) bool {
	for _, f := range ui.ContextChain(a.viewMemo.memo, s.ActiveFrame().FocusID, nil) {
		if f.Subject != nil && f.Subject.ID != "" {
			return true
		}
	}
	return false
}

func (a *App) settingBool(key string) bool {
	return a.cfg == nil || a.cfg.Settings == nil || a.cfg.Settings.Bool(key, true)
}

func (a *App) settingsMap() map[string]any {
	if a.cfg == nil || a.cfg.Settings == nil {
		return nil
	}
	return a.cfg.Settings.Merged()
}

// routeOpen handles route.open (and nouns.pick, its pick=kinds form).
func (a *App) routeOpen(s core.State, c core.Command) core.StepResult {
	pick := c.Arg("pick")
	if c.ID == CmdNounsPick || pick == routePickKinds {
		return a.nounsPick(s, c)
	}
	ref, ok := a.routeSubject(s, c)
	if !ok {
		a.say("route.open: no record to jump from (pass ref=kind:id)")
		return core.Next(s)
	}
	if pick == routePickRoutes {
		return core.Next(a.routePick(s, ref))
	}
	return core.Next(a.jumpRoute(s, ref, c.Arg("route")))
}

// routeSubject is the record to jump from: the ref argument (kind:id or
// mtm://kind/id), else the focused record.
func (a *App) routeSubject(s core.State, c core.Command) (core.Ref, bool) {
	if raw := strings.TrimSpace(c.Arg("ref")); raw != "" {
		return parseHintRecordRef(raw)
	}
	return a.subject(s, c)
}

// routeContext is everything a route is resolved and expanded against.
type routeContext struct {
	rec       data.Record
	projectID string
	settings  map[string]any
	facts     map[string]any
	routes    []routes.Route
}

func (a *App) routeContext(ref core.Ref) (routeContext, error) {
	_ = a.ensureShadow(ref)
	rec, err := a.Store.Get(ref)
	if err != nil {
		return routeContext{}, err
	}
	rc := routeContext{rec: *rec, projectID: a.recordRootProjectID(*rec), settings: a.settingsMap()}
	rc.facts = routes.RecordFacts(a.schema(rec.Kind), rc.rec, rc.projectID, rc.settings)
	rc.routes = a.routeSet().For(rec.Kind)
	return rc, nil
}

func (a *App) defaultRouteOverride(kind string) string {
	if a.cfg == nil || a.cfg.Settings == nil {
		return ""
	}
	return a.cfg.Settings.String(setRoutesDefaultPrefix+kind, "")
}

// jumpRoute opens ref at the route named want (empty: the kind's default),
// following the fallback chain when a guard fails. It never refuses.
func (a *App) jumpRoute(s core.State, ref core.Ref, want string) core.State {
	rc, err := a.routeContext(ref)
	if err != nil {
		a.fail("open "+data.RefText(ref), err)
		return s
	}
	res := routes.Resolve(rc.routes, rc.rec, rc.facts, want, a.defaultRouteOverride(rc.rec.Kind), a.settingBool(SetRoutesArchivedFallback))
	if !res.OK {
		return a.show(s, ref)
	}
	from := a.currentJump(s)
	next := a.openRoute(a.dropModals(s), rc, res.Route)
	a.recordRouteJump(from, a.currentJump(next))
	if a.settingBool(SetRoutesJumpStatusLine) {
		a.say("%s", routeStatusLine(a.title(ref), res))
	}
	return next
}

// recordRouteJump records the jump unless the page opener already did.
func (a *App) recordRouteJump(from, to jumpEntry) {
	if n := a.nav.jumpPos; n >= 0 && n < len(a.nav.jumps) && sameJumpLocation(a.nav.jumps[n], to) {
		return
	}
	a.recordJump(from, to)
}

func routeStatusLine(title string, res routes.Resolution) string {
	line := fmt.Sprintf("%s → %s", title, res.Route.Title())
	if skipped := res.Skipped(); len(skipped) > 0 {
		line += " · skipped " + strings.Join(skipped, ", ")
	}
	if res.Forced {
		line += " · no route's guard held"
	}
	return line
}

// routePageOpener opens an expanded page target. The scheme is the part of
// the target before its first ':' (show:kind:id, page:id, index:kind); a
// target with no known scheme is a page id (a space, a project tab, a page).
type routePageOpener func(a *App, s core.State, rest string, focus core.Ref, r routes.Route) core.State

var routePageOpeners = map[string]routePageOpener{
	"show": func(a *App, s core.State, rest string, _ core.Ref, _ routes.Route) core.State {
		return a.openRouteShow(s, rest)
	},
	"page": func(a *App, s core.State, rest string, _ core.Ref, _ routes.Route) core.State {
		return a.jumpToPage(s, rest)
	},
	"panes": openRoutePane,
	"index": func(a *App, s core.State, rest string, focus core.Ref, _ routes.Route) core.State {
		return a.openRouteIndex(s, rest, focus, false)
	},
	"archived": func(a *App, s core.State, rest string, focus core.Ref, _ routes.Route) core.State {
		return a.openRouteIndex(s, rest, focus, true)
	},
}

func (a *App) openRoute(s core.State, rc routeContext, r routes.Route) core.State {
	target := routes.Expand(r.PageTemplate, rc.rec, rc.projectID, rc.settings)
	focus, ok := parseHintRecordRef(routes.Expand(r.FocusRef, rc.rec, rc.projectID, rc.settings))
	if !ok {
		focus = rc.rec.Ref()
	}
	a.setPageParams(target, routes.ExpandParams(r.PageParams, rc.rec, rc.projectID, rc.settings))
	scheme, rest, _ := strings.Cut(target, ":")
	if open := routePageOpeners[scheme]; open != nil {
		return open(a, s, rest, focus, r)
	}
	if target == "" {
		return a.show(s, rc.rec.Ref())
	}
	return a.openSpace(s, target)
}

func (a *App) openRouteShow(s core.State, rest string) core.State {
	ref, ok := parseHintRecordRef(rest)
	if !ok {
		a.say("route: %q is not a record ref", rest)
		return s
	}
	return a.show(s, ref)
}

func openRoutePane(a *App, s core.State, _ string, focus core.Ref, r routes.Route) core.State {
	return a.jumpToPane(withMode(s, ModeNormal), focus.ID, r.Mode == "live")
}

// openRouteIndex opens a noun's index with the focused record selected. R1
// opens the legacy index in Work (archived records shown for the archived
// route); the Dynamic Noun Index pages replace it in R3.
func (a *App) openRouteIndex(s core.State, kind string, focus core.Ref, archived bool) core.State {
	if archived && !a.nav.showArchived {
		a.nav.showArchived = true
	}
	next := a.browse(s, kind)
	tbl := a.records(workTable, a.workKind())
	id := data.RefText(focus)
	if selectRow(tbl, id) {
		return next
	}
	if a.settingBool(SetRoutesRevealClearsFilter) {
		tbl.Query = ""
		if selectRow(tbl, id) {
			return next
		}
	}
	a.say("%s is not on this page", a.title(focus))
	return next
}

// routePick lists every route for the record's kind (its own and the "*"
// ones) by priority, marking the default, whether each guard holds and where
// it comes from. Choosing one whose guard fails runs its fallback chain.
func (a *App) routePick(s core.State, ref core.Ref) core.State {
	rc, err := a.routeContext(ref)
	if err != nil {
		a.fail("routes for "+data.RefText(ref), err)
		return s
	}
	def := routes.DefaultName(rc.routes, a.defaultRouteOverride(rc.rec.Kind))
	var items []picker.Item
	for _, r := range rc.routes {
		items = append(items, a.routePickItem(rc, r, def))
	}
	pm := picker.New("Jump to · "+a.title(ref), items)
	pm.Placeholder = "every route for " + rc.rec.Kind + ": a failing guard runs its fallback"
	m := a.newPickerModal(pm, modal.PickerOptions{
		ID:       routesModalID,
		PageSize: 10,
		OnConfirm: func(picked picker.Item) modal.Result {
			a.afterModal(func(st core.State) core.State { return a.jumpRoute(st, ref, picked.ID) })
			return modal.Result{Handled: true, Close: true, CloseReason: modal.CloseSubmit}
		},
	})
	return a.pushModal(s, m)
}

func (a *App) routePickItem(rc routeContext, r routes.Route, def string) picker.Item {
	item := picker.Item{
		ID:       r.Path,
		Title:    r.Title(),
		Subtitle: routes.Expand(r.PageTemplate, rc.rec, rc.projectID, rc.settings),
		Keywords: []string{r.Name, r.Path, r.Source},
	}
	if r.Matches(def) {
		item.Badges = append(item.Badges, ui.Badge{Text: "default", Tone: "accent"})
	}
	passed, err := routes.Guard(r.When, rc.facts)
	switch {
	case err != nil:
		item.Badges = append(item.Badges, ui.Badge{Text: "⊘ " + r.When + ": " + err.Error(), Tone: "muted"})
	case passed:
		item.Badges = append(item.Badges, ui.Badge{Text: "✓", Tone: "success"})
	default:
		item.Badges = append(item.Badges, ui.Badge{Text: "⊘ " + r.When, Tone: "muted"})
	}
	item.Badges = append(item.Badges, ui.Badge{Text: r.Source, Tone: "info"})
	return item
}
