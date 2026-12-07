package subsystems

import (
	"fmt"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/subsystems/actions"
	"ofam.dev/matomeru/subsystems/aitools"
	"ofam.dev/matomeru/subsystems/catalog"
	"ofam.dev/matomeru/subsystems/config"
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

// Prototype bundles the subsystem entry points over a real data.Store. The
// terminal subsystem is not among them: it stands on the daemon, which the
// host wires (terminal.New over terminal.NewDaemonClient).
type Prototype struct {
	records   *records.Records
	catalog   *catalog.Catalog
	actions   *actions.Actions
	ui        *ui.UI
	rendering *rendering.Rendering
	registry  *registry.Registry
	config    *config.Config

	messaging  *messaging.Messaging
	filesystem *filesystem.Filesystem
	serving    *serving.Serving
	aiTools    *aitools.AITools

	settings values.SettingsReader
	reader   values.GraphReader
}

// NewPrototype wires every subsystem together over store (and optional
// settings), with the built-in config kept in memory.
func NewPrototype(store *data.Store, settings values.SettingsReader) *Prototype {
	cfg, err := config.New("")
	if err != nil {
		panic("subsystems: built-in config: " + err.Error())
	}
	return NewConfiguredPrototype(store, settings, cfg)
}

// NewConfiguredPrototype wires every subsystem together over store and cfg:
// pages, settings and config records come from cfg, and every config change
// reaches the running catalog, records hierarchy, UI and registry at once.
func NewConfiguredPrototype(store *data.Store, settings values.SettingsReader, cfg *config.Config) *Prototype {
	return newConfiguredPrototype(store, settings, cfg, aitools.New(aitools.Options{}))
}

func newConfiguredPrototype(store *data.Store, settings values.SettingsReader, cfg *config.Config, tools *aitools.AITools) *Prototype {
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
		rendering: rendering.New(),
		registry:  registry.New(),
		config:    cfg,
		settings:  live,
		reader:    reader,

		messaging:  messaging.New(rec.Reader(), rec.Creator()),
		filesystem: files,
		aiTools:    tools,
	}
	p.registerNouns()
	for _, kind := range aitools.Kinds() {
		p.registry.RegisterSource(kind, pagedSource(reader.Query, kind))
	}
	p.registerConfigs()
	p.actions = actions.New(cat.Reader(), prototypeAppRoot{proto: p}, p.globalSteps())
	p.serving = serving.New(cat.Reader(), p.actions, rec, p.registry)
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
	if replay, err := t.ApplyEvaluation(ev); err != nil {
		return t.result(values.Frame{}, err)
	} else if replay {
		return t.Replay(ev, target)
	}
	t.AdvancePreviews(ev)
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
	t.screen = t.screen.WithLayout(frame.Layout())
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
		"registry.kinds":          p.stepRegistryKinds,
		"registry.page":           p.stepRegistryPage,
		"route.open":              p.stepRouteOpen,
		"route.push":              p.stepRoutePush,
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
	route, err := p.resolveRouteArg(rs, a)
	if err != nil {
		return rs.Fail(err)
	}
	page, err := p.ui.Open(route)
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithScreen(rs.Screen().OpenTab(page))
}

func (p *Prototype) stepRoutePush(rs values.RunState, a values.Args) values.RunState {
	route, err := p.resolveRouteArg(rs, a)
	if err != nil {
		return rs.Fail(err)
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
	if ref, ok := a.Ref("ref"); ok {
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

func (p *Prototype) stepUIPick(rs values.RunState, a values.Args) values.RunState {
	set, _ := a["items"].(values.RecordSet)
	modal := (ModalFactory{}).PickerModal(a.String("title", "Pick"), set)
	return rs.WithScreen(rs.Screen().Push(modal))
}

// ModalFactory assembles the single-region pages used by standard overlays.
type ModalFactory struct{}

// PickerModal presents records with the picker bindings.
func (ModalFactory) PickerModal(title string, set values.RecordSet) values.Page {
	return modalPage("modal.picker", title, "picker", values.RegionSpec{
		ID:      "modal.picker/list",
		Title:   title,
		Kind:    values.RegionList,
		ViewKey: "picker",
		Nav:     values.NewNav(title, set),
	})
}

// HelpModal presents the evaluated bindings in responder order.
func (ModalFactory) HelpModal(eval values.Evaluation) values.Page {
	return modalPage("modal.help", "Binding Help", "markdown", values.RegionSpec{
		ID:       "modal.help/body",
		Title:    "Active Bindings",
		Kind:     values.RegionMarkdown,
		ViewKey:  "markdown",
		Markdown: strings.Join(formatHelpLines(eval), "\n"),
	})
}

func modalPage(id, title, view string, content values.RegionSpec) values.Page {
	return values.NewPage(values.PageSpec{
		ID:      id,
		Title:   title,
		Route:   values.Route{View: view},
		FocusID: content.ID,
		Regions: []values.Region{values.NewRegion(content)},
	})
}

func (p *Prototype) stepUINotify(rs values.RunState, a values.Args) values.RunState {
	msg := a.String("text", "")
	tone := a.String("tone", "info")
	return rs.WithScreen(rs.Screen().Notify(values.Toast{Message: msg, Tone: tone}))
}

// prototypeAppRoot provides root app-level capabilities (?, ctrl+q, ctrl+c).
type prototypeAppRoot struct {
	proto *Prototype
}

func (a prototypeAppRoot) NounKind() string  { return "app" }
func (a prototypeAppRoot) LocalMode() string { return "" }
func (a prototypeAppRoot) Ref() values.Ref   { return values.Ref{Kind: "app", ID: "root"} }

func (a prototypeAppRoot) Capabilities() []values.Capability {
	return []values.Capability{
		a.helpCapability(),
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

func (a prototypeAppRoot) helpCapability() values.Capability {
	return a.capability("app.help", "binding help", func(rs values.RunState, _ values.Args) values.RunState {
		eval := a.proto.Actions().Evaluate(values.KeyEvent{}, rs.Screen())
		return rs.WithScreen(rs.Screen().Push((ModalFactory{}).HelpModal(eval)))
	})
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

func formatHelpLines(eval values.Evaluation) []string {
	bindings := eval.Help()
	var lines []string
	for depth, responder := range eval.Chain().Path() {
		lines = append(lines, "## "+responder.NounKind())
		for len(bindings) > 0 && bindings[0].Depth == depth {
			lines = append(lines, formatHelpBinding(bindings[0]))
			bindings = bindings[1:]
		}
		lines = append(lines, "")
	}
	return lines
}

func formatHelpBinding(binding values.LiveBinding) string {
	key := binding.Class
	if len(binding.Keys) > 0 {
		key = strings.Join(binding.Keys, " ")
	}
	return fmt.Sprintf("- `%s`: %s (%s)", key, binding.Capability.Name, binding.Capability.Owner)
}
