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

	// routeArgNoRecord is the status line route.open says when it has no
	// record to jump from (an alias's own message, e.g. no pinned agent).
	routeArgNoRecord = "noRecord"

	// factHasRef is true when the focus has a record (a subject) to jump from.
	factHasRef = "hasRef"

	SetRoutesArchivedFallback   = "routes.archivedFallback"
	SetRoutesRevealClearsFilter = "routes.revealClearsFilter"
	SetRoutesJumpStatusLine     = "routes.jumpStatusLine"
	setRoutesDefaultPrefix      = "routes.default."
)

// routeState is the router's state: the loaded routes and the page params a
// route wrote for each page (R1's transitional page-params store).
type routeState struct {
	set        *routes.Set
	pageParams map[string]map[string]string
	aliases    map[string]routes.Verb
}

// factPinnedPane is the active pinned agent pane's ref ("" when none): the
// ref pane.jumpPinned (defaults/verbs) opens.
const factPinnedPane = "pinnedPane"

// routeOpenIDs lists route.open and every alias of it (a composed verb in
// defaults/verbs that runs one route.open step, e.g. nouns.pick and
// pane.jumpPinned): each is registered as route.open under its own name.
func (a *App) routeOpenIDs() []string {
	verbs, err := routes.Aliases()
	if err != nil {
		a.warn("verbs: %v", err)
	}
	a.nav.routing.aliases = map[string]routes.Verb{}
	ids := []string{CmdRouteOpen}
	for _, v := range verbs {
		a.nav.routing.aliases[v.ID] = v
		ids = append(ids, v.ID)
	}
	return ids
}

// pinnedPaneFact is factPinnedPane's value.
func (a *App) pinnedPaneFact() string {
	if pane, _, _ := a.activePinnedPane(); pane != nil {
		return data.RefText(pane.Ref())
	}
	return ""
}

