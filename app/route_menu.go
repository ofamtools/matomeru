package app

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"ofam.dev/matomeru/routes"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/modal"
	"ofam.dev/ochazuke/widgets/picker"
)

// Route menus (route.open pick=menu): a small picker of the routes that
// need no record (subjectKind menu, then app) of one group (routes data: defaults/routes/access.json, the user's
// routes.json), each with a one-letter key and, when the route names a
// count, how many active records it lists, read from the value tallies.
// The kinds menu (kinds.pick, ") is the group "access": pages, questions,
// and one route per context kind, generated from the contextKind values
// (a template route with each), so a kind a user's context_rules.json adds
// gets its row with no other change. A letter opens the route at once
// (a class row in the menu's scope runs route.open pick=menu key=<letter>);
// enter opens the focused one.

const (
	routePickMenu        = "menu"
	routeMenuModalID     = "routes.menu"
	routeMenuScope       = "routes.menu"
	routeMenuGroupAccess = "access"

	// SetRoutesMenuCounts turns the menu's counts on (read from the value
	// tallies when the menu opens; off: none are read).
	SetRoutesMenuCounts = "routes.menuCounts"
)

// routeMenuEntry is one route of a menu, its key and its count.
type routeMenuEntry struct {
	route   routes.Route
	key     string
	count   int
	counted bool
}

// routeMenu handles route.open pick=menu: with a key, it opens the group's
// route of that key; without, it opens the menu.
func (a *App) routeMenu(s core.State, c core.Command) core.StepResult {
	group := strings.TrimSpace(c.Arg("group"))
	if group == "" {
		group = routeMenuGroupAccess
	}
	if key := c.Arg("key"); key != "" {
		for _, e := range a.routeMenuEntries(group, a.menuChain(s)) {
			if e.key == key {
				return core.Next(a.openRoute(a.dropModals(s), routeContext{}, e.route))
			}
		}
		a.say("no %s route on %s", group, key)
		return core.Next(s)
	}
	if len(a.menuRoutes(group)) == 0 {
		a.say("no routes in the %s group (routes.json: \"group\": %q)", group, group)
		return core.Next(s)
	}
	pm := picker.New("Go to", nil)
	pm.Placeholder = "a letter opens its row · / filter · enter open"
	mod := a.newPickerModal(pm, modal.PickerOptions{
		ID:       routeMenuModalID,
		Scope:    routeMenuScope,
		Title:    "Go to",
		PageSize: 14,
		Facts:    func(*picker.Model) map[string]any { return map[string]any{"menuGroup": group} },
		OnConfirm: func(picked picker.Item) modal.Result {
			if e, ok := picked.Data.(routeMenuEntry); ok {
				a.afterModal(func(st core.State) core.State { return a.openRoute(st, routeContext{}, e.route) })
			}
			return modal.Result{Handled: true, Close: true, CloseReason: modal.CloseSubmit}
		},
	})
	next := a.pushModal(s, mod)
	// The keys are the letters the open menu's own context leaves to its
	// class row (a list trait's j and k stay motions).
	pm.SetItems(a.routeMenuItems(a.routeMenuEntries(group, a.menuChain(next))))
	return core.Next(next)
}

// menuChain is the context chain a key pressed in state s resolves with.
func (a *App) menuChain(s core.State) []core.ContextFrame {
	return ui.ContextChain(a.View(s), s.ActiveFrame().FocusID, a.appFacts(s))
}

// menuRoutes are the group's menu routes, then its app routes (template
// routes expanded against the values held now), by priority.
func (a *App) menuRoutes(group string) []routes.Route {
	var out []routes.Route
	set := a.loadedRouteSet().ExpandEach(a.routeEachValues)
	for _, r := range append(set.Of(routes.MenuKind), set.Of(routes.AppKind)...) {
		if r.Group == group {
			out = append(out, r)
		}
	}
	return out
}

// routeMenuEntries are the group's routes, each with its key (the letters a
// key pressed with chain leaves to the menu's class row) and its count.
func (a *App) routeMenuEntries(group string, chain []core.ContextFrame) []routeMenuEntry {
	var entries []routeMenuEntry
	for _, r := range a.menuRoutes(group) {
		entries = append(entries, routeMenuEntry{route: r})
	}
	a.assignMenuKeys(entries, chain)
	if a.settingBoolOr(SetRoutesMenuCounts, true) {
		a.countMenuEntries(entries)
	}
	return entries
}

