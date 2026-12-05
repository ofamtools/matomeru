package app

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/traits"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/modal"
	"ofam.dev/ochazuke/widgets/picker"
)

// Global search (search.global, route.open with pick=records): one picker
// whose query line takes the store's query language (data.Store.SearchText:
// plain words, field clauses, #tags, related-record paths, counts, @sort)
// over the records of every noun, stored and served. The picker is
// host-matched (picker.QuerySource): each edit of the query line searches
// again, after search.global.delayMs and in the background in the live app,
// and a newer edit drops an older search. Rows are drawn the same way for
// every noun: the flag gutter, the record's title, its noun, and the
// properties that matched. enter opens the record at its default route.

const (
	CmdSearchGlobal     = "search.global"
	globalSearchModalID = "search.global"

	SetSearchGlobalIncludeArchived = "search.global.includeArchived"
	SetSearchGlobalLimit           = "search.global.limit"
	SetSearchGlobalCurrentProject  = "search.global.currentProject"
	SetSearchGlobalDelayMs         = "search.global.delayMs"
	SetSearchGlobalMultiline       = "search.global.multiline"

	// The options the search picker states (facts.options) and
	// modal.option.toggle turns on and off.
	globalSearchOptArchived = "includeArchived"
	globalSearchOptProject  = "currentProject"

	// The scope arg's values.
	globalSearchScopeProject = "project"
	globalSearchScopeAll     = "all"

	globalSearchPlaceholder = "words · kind:task,note · #tag · status:open · priority=P1 · updatedAt:7d · about.priority:P1 · about>2 · ( a | b ) · @sort:-updatedAt"
)

// globalSearchRequest is one search: the query line and the scope, copied so
// a background run reads nothing the UI goroutine changes.
type globalSearchRequest struct {
	text     string
	mode     traits.MatchMode
	archived bool
	limit    int      // 0: every match
	project  string   // root project task ID when narrowed to it, else ""
	kinds    []string // only these nouns (a saved query's), else every noun
}

// globalSearch is an open global search picker.
type globalSearch struct {
	a        *App
	pm       *picker.Model
	gen      atomic.Uint64
	query    string
	mode     traits.MatchMode
	archived bool
	inProj   bool
	project  string // the current project's root task ID ("" when none)
	route    string // the route enter opens a record at ("": its kind's default)
	limit    int
	kinds    []string // a saved query's nouns (empty: every noun)
	saved    string   // the saved query it started from, as kind:id ("" when none)
	delay    time.Duration
	pending  bool
	res      data.SearchResult
	err      error
}

// globalSearch opens the search picker (route.open pick=records). Args:
// query (the starting query), project (task:id the current-project scope
// narrows to; search.global passes $facts.currentProject), scope (project:
// start narrowed to the current project when there is one; all: every
// project; empty: the setting), openRoute (the route enter opens a record at),
// title (the picker's title), source (a saved query whose text and options
// the search starts from, search.query.open: its project is the same
// current-project scope, narrowed to that project; its openRoute and title
// stand in for missing args).
func (a *App) globalSearch(s core.State, c core.Command) core.StepResult {
	g := &globalSearch{
		a:        a,
		archived: a.settingBoolOr(SetSearchGlobalIncludeArchived, false),
		inProj:   a.settingBoolOr(SetSearchGlobalCurrentProject, false),
		limit:    a.settingIntOr(SetSearchGlobalLimit, 200),
		delay:    time.Duration(max(0, a.settingIntOr(SetSearchGlobalDelayMs, 120))) * time.Millisecond,
	}
	if id := refArgID(c, "project", data.KindTask); id != "" {
		g.project = a.Store.RootProjectID(id)
	}
	switch c.Arg("scope") {
	case globalSearchScopeProject:
		g.inProj = g.project != "" // no current project here: every project
	case globalSearchScopeAll:
		g.inProj = false
	}
	start, route, title := c.Arg("query"), c.Arg("openRoute"), c.Arg("title")
	if ref, text, opt, ok := a.savedSearchArg(c); ok {
		start = strings.TrimSpace(text + " " + start)
		g.archived, g.kinds, g.saved = opt.IncludeArchived, opt.Kinds, data.RefText(ref)
		if opt.Project != "" { // the saved project scope: one mechanism with scope=project
			g.inProj, g.project = true, opt.Project
		}
		route = firstNonEmpty(route, a.Store.SavedSearchValue(ref, "openRoute"))
		title = firstNonEmpty(title, a.Store.SavedSearchValue(ref, "title"))
	}
	g.route = route
	title = firstNonEmpty(title, "Search")
	pm := picker.New(title, nil)
	pm.MatchMode = a.matchMode()
	pm.Placeholder = globalSearchPlaceholder
	pm.Multiline = a.settingBoolOr(SetSearchGlobalMultiline, true) // shift+enter adds a line
	pm.Source = &picker.QuerySource{Changed: g.changed}
	g.pm = pm
	var mod *modal.PickerModal
	mod = a.newPickerModal(pm, modal.PickerOptions{
		ID:            globalSearchModalID,
		Scope:         globalSearchModalID,
		Title:         title,
		StartInFilter: true,
		WidthPct:      90,
		HeightPct:     82,
		PageSize:      12,
		Badges:        func(*picker.Model) []ui.Badge { return g.badges() },
		Facts: func(*picker.Model) map[string]any {
			return g.facts()
		},
		OnConfirm: func(picked picker.Item) modal.Result {
			if picked.Ref != nil {
				ref := *picked.Ref
				a.afterModal(func(st core.State) core.State { return a.jumpRoute(st, ref, g.route) })
			}
			return modal.Result{Handled: true, Close: true, CloseReason: modal.CloseSubmit}
		},
		OnCommand: func(_ *picker.Model, cmd core.Command) (modal.Result, bool) {
			if cmd.ID != modal.CmdOptionToggle {
				return modal.Result{}, false
			}
			status, ok := g.toggle(cmd.Arg("option"))
			if !ok {
				return modal.Result{}, false
			}
			return modal.Result{Handled: true, Mode: mod.Mode(), Status: status, SetStatus: true}, true
		},
	})
	pm.SetQuery(start) // the first search runs now, so the picker opens with rows
	a.say("type a query · enter open · esc then a archived · p current project · \" into a tab")
	return core.Next(a.pushModal(s, mod))
}

