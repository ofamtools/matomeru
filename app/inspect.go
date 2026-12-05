package app

import (
	"fmt"
	"slices"
	"strings"
	"text/tabwriter"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/triage"
	"ofam.dev/ochazuke/config"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/bindings"
	"ofam.dev/ochazuke/widgets/modal"
	"ofam.dev/ochazuke/widgets/picker"
)

// The registries the app runs on are things to look at, like any noun: the
// actions (every command, and the keys it is on) and the modes. They open
// from the palette ("inspect actions", "inspect modes"), from "g n", and
// from the command line (mtm inspect actions|bindings|modes|schemas|presentations).

// What can be inspected.
const (
	InspectActions  = "actions"
	InspectBindings = "bindings"
	InspectModes    = "modes"
	InspectSchemas  = "schemas"
	// InspectPresentations lists every noun's presentation forms as they
	// resolve (embedded defaults, catalog schemas, presentations.json).
	InspectPresentations = "presentations"
)

// InspectKinds lists what Inspect takes.
var InspectKinds = []string{InspectActions, InspectBindings, InspectModes, InspectSchemas, InspectPresentations}

const unboundBadge = "(unbound)"

// ActionInfo is one command and where it is bound.
type ActionInfo struct {
	ID          string           `json:"id"`
	Description string           `json:"description"`
	Namespace   string           `json:"namespace,omitempty"`
	Tags        []string         `json:"tags,omitempty"`
	Params      []core.ParamSpec `json:"params,omitempty"`
	// Keys are the bindings that run it: "j", or "picker: enter" outside the
	// normal mode, with "(scope)" after a binding of one scope.
	Keys []string `json:"keys"`
	// Mode is the primary mode where this action is bound (when bound).
	Mode string `json:"mode,omitempty"`
	// When is the guard expression that enables this action (when guarded).
	When string `json:"when,omitempty"`
	// CLI is the equivalent mtm CLI command when applicable.
	CLI string `json:"cli,omitempty"`
	// MCP is the equivalent MCP tool name when applicable.
	MCP string `json:"mcp,omitempty"`
	// Bound is false for an action no key reaches.
	Bound bool `json:"bound"`
	// Internal marks an action that only makes sense from its own key
	// (typing into a filter): the palette leaves it out.
	Internal bool `json:"internal,omitempty"`
}

// ModeInfo is one input mode.
type ModeInfo struct {
	Name        string `json:"name"`
	Base        string `json:"base,omitempty"`
	Passthrough bool   `json:"passthrough,omitempty"`
	// Bindings is how many bindings name the mode.
	Bindings int `json:"bindings"`
}

// bindingCommandLabel is what a binding row runs: its command, or "= T" for
// a key alias row (which has no command).
func bindingCommandLabel(b core.Binding) string {
	if b.As != "" {
		return "= " + b.As
	}
	return b.Command
}

func bindingKeys(b core.Binding) string {
	keys := strings.Join(b.Keys, " ")
	if keys == "" {
		keys = "‹" + b.Class + "›"
	}
	if b.Mode != "" && b.Mode != ModeNormal {
		keys = b.Mode + ": " + keys
	}
	if b.Scope != "" {
		keys += " (" + b.Scope + ")"
	}
	return keys
}

