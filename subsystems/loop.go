package subsystems

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/subsystems/actions"
	"ofam.dev/matomeru/subsystems/aitools"
	"ofam.dev/matomeru/subsystems/catalog"
	"ofam.dev/matomeru/subsystems/config"
	"ofam.dev/matomeru/subsystems/decks"
	"ofam.dev/matomeru/subsystems/events"
	"ofam.dev/matomeru/subsystems/filesystem"
	"ofam.dev/matomeru/subsystems/messaging"
	"ofam.dev/matomeru/subsystems/navigation"
	"ofam.dev/matomeru/subsystems/records"
	"ofam.dev/matomeru/subsystems/registry"
	"ofam.dev/matomeru/subsystems/rendering"
	"ofam.dev/matomeru/subsystems/serving"
	"ofam.dev/matomeru/subsystems/ui"
	"ofam.dev/matomeru/subsystems/values"
)

// Prototype bundles the subsystem entry points over a real data.Store.
// The host can supply a daemon spawner for Review Deck submissions.
type Prototype struct {
	records   *records.Records
	catalog   *catalog.Catalog
	actions   *actions.Actions
	ui        *ui.UI
	rendering *rendering.Rendering
	registry  *registry.Registry
	config    *config.Config

	decks      *decks.Decks
	messaging  *messaging.Messaging
	filesystem *filesystem.Filesystem
	serving    *serving.Serving
	aiTools    *aitools.AITools

	settings values.SettingsReader
	reader   values.GraphReader
}

// NewPrototype wires every subsystem together over store (and optional
// settings), with the built-in config kept in memory.
func NewPrototype(store *data.Store, settings values.SettingsReader, options ...PrototypeOption) *Prototype {
	cfg, err := config.New("")
	if err != nil {
		panic("subsystems: built-in config: " + err.Error())
	}
	return NewConfiguredPrototype(store, settings, cfg, options...)
}

// NewConfiguredPrototype wires every subsystem together over store and cfg:
// pages, settings and config records come from cfg, and every config change
// reaches the running catalog, records hierarchy, UI and registry at once.
func NewConfiguredPrototype(store *data.Store, settings values.SettingsReader, cfg *config.Config, options ...PrototypeOption) *Prototype {
	return newConfiguredPrototype(store, settings, cfg, aitools.New(aitools.Options{}), options...)
}

// PrototypeOption configures the host's integration with a prototype.
type PrototypeOption func(*prototypeOptions)

type prototypeOptions struct {
	deckBaseURL string
	spawner     decks.Spawner
}

// WithDeckHost sets the public origin and optional new-agent spawner for Review Decks.
func WithDeckHost(baseURL string, spawner decks.Spawner) PrototypeOption {
	return func(opts *prototypeOptions) {
		opts.deckBaseURL, opts.spawner = baseURL, spawner
	}
}

func newConfiguredPrototype(store *data.Store, settings values.SettingsReader, cfg *config.Config, tools *aitools.AITools, options ...PrototypeOption) *Prototype {
	var opts prototypeOptions
	for _, apply := range options {
		apply(&opts)
	}
	rec := records.New(store)
	cat := catalog.New()
	live := layeredSettings{first: settings, then: cfg.Settings()}
	files, _ := filesystem.Get(filesystem.DefaultKey)
	reader := newPeerReader(cfg.Over(rec.Reader()))
	reader.add(files.Reader(), filesystem.Kind)
	reader.add(tools.Reader(), aitools.Kinds()...)
	p := &Prototype{
		records:   rec,
		catalog:   cat,
		ui:        ui.NewConfigured(reader, live, cfg.Pages()),
		rendering: rendering.NewWithSettings(live),
		registry:  registry.New(),
		config:    cfg,
		settings:  live,
		reader:    reader,

		messaging:  messaging.New(rec.Reader(), rec.Creator()),
		filesystem: files,
		aiTools:    tools,
	}
	p.decks = decks.NewAt(opts.deckBaseURL, rec.Reader(), rec.Writer(), rec.Creator(), p.messaging, events.New(), opts.spawner)
	p.registerNouns()
	for _, kind := range aitools.Kinds() {
		p.registry.RegisterSource(kind, pagedSource(reader.Query, kind))
	}
	p.registerConfigs()
	steps := p.globalSteps()
	maps.Copy(steps, serving.DeckSteps(p.Decks()))
	p.actions = actions.New(cat.Reader(), prototypeAppRoot{proto: p}, steps)
	p.serving = serving.New(cat.Reader(), p.actions, rec, p.registry).WithDecks(p.Decks())
	return p
}