// savedSearchArg is the saved query the source arg names (any record whose
// noun's collection names a query field): its text and options.
func (a *App) savedSearchArg(c core.Command) (core.Ref, string, data.SearchOptions, bool) {
	refs, err := data.ParseRefs(c.Args["source"])
	if err != nil || len(refs) != 1 {
		return core.Ref{}, "", data.SearchOptions{}, false
	}
	text, opt, ok := a.Store.SavedSearch(refs[0])
	return refs[0], text, opt, ok
}

// facts are what the search picker states for its bindings: the options
// modal.option.toggle turns on and off, and what search.query.save keeps (the
// scope, the project as a ref, the nouns).
func (g *globalSearch) facts() map[string]any {
	project := ""
	if g.inProj && g.project != "" {
		project = data.RefText(core.Ref{Kind: data.KindTask, ID: g.project})
	}
	kinds := make([]any, 0, len(g.kinds))
	for _, k := range g.kinds {
		kinds = append(kinds, k)
	}
	return map[string]any{
		"options":         []any{globalSearchOptArchived, globalSearchOptProject},
		"querySavable":    true,
		"includeArchived": g.archived,
		"currentProject":  g.inProj,
		"searchProject":   project,
		"searchKinds":     kinds,
		"savedQuery":      g.saved,
		"searchRoute":     g.route,
		"searchTitle":     g.pm.Title,
	}
}

// settingIntOr is the int setting name, or def with no settings.
func (a *App) settingIntOr(name string, def int) int {
	if a == nil || a.cfg == nil || a.cfg.Settings == nil {
		return def
	}
	return a.cfg.Settings.Int(name, def)
}

// toggle turns one of the picker's options on or off and searches again.
func (g *globalSearch) toggle(option string) (string, bool) {
	var label string
	switch option {
	case globalSearchOptArchived:
		g.archived = !g.archived
		label = map[bool]string{true: "including archived records", false: "active records only"}[g.archived]
	case globalSearchOptProject:
		g.inProj = !g.inProj
		label = "every project"
		if g.inProj {
			label = "current project only"
			if g.project == "" {
				label += " (no current project here: nothing matches)"
			}
		}
	default:
		return "", false
	}
	g.search()
	return "search: " + label, true
}

// changed is the picker's QuerySource hook: the query line or match mode
// changed.
func (g *globalSearch) changed(query string, mode traits.MatchMode) {
	g.query, g.mode = query, mode
	g.search()
}

// request is the search the picker shows now.
func (g *globalSearch) request() globalSearchRequest {
	req := globalSearchRequest{text: g.query, mode: g.mode, archived: g.archived, limit: g.limit, kinds: g.kinds}
	if g.inProj {
		req.project = g.project
		if req.project == "" {
			req.project = "\x00" // narrowed to no project: nothing matches
		}
	}
	return req
}