func routeSettingSpecs() []core.ParamSpec {
	flag := func(name string, def bool, desc string) core.ParamSpec {
		return core.ParamSpec{Name: name, Type: core.ParamBool, Default: def, Description: desc}
	}
	return []core.ParamSpec{
		flag(SetRoutesArchivedFallback, true, "@ on an archived record whose start route's guard fails tries the archived route before show, when that route declares no fallback (off: straight to show)"),
		flag(SetRoutesRevealClearsFilter, true, "a route that selects a record hidden by a list filter clears the filter (off: the filter stays and the status line says so)"),
		flag(SetRoutesJumpStatusLine, true, "after @ or g @, the status line says which route opened and which routes were skipped and why"),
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

// clearPageParam drops one param a route wrote for a page once the page has
// applied it.
func (a *App) clearPageParam(pageID, key string) {
	params := a.nav.routing.pageParams[pageID]
	delete(params, key)
	if len(params) == 0 {
		delete(a.nav.routing.pageParams, pageID)
	}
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
	if alias, ok := a.nav.routing.aliases[c.ID]; ok {
		var facts map[string]any
		if a.Shell != nil && a.Shell.AppFacts != nil {
			facts = a.Shell.AppFacts(s)
		}
		c.Args = routes.AliasArgs(alias, facts, c.Args)
	}
	pick := c.Arg("pick")
	if pick == routePickKinds || namesKindOnly(c) {
		return a.nounsPick(s, c)
	}
	if r, ok := a.appRoute(c); ok {
		return core.Next(a.openRoute(a.dropModals(s), routeContext{}, r))
	}
	ref, ok := a.routeSubject(s, c)
	if !ok {
		if msg := c.Arg(routeArgNoRecord); msg != "" {
			a.say("%s", msg)
		} else {
			a.say("%s: no record to jump from (pass ref=kind:id)", c.ID)
		}
		return core.Next(s)
	}
	if pick == routePickRoutes {
		return core.Next(a.routePick(s, ref))
	}
	return core.Next(a.jumpRoute(s, ref, c.Arg("route")))
}

// namesKindOnly reports a route.open that names a noun "kind" and no
// record ref: it opens that noun's page as pick=kinds with a kind does.
func namesKindOnly(c core.Command) bool {
	_, hasRef := c.Args["ref"]
	return !hasRef && strings.TrimSpace(c.Arg("kind")) != ""
}

// appRoute is the app route (a page that needs no record) the command names
// with its route arg, when it gives no ref.
func (a *App) appRoute(c core.Command) (routes.Route, bool) {
	if _, given := c.Args["ref"]; given {
		return routes.Route{}, false
	}
	return a.routeSet().Find(routes.AppKind, c.Arg("route"))
}

// routeSubject is the record to jump from: the ref argument (kind:id or
// mtm://kind/id), else the focused record.
// A ref argument that is given but empty (an alias whose fact is unset, such
// as no pinned pane) names no record: it never falls back to the focus.
func (a *App) routeSubject(s core.State, c core.Command) (core.Ref, bool) {
	if raw, given := c.Args["ref"]; given {
		return parseHintRecordRef(strings.TrimSpace(fmt.Sprint(raw)))
	}
	return a.subject(s, c)
}

// routeContext is everything a route is resolved and expanded against.
type routeContext struct {
	rec    data.Record
	subj   routes.Subject
	facts  map[string]any
	routes []routes.Route
}

func (a *App) routeContext(ref core.Ref) (routeContext, error) {
	_ = a.ensureShadow(ref)
	rec, err := a.Store.Get(ref)
	if err != nil {
		return routeContext{}, err
	}
	projectID := a.recordRootProjectID(*rec)
	rc := routeContext{rec: *rec, subj: routes.Subject{Rec: *rec, ProjectID: projectID, ProjectFocusRefused: a.focusAccess(projectID).Locked,
		Settings: a.settingsMap(), Related: a.routeRelated(ref)}}
	rc.facts = routes.RecordFacts(a.schema(rec.Kind), rc.subj)
	rc.routes = a.routeSet().For(rec.Kind)
	return rc, nil
}

// routeRelated lists, per relation kind, the stored and unarchived records
// ref relates to (its outgoing relations, any kind), in relation order.
func (a *App) routeRelated(ref core.Ref) map[string][]core.Ref {
	rels, err := a.Store.Related(ref, "", data.Outgoing)
	if err != nil {
		return nil
	}
	out := map[string][]core.Ref{}
	for _, rel := range rels {
		if other, err := a.Store.Get(rel.To); err == nil && !other.IsArchived() {
			out[rel.Kind] = append(out[rel.Kind], rel.To)
		}
	}
	return out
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
	res := routes.Resolve(rc.routes, rc.facts, want, a.defaultRouteOverride(rc.rec.Kind), a.settingBool(SetRoutesArchivedFallback))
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

// actOnRoute opens ref to act on it: at its kind's actDefault route (route
// data), else at its default route.
func (a *App) actOnRoute(s core.State, ref core.Ref) core.State {
	return a.jumpRoute(s, ref, routes.ActDefaultName(a.routeSet().For(ref.Kind)))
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
// target with no known scheme is a page id (a space, a project tab, a page),
// opened and then revealed at the route's focus.
type routePageOpener func(a *App, s core.State, rest string, focus routeFocus, r routes.Route) core.State

var routePageOpeners = map[string]routePageOpener{
	"show": func(a *App, s core.State, rest string, _ routeFocus, _ routes.Route) core.State {
		return a.openRouteShow(s, rest)
	},
	"page": func(a *App, s core.State, rest string, focus routeFocus, r routes.Route) core.State {
		return a.revealRoute(a.jumpToPage(s, rest), focus, r)
	},
	"panes": openRoutePane,
	routeSchemeIndex: func(a *App, s core.State, rest string, focus routeFocus, r routes.Route) core.State {
		return a.openRouteIndex(s, routeSchemeIndex, rest, focus, r)
	},
	routes.ArchivedName: func(a *App, s core.State, rest string, focus routeFocus, r routes.Route) core.State {
		return a.openRouteIndex(s, routes.ArchivedName, rest, focus, r)
	},
	routeSchemeVerb: openRouteVerb,
}

// routeSchemeVerb is the scheme of a route whose page a verb opens (a modal,
// an overlay, a space with its own opener): verb:<id>, with the route's
// pageParams as the verb's args.
const routeSchemeVerb = "verb"

func openRouteVerb(a *App, s core.State, verb string, _ routeFocus, _ routes.Route) core.State {
	target := routeSchemeVerb + ":" + verb
	args := map[string]any{}
	for k, v := range a.PageParams(target) {
		args[k] = v
	}
	a.setPageParams(target, nil)
	return a.dispatchCustomVerb(s, verb, args)
}

func (a *App) openRoute(s core.State, rc routeContext, r routes.Route) core.State {
	target := routes.Expand(r.PageTemplate, rc.subj)
	focus := routeFocus{text: strings.TrimSpace(routes.Expand(r.FocusRef, rc.subj)), ref: rc.rec.Ref(), title: a.title(rc.rec.Ref())}
	if ref, ok := parseHintRecordRef(focus.text); ok {
		focus.ref, focus.isRef = ref, true
	}
	a.setPageParams(target, routes.ExpandParams(r.PageParams, rc.subj))
	scheme, rest, _ := strings.Cut(target, ":")
	if open := routePageOpeners[scheme]; open != nil {
		return a.applyRouteMode(open(a, s, rest, focus, r), focus, r)
	}
	if target == "" {
		return a.show(s, rc.rec.Ref())
	}
	return a.applyRouteMode(a.revealRoute(a.openSpace(s, target), focus, r), focus, r)
}

// routeModes are what a route's mode does once its page is open and its
// focus revealed (normal, or no mode, leaves it there). The route data says
// which mode a kind's route uses; nothing here checks a kind.
var routeModes = map[string]func(a *App, s core.State, f routeFocus) core.State{
	"screen": func(a *App, s core.State, f routeFocus) core.State { return a.openRouteScreen(s, f.ref, false) },
	"live":   func(a *App, s core.State, f routeFocus) core.State { return a.openRouteScreen(s, f.ref, true) },
	"page":   func(a *App, s core.State, f routeFocus) core.State { return a.focusOpenedPage(s, f.ref.ID) },
}

func (a *App) applyRouteMode(s core.State, f routeFocus, r routes.Route) core.State {
	if apply := routeModes[r.Mode]; apply != nil {
		return apply(a, s, f)
	}
	return s
}

// openRouteScreen opens the revealed record's screen where the page shows
// it: inline in the open Project Portal (projects.childPaneView), returning
// to the focus the reveal left, else on the Panes page. live attaches its
// terminal.
func (a *App) openRouteScreen(s core.State, ref core.Ref, live bool) core.State {
	if projKey := a.activeProjectWorkspaceKey(s); projKey != "" && a.projectChildPaneViewEnabled() {
		return a.openProjectChildPaneInPlace(s, projKey, ref.ID, s.ActiveFrame().FocusID, live)
	}
	return a.jumpToPane(withMode(s, ModeNormal), ref.ID, live)
}

func (a *App) openRouteShow(s core.State, rest string) core.State {
	ref, ok := parseHintRecordRef(rest)
	if !ok {
		a.say("route: %q is not a record ref", rest)
		return s
	}
	return a.show(s, ref)
}

// openRoutePane selects the pane named by the focus (the subject when the
// focus names no record) on the Panes page; the route's mode opens or
// attaches its screen.
func openRoutePane(a *App, s core.State, _ string, focus routeFocus, _ routes.Route) core.State {
	return a.jumpToPane(withMode(s, ModeNormal), focus.ref.ID, false)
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
		Subtitle: routes.Expand(r.PageTemplate, rc.subj),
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