var actionCLIMap = map[string]string{
	"record.new":              "mtm <noun> create",
	"record.edit":             "mtm <noun> edit <id>",
	"record.inspect":          "mtm do record.inspect <kind:id>",
	"record.open":             "mtm <noun> get <id>",
	"record.star":             "mtm <noun> star <id>",
	"record.unstar":           "mtm <noun> unstar <id>",
	"record.archive":          "mtm <noun> archive <id>",
	"record.restore":          "mtm <noun> restore <id>",
	"record.snooze":           "mtm <noun> snooze <id>",
	"record.unsnooze":         "mtm <noun> unsnooze <id>",
	"record.prop.set":         "mtm <noun> prop set <id> --prop P --value V",
	"record.prop.clear":       "mtm <noun> prop clear <id> --prop P",
	"record.prop.toggle":      "mtm <noun> prop toggle <id> --prop P",
	"record.prop.cycle":       "mtm <noun> prop cycle <id> --prop P",
	"record.assign":           "mtm <noun> set <id> --field task=<task-id>",
	"record.retype":           "mtm <noun> retype <id> <new-kind>",
	"record.duplicate":        "mtm <noun> duplicate <id> [new-id]",
	"record.delete":           "mtm <noun> delete <id>",
	"store.undo":              "mtm undo",
	"store.redo":              "mtm redo",
	"app.about":               "mtm about",
	"bindings.open":           "mtm binding list",
	"settings.open":           "mtm config export",
	"inspect.open":            "mtm inspect actions",
	"daemon.reset":            "mtm daemon reset",
	"extension.refresh":       "mtm extension discover",
	"extension.run":           "mtm extension run <name> [args...]",
	"extension.setup":         "mtm extension run <name> setup",
	"extension.install":       "mtm extension install <name>",
	"extension.install.all":   "mtm extension install --all",
	"question.answer":         "mtm question answer <id> --answer \"...\"",
	"command.run":             "mtm command get <id>",
	"pane.associate":          "mtm pane set <id> --field task=<task-id>",
	"lane.show":               "mtm lane get <id>",
	"triage.rule.from-signal": "mtm rule create",
}

var actionMCPMap = map[string]string{
	"record.new":              "data.create",
	"record.edit":             "data.patch",
	"record.open":             "data.get",
	"record.star":             "data.star",
	"record.unstar":           "data.unstar",
	"record.archive":          "data.archive",
	"record.restore":          "data.restore",
	"record.snooze":           "data.snooze",
	"record.unsnooze":         "data.unsnooze",
	"record.prop.set":         "data.prop.set",
	"record.prop.clear":       "data.prop.set",
	"record.prop.toggle":      "data.prop.toggle",
	"record.prop.cycle":       "data.prop.cycle",
	"record.assign":           "data.patch",
	"record.retype":           "data.retype",
	"record.duplicate":        "data.duplicate",
	"store.undo":              "data.undo",
	"store.redo":              "data.redo",
	"question.answer":         "ui.ask",
	"command.run":             "data.suggest_command",
	"pane.associate":          "data.patch",
	"context.attach":          "data.relate",
	"project.context.attach":  "data.relate",
	"lane.show":               "lane.status",
	"triage.rule.from-signal": "triage.apply",
}

func actionNamespace(sp core.CommandSpec) string {
	if sp.Meta != nil {
		if ns, ok := sp.Meta["noun"].(string); ok && strings.TrimSpace(ns) != "" {
			return strings.TrimSpace(ns)
		}
		if kinds, ok := sp.Meta["kinds"].([]string); ok && len(kinds) == 1 && strings.TrimSpace(kinds[0]) != "" {
			return strings.TrimSpace(kinds[0])
		}
	}
	if ns, _, ok := strings.Cut(sp.ID, "."); ok && ns != "" {
		return ns
	}
	return sp.ID
}

// ActionRows returns the enriched action catalog rows for the given bindings and specs.
func ActionRows(rows []core.Binding, specs []core.CommandSpec) []ActionInfo {
	return ActionsOf(rows, specs)
}

// ActionsOf lists every command of the registry (core's and specs) with the
// bindings that run it, by ID.
func ActionsOf(rows []core.Binding, specs []core.CommandSpec) []ActionInfo {
	reg := core.DefaultRegistry()
	reg.Register(specs...)
	idx := newActionBindingIndex(rows)
	var out []ActionInfo
	for _, sp := range reg.List() {
		out = append(out, idx.info(sp))
	}
	slices.SortStableFunc(out, func(x, y ActionInfo) int { return strings.Compare(x.ID, y.ID) })
	return out
}