// search runs the current request: at once outside the live app, else in
// the background after the delay, dropped when a newer edit came first.
func (g *globalSearch) search() {
	gen := g.gen.Add(1)
	req := g.request()
	if !g.a.opts.Live {
		res, err := g.a.runGlobalSearch(req)
		g.apply(res, err)
		return
	}
	g.pending = true
	delay := g.delay
	g.a.background(func(ctx context.Context) func(core.State) core.State {
		if delay > 0 {
			select {
			case <-time.After(delay):
			case <-ctx.Done():
				return nil
			}
		}
		if g.gen.Load() != gen {
			return nil
		}
		res, err := g.a.runGlobalSearch(req)
		return func(st core.State) core.State {
			if g.gen.Load() == gen {
				g.apply(res, err)
				g.a.viewMemo.gen++
			}
			return st
		}
	})
}

// apply shows a finished search: its rows, its count and its query problem.
func (g *globalSearch) apply(res data.SearchResult, err error) {
	hadProblem := g.err != nil || g.res.TextErr != ""
	g.pending, g.res, g.err = false, res, err
	g.pm.SetItems(g.a.globalSearchItems(res.Hits))
	g.pm.SetQueryErr(res.TextErr)
	switch {
	case err != nil:
		g.a.say("search: %v", err)
	case res.TextErr != "":
		g.a.say("search: %s (matched as text)", res.TextErr)
	case hadProblem:
		g.a.say("")
	}
}

// badges are the frame's status: the count, when the limit cut it, the
// scope, and a search still running.
func (g *globalSearch) badges() []ui.Badge {
	shown := len(g.res.Hits)
	noun := "results"
	if g.res.Total == 1 {
		noun = "result"
	}
	count := ui.Badge{Text: fmt.Sprintf("%d %s", g.res.Total, noun), Tone: "accent"}
	if g.res.Total > shown {
		count = ui.Badge{Text: fmt.Sprintf("%d of %d · limit %d", shown, g.res.Total, shown), Tone: "warning"}
	}
	badges := []ui.Badge{count}
	if g.saved != "" {
		badges = append(badges, ui.Badge{Text: "from " + g.saved, Tone: "info"})
	}
	if len(g.kinds) > 0 {
		badges = append(badges, ui.Badge{Text: strings.Join(g.kinds, ","), Tone: "info"})
	}
	if g.archived {
		badges = append(badges, ui.Badge{Text: "+archived", Tone: "warning"})
	}
	if g.inProj {
		badges = append(badges, ui.Badge{Text: "current project", Tone: "info"})
	}
	if g.pending {
		badges = append(badges, ui.Badge{Text: "searching…", Tone: "muted"})
	}
	if g.res.TextErr != "" {
		badges = append(badges, ui.Badge{Text: "query: " + g.res.TextErr, Tone: "error"})
	}
	if g.err != nil {
		badges = append(badges, ui.Badge{Text: "error: " + g.err.Error(), Tone: "error"})
	}
	return badges
}

// runGlobalSearch runs one request against the store. It reads only the
// store, so it may run off the UI goroutine.
func (a *App) runGlobalSearch(req globalSearchRequest) (data.SearchResult, error) {
	spec := a.Store.ParseSearch(req.text)
	if spec.Text.Mode == "" && req.mode != "" && req.mode != traits.MatchSubstring {
		spec.Text.Mode = req.mode
	}
	opt := data.SearchOptions{IncludeArchived: req.archived, Limit: req.limit, Project: req.project, Kinds: req.kinds}
	if req.limit <= 0 {
		opt.Limit = -1 // every match
	}
	return a.Store.Search(spec, opt)
}

// globalSearchItems are the picker rows of hits, the same for every noun:
// the flag gutter and title, the noun and how long ago it changed, and the
// properties that matched.
func (a *App) globalSearchItems(hits []data.SearchHit) []picker.Item {
	now := a.now()
	items := make([]picker.Item, 0, len(hits))
	for _, h := range hits {
		ref := h.Ref
		schema := a.schema(ref.Kind)
		noun := schema.Title
		if noun == "" {
			noun = ref.Kind
		}
		badges := []ui.Badge{{Text: noun, Tone: "accent"}}
		if rel := relativeTime(now, h.Record.UpdatedAt); rel != "" {
			badges = append(badges, ui.Badge{Text: rel, Tone: "muted"})
		}
		sub := ""
		if len(h.Matched) > 0 {
			sub = "matched " + strings.Join(h.Matched, ", ")
		}
		title := h.Title
		if title == "" {
			title = a.chipLabel(schema, h.Record) // the noun's empty-title rule, never a bare id
		}
		items = append(items, picker.Item{
			ID:       data.RefText(ref),
			Title:    title,
			Subtitle: sub,
			Ref:      &ref,
			Scope:    ref.Kind,
			Badges:   badges,
			Fields:   views.RecordValues(schema, h.Record),
			Data:     h,
		})
	}
	a.flagPickerItems(items)
	return items
}