// Records returns the records subsystem.
func (p *Prototype) Records() *records.Records { return p.records }

// Catalog returns the catalog subsystem.
func (p *Prototype) Catalog() *catalog.Catalog { return p.catalog }

// Actions returns the actions subsystem.
func (p *Prototype) Actions() *actions.Actions { return p.actions }

// UI returns the ui subsystem.
func (p *Prototype) UI() *ui.UI { return p.ui }

// Rendering returns the rendering subsystem.
func (p *Prototype) Rendering() *rendering.Rendering { return p.rendering }

// Registry returns the registry subsystem.
func (p *Prototype) Registry() *registry.Registry { return p.registry }

// Config returns the config subsystem.
func (p *Prototype) Config() *config.Config { return p.config }

// Decks returns the review deck subsystem.
func (p *Prototype) Decks() *decks.Decks { return p.decks }

// Messaging returns the messaging subsystem.
func (p *Prototype) Messaging() *messaging.Messaging { return p.messaging }

// Filesystem returns the filesystem subsystem.
func (p *Prototype) Filesystem() *filesystem.Filesystem { return p.filesystem }

// Serving returns the JSON-RPC transport over this prototype's own catalog,
// actions, records and registry.
func (p *Prototype) Serving() *serving.Serving { return p.serving }

// AITools returns the AI tools discovery, Skill Runner, and artifact file handler subsystem.
func (p *Prototype) AITools() *aitools.AITools { return p.aiTools }

// Step runs one input-to-frame turn through the subsystem entry points.
func (p *Prototype) Step(prev values.Screen, ev values.InputEvent, target values.RenderTarget) (values.Screen, values.Frame, []values.Effect, error) {
	turn := p.newTurn(prev)
	return turn.Run(ev, target)
}

// TurnCoordinator owns the current screen and ordered effects of an input turn.
type TurnCoordinator struct {
	proto    *Prototype
	previous values.Screen
	screen   values.Screen
	effects  []values.Effect
}

func (p *Prototype) newTurn(prev values.Screen) TurnCoordinator {
	return TurnCoordinator{proto: p, previous: prev, screen: prev}
}

// ApplyEvaluation refreshes live data, applies input, and reports whether the
// same event must be evaluated again after completing a shorter chord.
func (t *TurnCoordinator) ApplyEvaluation(ev values.InputEvent) (bool, error) {
	ready, err := t.screen.RefreshTop()
	if err != nil {
		return false, err
	}
	eval := t.proto.Actions().Evaluate(ev, ready)
	t.screen = eval.Screen()
	if fx, ok := eval.TimeoutEffect(); ok {
		t.effects = append(t.effects, fx)
	}
	if t.applyInput(eval, ev) {
		return true, nil
	}
	t.screen, err = t.screen.RefreshTop()
	return false, err
}

func (t *TurnCoordinator) applyInput(eval values.Evaluation, ev values.InputEvent) bool {
	if eval.Ready() {
		t.applyRun(t.proto.Actions().Execute(eval))
		return eval.NeedsReplay()
	}
	if fx, ok := eval.PassThroughEffect(ev); ok {
		t.effects = append(t.effects, fx)
	}
	return false
}

func (t *TurnCoordinator) applyRun(run values.ActionRun) {
	t.screen = run.Screen()
	t.effects = append(t.effects, run.Effects()...)
	if run.Failed() {
		t.screen = t.screen.Notify(run.ErrorToast())
	}
}

// Replay evaluates the same event against the action's result and preserves
// effects emitted before the replay.
func (t *TurnCoordinator) Replay(ev values.InputEvent, target values.RenderTarget) (values.Screen, values.Frame, []values.Effect, error) {
	screen, frame, effects, err := t.proto.Step(t.screen, ev, target)
	return screen, frame, append(t.effects, effects...), err
}