// actionBindingIndex holds what the binding rows say about each command ID.
type actionBindingIndex struct {
	keys        map[string][]string
	primaryMode map[string]string
	whenExprs   map[string][]string
}

func newActionBindingIndex(rows []core.Binding) actionBindingIndex {
	idx := actionBindingIndex{map[string][]string{}, map[string]string{}, map[string][]string{}}
	for _, b := range rows {
		if b.Command != "" && !b.Unbind {
			idx.addRow(b)
		}
	}
	idx.addAliasKeys(rows)
	return idx
}

func (idx actionBindingIndex) addKey(command, key string) {
	if !slices.Contains(idx.keys[command], key) {
		idx.keys[command] = append(idx.keys[command], key)
	}
}

func (idx actionBindingIndex) addRow(b core.Binding) {
	idx.addKey(b.Command, bindingKeys(b))
	m := b.Mode
	if m == "" {
		m = ModeNormal
	}
	if prev, ok := idx.primaryMode[b.Command]; !ok || (prev != ModeNormal && m == ModeNormal) {
		idx.primaryMode[b.Command] = m
	}
	if w := strings.TrimSpace(b.When); w != "" && !slices.Contains(idx.whenExprs[b.Command], w) {
		idx.whenExprs[b.Command] = append(idx.whenExprs[b.Command], w)
	}
}

// addAliasKeys lists an alias row's key on every action its target key
// reaches in the same mode and scope (an empty alias mode or scope matches
// any).
func (idx actionBindingIndex) addAliasKeys(rows []core.Binding) {
	for _, al := range rows {
		if al.As == "" || al.Unbind || len(al.Keys) != 1 {
			continue
		}
		for _, b := range rows {
			if aliasTargets(al, b) {
				idx.addKey(b.Command, bindingKeys(core.Binding{Keys: al.Keys, Mode: b.Mode, Scope: b.Scope}))
			}
		}
	}
}

func aliasTargets(al, b core.Binding) bool {
	if b.Command == "" || b.Unbind || len(b.Keys) != 1 || b.Keys[0] != al.As {
		return false
	}
	return (al.Mode == "" || al.Mode == b.Mode) && (al.Scope == "" || al.Scope == b.Scope)
}

// specMetaRaw returns the string meta key of sp, or "" when absent.
func specMetaRaw(sp core.CommandSpec, key string) string {
	v, _ := sp.Meta[key].(string)
	return v
}

// specMetaTrimmed is specMetaRaw trimmed.
func specMetaTrimmed(sp core.CommandSpec, key string) string {
	return strings.TrimSpace(specMetaRaw(sp, key))
}

// specMetaOr returns the meta key of sp when set, else fallback.
func specMetaOr(sp core.CommandSpec, key, fallback string) string {
	if v := specMetaRaw(sp, key); v != "" {
		return v
	}
	return fallback
}

func (idx actionBindingIndex) info(sp core.CommandSpec) ActionInfo {
	whenVal := specMetaTrimmed(sp, "when")
	if whenVal == "" && len(idx.whenExprs[sp.ID]) > 0 {
		whenVal = strings.Join(idx.whenExprs[sp.ID], " || ")
	}
	info := ActionInfo{
		ID:          sp.ID,
		Description: sp.Description,
		Namespace:   actionNamespace(sp),
		Tags:        sp.Tags,
		Params:      sp.Params,
		Keys:        idx.keys[sp.ID],
		Mode:        idx.primaryMode[sp.ID],
		When:        whenVal,
		CLI:         specMetaOr(sp, "cli", actionCLIMap[sp.ID]),
		MCP:         specMetaOr(sp, "mcp", actionMCPMap[sp.ID]),
		Internal:    internal(sp),
	}
	if info.Keys == nil {
		info.Keys = []string{}
	}
	info.Bound = len(info.Keys) > 0
	return info
}