// assignMenuKeys gives each entry its own key: its route's key when free,
// else the first free letter of its label, else of the alphabet. A letter
// is free when the menu's class row gets it (no explicit picker binding
// takes it) and no earlier entry has it.
func (a *App) assignMenuKeys(entries []routeMenuEntry, chain []core.ContextFrame) {
	taken := map[string]bool{}
	free := func(k string) bool { return k != "" && !taken[k] && a.menuKeyFree(k, chain) }
	for i := range entries {
		cands := menuKeyCandidates(entries[i].route)
		if j := slices.IndexFunc(cands, free); j >= 0 {
			entries[i].key = cands[j]
			taken[cands[j]] = true
		}
	}
}

// menuKeyCandidates are the keys a route may take, best first: its own
// key, the letters of its label, their capitals, then the alphabet.
func menuKeyCandidates(r routes.Route) []string {
	var cands []string
	if k := strings.TrimSpace(r.MenuKey); k != "" {
		cands = append(cands, k)
	}
	var letters []rune
	for _, c := range r.Title() {
		if unicode.IsLetter(c) && c < unicode.MaxASCII {
			letters = append(letters, unicode.ToLower(c))
		}
	}
	for r := 'a'; r <= 'z'; r++ {
		letters = append(letters, r)
	}
	for _, c := range letters {
		cands = append(cands, string(c))
	}
	for _, c := range letters {
		cands = append(cands, string(unicode.ToUpper(c)))
	}
	return cands
}

// menuKeyFree reports whether key, pressed with chain in a route menu,
// reaches the menu's class row (route.open pick=menu) rather than another
// binding.
func (a *App) menuKeyFree(key string, chain []core.ContextFrame) bool {
	if a.bind.Keymap == nil {
		return true
	}
	res := a.bind.Keymap.Resolve(core.KeyQuery{
		Chain: chain, Mode: ModePicker, Key: key, Text: key, Modal: routeMenuModalID,
	})
	return res.Command != nil && res.Command.ID == CmdRouteOpen && res.Command.Arg("pick") == routePickMenu
}

// countMenuEntries fills each entry's count from its route's count
// ("<kind>.<field>=<value>"): a value tally, one read per field.
func (a *App) countMenuEntries(entries []routeMenuEntry) {
	if a.Store == nil {
		return
	}
	read := map[string]map[string]int{}
	for i := range entries {
		path, value, ok := strings.Cut(entries[i].route.Count, "=")
		if !ok {
			continue
		}
		kind, field, ok := routes.SplitFieldPath(strings.TrimSpace(path))
		if !ok {
			continue
		}
		counts, seen := read[path]
		if !seen {
			var err error
			if counts, err = a.Store.ValueTallies(kind, field); err != nil {
				a.warn("count %s: %v", path, err)
			}
			read[path] = counts
		}
		entries[i].count, entries[i].counted = counts[strings.TrimSpace(value)], true
	}
}

// routeMenuItems are the menu's rows: the key, the label, the count, and
// the route's description.
func (a *App) routeMenuItems(entries []routeMenuEntry) []picker.Item {
	items := make([]picker.Item, 0, len(entries))
	for _, e := range entries {
		var badges []ui.Badge
		if e.key != "" {
			badges = append(badges, ui.Badge{Text: e.key, Tone: "accent"})
		}
		if e.counted {
			tone := "info"
			if e.count == 0 {
				tone = "muted"
			}
			badges = append(badges, ui.Badge{Text: fmt.Sprint(e.count), Tone: tone})
		}
		items = append(items, picker.Item{
			ID: e.route.Path, Title: e.route.Title(), Subtitle: e.route.Description,
			Badges: badges, Keywords: []string{e.route.Path, e.route.Notes}, Data: e,
			Fields: e.route.Fields(),
		})
	}
	return items
}

// routeEachValues are the values a template route stands for: the field's
// enum (its enumFrom source's values included, loaded first) and then every
// other value an active record holds (the value tallies), sorted.
func (a *App) routeEachValues(kind, field string) []string {
	if a.Store == nil {
		return nil
	}
	a.loadEnumSources()
	var out []string
	if schema, ok := a.Store.Registry().Get(kind); ok {
		if f, ok := schema.Field(field); ok {
			out = append(out, f.Enum...)
		}
	}
	held, err := a.Store.ValueTallies(kind, field)
	if err != nil {
		a.warn("values of %s.%s: %v", kind, field, err)
	}
	var extra []string
	for v := range held {
		if !slices.Contains(out, v) {
			extra = append(extra, v)
		}
	}
	slices.Sort(extra)
	return append(out, extra...)
}

// loadEnumSources fills the enumFrom sources the app loads lazily (the
// context kinds of the extraction rules), so a field's enum is whole.
func (a *App) loadEnumSources() {
	a.contextRules()
}