// Run evaluates, advances previews, and renders one turn.
func (t *TurnCoordinator) Run(ev values.InputEvent, target values.RenderTarget) (values.Screen, values.Frame, []values.Effect, error) {
	switch input := ev.(type) {
	case values.LayoutEvent:
		return t.Render(target)
	case values.TerminalFrameEvent:
		t.screen = t.screen.WithTerminalBuffer(input.TerminalBuffer())
		return t.Render(target)
	case values.TerminalSpawnEvent:
		if input.Error() != "" {
			t.screen = t.screen.Notify(values.Toast{Message: input.Error(), Tone: "error"})
			return t.Render(target)
		}
		ev = values.CommandEvent{Command: values.Command{Verb: "terminal.open", Args: values.Args{"ref": input.Ref()}}}
	}
	replay, err := t.ApplyEvaluation(ev)
	if err != nil {
		return t.result(values.Frame{}, err)
	} else if replay {
		return t.Replay(ev, target)
	}
	t.AdvancePreviews(ev)
	t.screen, err = t.screen.SyncCollections()
	if err != nil {
		return t.result(values.Frame{}, err)
	}
	return t.Render(target)
}

// AdvancePreviews settles the event, then follows the current selection.
func (t *TurnCoordinator) AdvancePreviews(ev values.InputEvent) {
	if settle, ok := ev.(values.SettleEvent); ok {
		t.screen = t.proto.settlePreview(t.screen, settle)
	}
	next, effects := t.proto.syncPreviews(t.screen)
	t.screen = next
	t.effects = append(t.effects, effects...)
}

// Render paints the screen and emits resource effects after the layout is known.
func (t *TurnCoordinator) Render(target values.RenderTarget) (values.Screen, values.Frame, []values.Effect, error) {
	frame, err := t.proto.Rendering().Paint(t.proto.UI().Project(t.screen), target)
	if err != nil {
		return t.result(frame, err)
	}
	priorMounts := t.screen.MountedResources()
	var reflow bool
	t.screen, reflow = t.screen.WithSize(frame.Size()).Reflow(frame.Layout())
	nextMounts := t.screen.MountedResources()
	if reflow || len(nextMounts) > 0 && !slices.Equal(priorMounts, nextMounts) {
		frame, err = t.proto.Rendering().Paint(t.proto.UI().Project(t.screen), target)
		if err != nil {
			return t.result(frame, err)
		}
		t.screen = t.screen.WithLayout(frame.Layout())
	}
	t.effects = append(t.effects, t.previous.ResourceDiff(t.screen)...)
	return t.result(frame, nil)
}

func (t *TurnCoordinator) result(frame values.Frame, err error) (values.Screen, values.Frame, []values.Effect, error) {
	return t.screen, frame, t.effects, err
}

func (p *Prototype) baseSteps() map[string]func(values.RunState, values.Args) values.RunState {
	return map[string]func(values.RunState, values.Args) values.RunState{
		"records.related":         p.stepRecordsRelated,
		"records.query":           p.stepRecordsQuery,
		"records.load":            p.stepRecordsLoad,
		"records.create":          p.stepRecordsCreate,
		"records.patchMany":       p.stepRecordsPatchMany,
		"registry.kinds":          p.stepRegistryKinds,
		"registry.page":           p.stepRegistryPage,
		"route.open":              p.stepRouteOpen,
		"route.push":              p.stepRoutePush,
		"screen.selectTab":        p.stepSelectTab,
		"terminal.spawn":          p.stepTerminalSpawn,
		"navigation.jumpBack":     p.stepJumpBack,
		"navigation.jumpForward":  p.stepJumpForward,
		"aitools.prepare":         p.stepAIPrepare,
		"aitools.invoke":          p.stepAIInvoke,
		"aitools.launch_handler":  p.stepLaunchHandler,
		"aitools.record_artifact": p.stepRecordArtifact,
		"ui.pick":                 p.stepUIPick,
		"ui.notify":               p.stepUINotify,
		"ui.commands.open":        p.stepCommandsOpen,
		"ui.commands.choose":      p.stepCommandsChoose,
		"bindings.active":         p.stepBindingsActive,
	}
}

func (p *Prototype) stepRecordsRelated(rs values.RunState, a values.Args) values.RunState {
	ref, ok := a.Ref("from")
	if !ok {
		return rs.Fail(fmt.Errorf("records.related: missing from ref"))
	}
	rec, err := p.reader.Load(ref)
	if err != nil {
		return rs.Fail(err)
	}
	set := rec.Related(a.Strings("hops")...)
	return rs.WithValue(a.String("as", ""), set)
}