// ModesOf lists the modes with how many bindings name each.
func ModesOf(modes []core.Mode, rows []core.Binding) []ModeInfo {
	out := make([]ModeInfo, len(modes))
	for i, m := range modes {
		out[i] = ModeInfo{Name: m.Name, Base: m.Base, Passthrough: m.Passthrough}
		for _, b := range rows {
			if b.Mode == m.Name && !b.Unbind {
				out[i].Bindings++
			}
		}
	}
	return out
}

// Inspect returns one of the registries as data: []ActionInfo for
// "actions", []core.Binding for "bindings" (the user's rows first, as the
// keymap reads them), []ModeInfo for "modes" and []data.Schema for
// "schemas". It reads the bindings of configDir ("" reads none).
func Inspect(what, configDir string) (any, error) {
	if !slices.Contains(InspectKinds, what) {
		return nil, fmt.Errorf("inspect %s: not one of %s", what, strings.Join(InspectKinds, ", "))
	}
	store, err := data.Open(":memory:")
	if err != nil {
		return nil, err
	}
	defer store.Close()
	a, err := New(store, Options{ConfigDir: configDir})
	if err != nil {
		return nil, err
	}
	defer a.Close()
	switch what {
	case InspectActions:
		return ActionsOf(a.bind.bindings, a.bind.specs), nil
	case InspectBindings:
		return a.bind.bindings, nil
	case InspectModes:
		return ModesOf(Modes(), a.bind.bindings), nil
	case InspectPresentations:
		return a.presentations().Effective(store.Registry().List()), nil
	}
	return store.Registry().List(), nil
}

