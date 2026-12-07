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

// AITools returns the AI tools discovery, Skill Runner, and artifact opener subsystem.
func (p *Prototype) AITools() *aitools.AITools { return p.aiTools }

// Step runs one complete input-to-frame turn using ONLY the subsystem entry-point APIs:
// actions.Evaluate -> actions.Execute -> ui.Project -> rendering.Paint -> ResourceDiff.
func (p *Prototype) Step(prev values.Screen, ev values.InputEvent, target values.RenderTarget) (values.Screen, values.Frame, []values.Effect, error) {
	ready, err := prev.RefreshTop()
	if err != nil {
		return prev, values.Frame{}, nil, err
	}
	eval := p.actions.Evaluate(ev, ready)
	next := eval.Screen()

	var effects []values.Effect
	if fx, ok := eval.TimeoutEffect(); ok {
		effects = append(effects, fx)
	}

	if eval.Ready() {
		run := p.actions.Execute(eval)
		next = run.Screen()
		effects = append(effects, run.Effects()...)
		if run.Failed() {
			next = next.Notify(run.ErrorToast())
		}
		if eval.NeedsReplay() {
			replayScreen, replayFrame, fx2, err := p.Step(next, ev, target)
			return replayScreen, replayFrame, append(effects, fx2...), err
		}
	} else if eval.PassThrough() {
		if keyEv, ok := ev.(values.KeyEvent); ok {
			effects = append(effects, values.Effect{
				Kind:   "passToWidget",
				NodeID: next.Top().Page().FocusID(),
				Key:    keyEv,
			})
		}
	}

	if next, err = next.RefreshTop(); err != nil {
		return next, values.Frame{}, effects, err
	}
	if settle, ok := ev.(values.SettleEvent); ok {
		next = p.settlePreview(next, settle)
	}
	next, previewFx := p.syncPreviews(next)
	effects = append(effects, previewFx...)

	tree := p.ui.Project(next)
	frame, err := p.rendering.Paint(tree, target)
	if err != nil {
		return next, frame, effects, err
	}
	next = next.WithLayout(frame.Layout())
	effects = append(effects, prev.ResourceDiff(next)...)
	return next, frame, effects, nil
}

func (p *Prototype) globalSteps() map[string]func(values.RunState, values.Args) values.RunState {
	return map[string]func(values.RunState, values.Args) values.RunState{
		"records.related":         p.stepRecordsRelated,
		"records.query":           p.stepRecordsQuery,
		"records.load":            p.stepRecordsLoad,
		"records.create":          p.stepRecordsCreate,
		"registry.kinds":          p.stepRegistryKinds,
		"registry.page":           p.stepRegistryPage,
		"route.open":              p.stepRouteOpen,
		"route.push":              p.stepRoutePush,
		"aitools.prepare":         p.stepAIPrepare,
		"aitools.invoke":          p.stepAIInvoke,
		"aitools.open_artifact":   p.stepOpenArtifact,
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
		return values.Route{View: view, Params: values.Map{"kind": a.String("kind", "")}}, nil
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
	title := a.String("title", "Pick")
	modal := values.NewPage(values.PageSpec{
		ID:      "modal.picker",
		Title:   title,
		Route:   values.Route{View: "picker"},
		FocusID: "modal.picker/list",
		Regions: []values.Region{values.NewRegion(values.RegionSpec{
			ID:      "modal.picker/list",
			Title:   title,
			Kind:    values.RegionList,
			ViewKey: "picker",
			Nav:     values.NewNav(title, set),
		})},
	})
	return rs.WithScreen(rs.Screen().Push(modal))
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
		{
			Name:  "app.help",
			Hint:  "binding help",
			Owner: a.Ref(),
			Apply: func(rs values.RunState, _ values.Args) values.RunState {
				eval := a.proto.Actions().Evaluate(values.KeyEvent{}, rs.Screen())
				lines := formatHelpLines(eval)
				helpPage := values.NewPage(values.PageSpec{
					ID:      "modal.help",
					Title:   "Binding Help",
					Route:   values.Route{View: "markdown"},
					FocusID: "modal.help/body",
					Regions: []values.Region{values.NewRegion(values.RegionSpec{
						ID:       "modal.help/body",
						Title:    "Active Bindings",
						Kind:     values.RegionMarkdown,
						ViewKey:  "markdown",
						Markdown: strings.Join(lines, "\n"),
					})},
				})
				return rs.WithScreen(rs.Screen().Push(helpPage))
			},
		},
		{
			Name:  "app.cancel",
			Hint:  "cancel",
			Owner: a.Ref(),
			Apply: func(rs values.RunState, _ values.Args) values.RunState {
				return rs.WithScreen(rs.Screen().WithChord(rs.Screen().Chord().Clear()).Pop())
			},
		},
		{
			Name:  "app.openTasks",
			Hint:  "tasks index",
			Owner: a.Ref(),
			Apply: func(rs values.RunState, _ values.Args) values.RunState {
				pg, err := a.proto.UI().Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
				if err != nil {
					return rs.Fail(err)
				}
				return rs.WithScreen(rs.Screen().OpenTab(pg))
			},
		},
		{
			Name:  "app.openPortal",
			Hint:  "project portal",
			Owner: a.Ref(),
			Apply: func(rs values.RunState, _ values.Args) values.RunState {
				pg, err := a.proto.UI().Open(values.Route{View: "portal"})
				if err != nil {
					return rs.Fail(err)
				}
				return rs.WithScreen(rs.Screen().OpenTab(pg))
			},
		},
		{
			Name:  "app.openRich",
			Hint:  "rich view",
			Owner: a.Ref(),
			Apply: func(rs values.RunState, _ values.Args) values.RunState {
				pg, err := a.proto.UI().Open(values.Route{View: "rich", Params: values.Map{"kind": "task"}})
				if err != nil {
					return rs.Fail(err)
				}
				return rs.WithScreen(rs.Screen().OpenTab(pg))
			},
		},
		{
			Name:  "app.openExplorer",
			Hint:  "noun explorer",
			Owner: a.Ref(),
			Apply: func(rs values.RunState, _ values.Args) values.RunState {
				pg, err := a.proto.UI().Open(values.Route{View: "explorer", Params: values.Map{"kinds": a.proto.Registry().Kinds()}})
				if err != nil {
					return rs.Fail(err)
				}
				return rs.WithScreen(rs.Screen().OpenTab(pg))
			},
		},
		{
			Name:  "app.clearToasts",
			Hint:  "clear toasts",
			Owner: a.Ref(),
			Apply: func(rs values.RunState, _ values.Args) values.RunState {
				return rs.WithScreen(rs.Screen().ClearToasts())
			},
		},
		{
			Name:  "app.quit",
			Hint:  "quit",
			Owner: a.Ref(),
			Apply: func(rs values.RunState, _ values.Args) values.RunState {
				return rs.WithEffect(values.Effect{Kind: "quit"})
			},
		},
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