func (p *Prototype) stepRouteOpen(rs values.RunState, a values.Args) values.RunState {
	if a["page"] != nil {
		entry, err := p.readStepRecord(a, "page")
		if err != nil {
			return rs.Fail(err)
		}
		if entry.Kind() != "page" {
			return rs.Fail(fmt.Errorf("route.open: expected a page record, got %s", entry.Ref()))
		}
		cfg, err := values.DecodePageConfig(entry)
		if err != nil {
			return rs.Fail(err)
		}
		a = maps.Clone(a)
		delete(a, "page")
		if _, hasRef := a.Ref("ref"); cfg.OpenWith != "" && !hasRef {
			return rs.Invoke(values.Command{Verb: cfg.OpenWith, Args: a})
		}
		a["view"] = entry.Ref().ID
	}
	route, err := p.resolveRouteArg(rs, a)
	if err != nil {
		return rs.Fail(err)
	}
	if a.Bool("toggle", false) && rs.Screen().ActiveRoute().Key() == route.Key() {
		return p.stepReturnToPreviousRoute(rs)
	}
	page, err := p.ui.Open(route)
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithScreen(rs.Screen().OpenTab(page))
}

func (p *Prototype) stepReturnToPreviousRoute(rs values.RunState) values.RunState {
	next, route, ok := rs.Screen().JumpBack()
	if !ok {
		return rs
	}
	for _, tab := range next.Tabs().Pages() {
		if tab.Route().Key() == route.Key() {
			return rs.WithScreen(next.ActivateRoutePage(tab))
		}
	}
	return p.stepJumpBack(rs, nil)
}

func (p *Prototype) stepRoutePush(rs values.RunState, a values.Args) values.RunState {
	route, err := p.resolveRouteArg(rs, a)
	if err != nil {
		return rs.Fail(err)
	}
	top := rs.Screen().Top()
	if top.Z() > 0 && top.Page().Route().Key() == route.Key() {
		return rs
	}
	page, err := p.ui.Open(route)
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithScreen(rs.Screen().Push(page))
}

func (p *Prototype) stepJumpBack(rs values.RunState, _ values.Args) values.RunState {
	return p.stepJump(rs, values.Screen.JumpBack)
}

func (p *Prototype) stepJumpForward(rs values.RunState, _ values.Args) values.RunState {
	return p.stepJump(rs, values.Screen.JumpForward)
}

func (p *Prototype) stepJump(rs values.RunState, move func(values.Screen) (values.Screen, values.Route, bool)) values.RunState {
	next, route, ok := move(rs.Screen())
	if !ok {
		return rs
	}
	page, err := p.ui.Open(route)
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithScreen(next.ActivateRoutePage(page))
}

func (p *Prototype) resolveRouteArg(rs values.RunState, a values.Args) (values.Route, error) {
	ref, ok := a.Ref("ref")
	if !ok {
		ref, ok = a.Ref("fallbackRef")
	}
	if ok {
		rec, err := p.reader.Load(ref)
		if err != nil {
			return values.Route{}, err
		}
		if view := a.String("view", ""); view != "" {
			return rec.Route(view), nil
		}
		return rec.DefaultRoute(), nil
	}
	if view := a.String("view", ""); view != "" {
		return values.Route{View: view, Params: values.Map(a)}, nil
	}
	if r, ok := rs.Screen().Top().Page().FocusedRegion(); ok {
		if rec, ok := r.Selected(); ok {
			return rec.DefaultRoute(), nil
		}
	}
	return values.Route{}, fmt.Errorf("route.open: no target ref or view")
}

func (p *Prototype) stepSelectTab(rs values.RunState, a values.Args) values.RunState {
	return rs.WithScreen(rs.Screen().SelectTab(a.Int("number", 0)))
}

func (p *Prototype) stepTerminalSpawn(rs values.RunState, a values.Args) values.RunState {
	return rs.WithEffect(values.Effect{Kind: "pty.spawn", Payload: values.Map{
		"harness": a.String("harness", ""),
		"cwd":     a.String("cwd", ""),
		"prompt":  a.String("prompt", ""),
		"title":   a.String("title", ""),
	}})
}