// InspectText renders what Inspect returned as a table.
func InspectText(v any) string {
	var b strings.Builder
	tw := tabwriter.NewWriter(&b, 2, 8, 2, ' ', 0)
	switch rows := v.(type) {
	case []ActionInfo:
		fmt.Fprintln(tw, "ACTION\tKEYS\tDESCRIPTION")
		for _, r := range rows {
			keys := strings.Join(r.Keys, ", ")
			if !r.Bound {
				keys = unboundBadge
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\n", r.ID, keys, r.Description)
		}
	case []core.Binding:
		fmt.Fprintln(tw, "MODE\tSCOPE\tKEYS\tCOMMAND\tWHEN")
		for _, r := range rows {
			keys := strings.Join(r.Keys, " ")
			if keys == "" {
				keys = "‹" + r.Class + "›"
			}
			command := bindingCommandLabel(r)
			switch {
			case r.Layer != nil:
				command = "layer " + r.Layer.Name
			case r.Unbind:
				command = "(unbind)"
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", r.Mode, r.Scope, keys, command, r.When)
		}
	case []ModeInfo:
		fmt.Fprintln(tw, "MODE\tBASE\tPASSTHROUGH\tBINDINGS")
		for _, r := range rows {
			fmt.Fprintf(tw, "%s\t%s\t%v\t%d\n", r.Name, r.Base, r.Passthrough, r.Bindings)
		}
	case []data.Schema:
		fmt.Fprintln(tw, "KIND\tTITLE\tFIELDS\tSTATUS COLUMNS")
		for _, r := range rows {
			var fields, cols []string
			for _, f := range r.Fields {
				fields = append(fields, f.Name)
			}
			for _, c := range r.StatusColumns {
				cols = append(cols, c.Name)
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", r.Kind, r.Title, strings.Join(fields, " "), strings.Join(cols, " "))
		}
	case []data.NounPresentations:
		presentationsText(tw, rows)
	}
	tw.Flush()
	return b.String()
}

// --- the inspector overlay ----------------------------------------------------------

func (a *App) inspectItems(what string) []picker.Item {
	var items []picker.Item
	switch what {
	case InspectActions:
		for _, info := range ActionsOf(a.bind.bindings, a.bind.specs) {
			item := picker.Item{ID: info.ID, Title: info.ID, Subtitle: info.Description, Keywords: append(slices.Clone(info.Tags), info.Keys...)}
			if info.Bound {
				item.Badges = []ui.Badge{{Text: strings.Join(info.Keys, ", ")}}
			} else {
				item.Badges = []ui.Badge{{Text: unboundBadge, Tone: "warning"}}
				item.Keywords = append(item.Keywords, "unbound")
			}
			if info.Internal {
				item.Badges = append(item.Badges, ui.Badge{Text: "internal", Tone: "muted"})
			}
			items = append(items, item)
		}
	case InspectModes:
		for _, info := range ModesOf(Modes(), a.bind.bindings) {
			item := picker.Item{ID: info.Name, Title: info.Name, Subtitle: "its own keys only", Badges: []ui.Badge{{Text: fmt.Sprintf("%d bindings", info.Bindings)}}}
			if info.Base != "" {
				item.Subtitle = "base " + info.Base + ": its keys work here too"
				item.Badges = append(item.Badges, ui.Badge{Text: "base " + info.Base, Tone: "info"})
			}
			if info.Passthrough {
				item.Subtitle = "passthrough: unbound keys go to the focused widget"
				item.Badges = append(item.Badges, ui.Badge{Text: "passthrough", Tone: "accent"})
			}
			items = append(items, item)
		}
	}
	return items
}

// inspectOpen opens the inspector on a registry.
func (a *App) inspectOpen(s core.State, c core.Command) core.StepResult {
	what := c.Arg("what")
	if what != InspectActions && what != InspectModes {
		a.say("inspect %q: here it is actions or modes · mtm inspect also lists bindings and schemas", what)
		return core.Next(s)
	}
	pm := picker.New(strings.ToUpper(what[:1])+what[1:], a.inspectItems(what))
	var m *modal.PickerModal
	m = a.newPickerModal(pm, modal.PickerOptions{
		ID:         "inspect",
		Scope:      "inspect",
		Mode:       ModeInspect,
		FilterMode: ModePickerFilter,
		Title:      "Inspect " + what,
		WidthPct:   80,
		HeightPct:  80,
		PageSize:   12,
		Facts: func(*picker.Model) map[string]any {
			return map[string]any{"inspecting": what}
		},
		Badges: func(p *picker.Model) []ui.Badge {
			badges := []ui.Badge{{Text: fmt.Sprintf("%d of %d", len(p.Filtered()), len(p.Items))}}
			if p.Query != "" {
				badges = append(badges, ui.Badge{Text: "/" + p.Query, Tone: "accent"})
			}
			return badges
		},
		OnCommand: func(p *picker.Model, cmd core.Command) (modal.Result, bool) {
			switch cmd.ID {
			case CmdInspectFilter:
				p.Filtering = true
				return modal.Result{
					Handled:   true,
					Mode:      ModePickerFilter,
					Status:    "type to filter · enter keeps · esc returns",
					SetStatus: true,
				}, true
			case picker.CmdConfirm:
				// The inspector lists; enter only ends the typing of its filter.
				p.Filtering = false
				return modal.Result{
					Handled:   true,
					Mode:      ModeInspect,
					Status:    "",
					SetStatus: true,
				}, true
			case CmdInspectBind:
				item, ok := p.Focused()
				switch {
				case what != InspectActions:
					return modal.Result{Handled: true, Status: "only an action can be bound to a key", SetStatus: true}, true
				case !ok:
					return modal.Result{Handled: true, Status: "no action here to bind", SetStatus: true}, true
				default:
					a.bindAction(item.ID)
					selected := p.SelectedIdx
					m.SetItems(a.inspectItems(InspectActions))
					p.SelectedIdx = selected
					return modal.Result{Handled: true}, true
				}
			}
			return modal.Result{}, false
		},
	})
	if what == InspectActions {
		a.say("/ filters (try unbound) · a binds the action to a free key · esc closes")
	} else {
		a.say("/ filters · esc closes")
	}
	return core.Next(a.pushModal(a.dropModals(s), m))
}

// bindAction puts an action on the first key sequence nothing else uses in
// the normal mode, and saves it as one more row of bindings.json.
func (a *App) bindAction(id string) {
	keys, ok := bindings.FindFreeBinding(Modes(), a.bind.bindings, "", ModeNormal, false, nil)
	if !ok {
		a.say("no free key was found for %s · B edits the bindings", id)
		return
	}
	row := core.Binding{Mode: ModeNormal, Keys: keys, Command: id, Hint: id}
	if d := config.CheckBindings(Modes(), []core.Binding{row}, a.bind.specs...); slices.ContainsFunc(d, func(x config.BindingDiagnostic) bool { return x.Severity == config.SevError }) {
		a.say("%s cannot be bound: %s", id, d[0].Message)
		return
	}
	a.bind.userBindings = append(a.bind.userBindings, row)
	a.bind.bindings = config.MergeBindings(a.baseBindings(), a.bind.userBindings)
	what := fmt.Sprintf("bound %s to %s", id, strings.Join(keys, " "))
	if err := a.rebuildKeymap(); err != nil {
		what += " · " + err.Error()
	}
	a.bind.bindEd = nil // the binding editor reads the rows again when it opens
	saved, err := a.writeConfig(bindingsFileName, a.bind.userBindings)
	switch {
	case err != nil:
		a.fail("save bindings", err)
	case saved:
		a.say("%s · live · saved to %s", what, bindingsFileName)
	default:
		a.say("%s · live for this session", what)
	}
}

// --- a triage rule from a signal ----------------------------------------------------

// ruleFromSignal opens a short form for a triage rule drafted from the
// focused signal. Sending it creates the rule and runs every rule over the
// signals still unreviewed, so the ones like this one are cleaned up at once.
func (a *App) ruleFromSignal(s core.State, c core.Command) core.StepResult {
	ref, ok := a.subject(s, c)
	if !ok || ref.Kind != data.KindSignal {
		a.say("no signal here to make a rule from")
		return core.Next(s)
	}
	sig, err := a.Store.Get(ref)
	if err != nil {
		a.fail("rule", err)
		return core.Next(s)
	}
	draft := triage.DraftRuleFromSignal(*sig)
	specs := []core.ParamSpec{
		{Name: "when", Type: core.ParamString, Required: true, Description: "which signals: an expression over source, author, eventKind, container, title"},
		{Name: "action", Type: core.ParamString, Enum: data.TriageActions, Description: "what to do with them"},
		{Name: "actionValue", Type: core.ParamString, Description: "the tag, the task ID, or how long to snooze (24h)"},
	}
	title := data.Text(draft["title"])
	next := a.openLaunch(s, "Rule from "+a.title(ref), "make the rule and apply it", specs, draft, func(s core.State, v map[string]any) (core.State, bool) {
		fields := map[string]any{"title": title, "when": data.Text(v["when"]), "action": data.Text(v["action"]),
			"actionValue": data.Text(v["actionValue"]), "priority": 0, "enabled": true}
		if fields["action"] == "" {
			fields["action"] = data.ActionMarkNoise
		}
		rule, _, err := a.Store.Create(data.CreateInput{Kind: data.KindTriageRule, Fields: fields}, User)
		if err != nil {
			a.fail("create rule", err)
			return s, false
		}
		res, err := triage.ApplyAll(a.Store, triageActor)
		if err != nil {
			a.fail("apply rules", err)
			return s, true
		}
		msg := fmt.Sprintf("rule %q made · %d of %d unreviewed signals cleaned up", rule.Text("title"), res.Matched, res.Evaluated)
		if len(res.Problems) > 0 {
			msg += " · " + res.Problems[0]
		}
		a.say("%s", msg)
		return s, true
	})
	a.say("i types · h/l choose the action · ctrl+s makes the rule and applies it")
	return core.Next(next)
}

// triageActor is who a rule's actions are written as: the rule is the
// owner's, what it does to signals is the rule's.
var triageActor = core.Actor{Kind: "system", ID: "mtm.triage", Label: "triage"}