func (p *Prototype) stepUIPick(rs values.RunState, a values.Args) values.RunState {
	return p.stepRoutePush(rs, values.Args{
		"view": a.String("page", "modal.picker"), "items": a["items"], "title": a["title"],
	})
}

func (p *Prototype) stepUINotify(rs values.RunState, a values.Args) values.RunState {
	msg := a.String("text", "")
	tone := a.String("tone", "info")
	return rs.WithScreen(rs.Screen().Notify(values.Toast{Message: msg, Tone: tone}))
}

// prototypeAppRoot provides root app-level capabilities.
type prototypeAppRoot struct {
	proto *Prototype
}

func (a prototypeAppRoot) NounKind() string  { return "app" }
func (a prototypeAppRoot) LocalMode() string { return "" }
func (a prototypeAppRoot) Ref() values.Ref   { return values.Ref{Kind: "app", ID: "root"} }

func (a prototypeAppRoot) Capabilities() []values.Capability {
	return []values.Capability{
		a.screenCap("app.cancel", "cancel", navigation.CancelOverlay),
		a.openTabCap("app.openTasks", "tasks index", routeFor("index", "task")),
		a.openTabCap("app.openPortal", "project portal", routeFor("portal", "")),
		a.openTabCap("app.openRich", "rich view", routeFor("rich", "task")),
		a.openTabCap("app.openExplorer", "noun explorer", a.explorerRoute),
		a.screenCap("app.clearToasts", "clear toasts", values.Screen.ClearToasts),
		a.capability("app.quit", "quit", func(rs values.RunState, _ values.Args) values.RunState {
			return rs.WithEffect(values.Effect{Kind: "quit"})
		}),
	}
}

func (a prototypeAppRoot) screenCap(name, hint string, change func(values.Screen) values.Screen) values.Capability {
	return a.capability(name, hint, func(rs values.RunState, _ values.Args) values.RunState {
		return rs.WithScreen(change(rs.Screen()))
	})
}

func (a prototypeAppRoot) openTabCap(name, hint string, route func() values.Route) values.Capability {
	return a.capability(name, hint, func(rs values.RunState, _ values.Args) values.RunState {
		page, err := a.proto.UI().Open(route())
		if err != nil {
			return rs.Fail(err)
		}
		return rs.WithScreen(rs.Screen().OpenTab(page))
	})
}

func (a prototypeAppRoot) capability(name, hint string, apply func(values.RunState, values.Args) values.RunState) values.Capability {
	return values.Capability{Name: name, Hint: hint, Owner: a.Ref(), Apply: apply}
}

func (a prototypeAppRoot) explorerRoute() values.Route {
	return values.Route{View: "explorer", Params: values.Map{"kinds": a.proto.Registry().Kinds()}}
}

func routeFor(view, kind string) func() values.Route {
	return func() values.Route {
		if kind == "" {
			return values.Route{View: view}
		}
		return values.Route{View: view, Params: values.Map{"kind": kind}}
	}
}

func (p *Prototype) stepBindingsActive(rs values.RunState, _ values.Args) values.RunState {
	eval := p.Actions().Evaluate(values.KeyEvent{}, rs.Screen())
	path := eval.Chain().Path()
	bindings := eval.Help()
	rows := make([]values.Record, 0, len(bindings))
	catalog := p.Catalog().Open()
	for _, binding := range bindings {
		verb, _ := catalog.Verb(binding.Rule.Verb)
		rows = append(rows, bindingRecord(path[binding.Depth].NounKind(), binding, verb.Params))
	}
	return rs.WithValue("", rows)
}

func bindingRecord(scope string, binding values.LiveBinding, params []values.ParamSpec) values.Record {
	key := binding.Class
	if len(binding.Keys) > 0 {
		key = strings.Join(binding.Keys, " ")
	}
	hint := binding.Rule.Hint
	if hint == "" {
		hint = binding.Capability.Hint
	}
	command := values.Command{Verb: binding.Rule.Verb, Owner: binding.Capability.Owner, Args: maps.Clone(binding.Rule.Args)}
	ref := values.Ref{Kind: "binding", ID: fmt.Sprintf("%d/%s", binding.Depth, key)}
	return values.NewRecord(ref, values.Schema{}, values.Map{
		"scope": scope, "key": key, "verb": command.Verb, "owner": command.Owner, "hint": hint,
		"command": command, "params": params,
	}, nil, nil)
}
