package subsystems

import (
	"fmt"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/subsystems/actions"
	"ofam.dev/matomeru/subsystems/catalog"
	"ofam.dev/matomeru/subsystems/config"
	"ofam.dev/matomeru/subsystems/filesystem"
	"ofam.dev/matomeru/subsystems/messaging"
	"ofam.dev/matomeru/subsystems/records"
	"ofam.dev/matomeru/subsystems/registry"
	"ofam.dev/matomeru/subsystems/rendering"
	"ofam.dev/matomeru/subsystems/ui"
	"ofam.dev/matomeru/subsystems/values"
)

// Prototype bundles the subsystem entry points over a real data.Store. The
// terminal subsystem is not among them: it stands on the daemon, which the
// host wires (terminal.New over terminal.NewDaemonClient).
type Prototype struct {
	Records   *records.Records
	Catalog   *catalog.Catalog
	Actions   *actions.Actions
	UI        *ui.UI
	Rendering *rendering.Rendering
	Registry  *registry.Registry
	Config    *config.Config

	Messaging  *messaging.Messaging
	Filesystem *filesystem.Filesystem

	settings values.SettingsReader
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
	rec := records.New(store)
	cat := catalog.New()
	live := layeredSettings{first: settings, then: cfg.Settings()}
	files, _ := filesystem.Get(filesystem.DefaultKey)
	reader := peerReader{primary: cfg.Over(rec.Reader()), peers: map[string]values.GraphReader{filesystem.Kind: files.Reader()}}
	p := &Prototype{
		Records:   rec,
		Catalog:   cat,
		UI:        ui.NewConfigured(reader, live, cfg.Pages()),
		Rendering: rendering.New(),
		Registry:  registry.New(),
		Config:    cfg,
		settings:  live,

		Messaging:  messaging.New(rec.Reader(), rec.Creator()),
		Filesystem: files,
	}
	p.registerPrototypeVerbs()
	p.registerNouns()
	p.registerConfigs()
	p.Actions = actions.New(cat.Reader(), prototypeAppRoot{proto: p}, p.globalSteps())
	return p
}

// Step runs one complete input-to-frame turn using ONLY the subsystem entry-point APIs:
// actions.Evaluate -> actions.Execute -> ui.Project -> rendering.Paint -> ResourceDiff.
func (p *Prototype) Step(prev values.Screen, ev values.InputEvent, target values.RenderTarget) (values.Screen, values.Frame, []values.Effect, error) {
	eval := p.Actions.Evaluate(ev, prev)
	next := eval.Screen()

	var effects []values.Effect
	if fx, ok := eval.TimeoutEffect(); ok {
		effects = append(effects, fx)
	}

	if eval.Ready() {
		run := p.Actions.Execute(eval)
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

	if settle, ok := ev.(values.SettleEvent); ok {
		next = p.settlePreview(next, settle)
	}
	next, previewFx := p.syncPreviews(next)
	effects = append(effects, previewFx...)

	tree := p.UI.Project(next)
	frame, err := p.Rendering.Paint(tree, target)
	if err != nil {
		return next, frame, effects, err
	}
	next = next.WithLayout(frame.Layout())
	effects = append(effects, prev.ResourceDiff(next)...)
	return next, frame, effects, nil
}

// registerPrototypeVerbs adds the composedOf demo workflow (task.openLane) and
// interactive prototype view-switch bindings to catalog.
func (p *Prototype) registerPrototypeVerbs() {
	_, _ = p.Catalog.Open().RegisterVerb(values.VerbSpec{
		ID:          "task.openLane",
		NounKind:    "task",
		Method:      "openLane",
		Description: "Fetch linked lanes from records and open, pick, or notify",
		ComposedOf: []values.StepSpec{
			{Verb: "records.related", Args: values.Args{"from": "$subject", "hops": []string{"lane"}}, As: "lanes"},
			{Verb: "route.open", When: "$step.lanes.len == 1", Args: values.Args{"ref": "$step.lanes.first"}},
			{Verb: "ui.pick", When: "$step.lanes.len > 1", Args: values.Args{"items": "$step.lanes", "title": "Pick lane", "onPick": "route.open"}},
			{Verb: "ui.notify", When: "$step.lanes.len == 0", Args: values.Args{"text": "No lanes linked to this task", "tone": "info"}},
		},
	})
	for _, rule := range []values.BindingRule{
		{NounKind: "app", Keys: []string{"1"}, Verb: "app.openTasks", Hint: "tasks"},
		{NounKind: "app", Keys: []string{"2"}, Verb: "app.openPortal", Hint: "portal"},
		{NounKind: "app", Keys: []string{"3"}, Verb: "app.openRich", Hint: "rich view"},
		{NounKind: "app", Keys: []string{"4"}, Verb: "app.openExplorer", Hint: "explorer"},
		{NounKind: "app", Keys: []string{"q"}, Verb: "app.quit", Hint: "quit"},
		{NounKind: "app", Keys: []string{"c"}, Verb: "app.clearToasts", Hint: "clear toasts"},
		{NounKind: "task", Keys: []string{"o"}, Verb: "task.openLane", Hint: "open linked lane"},
	} {
		_, _ = p.Catalog.ForNoun(rule.NounKind).Bind(rule)
	}
}

func (p *Prototype) globalSteps() map[string]func(values.RunState, values.Args) values.RunState {
	return map[string]func(values.RunState, values.Args) values.RunState{
		"records.related": p.stepRecordsRelated,
		"route.open":      p.stepRouteOpen,
		"ui.pick":         p.stepUIPick,
		"ui.notify":       p.stepUINotify,
	}
}

func (p *Prototype) stepRecordsRelated(rs values.RunState, a values.Args) values.RunState {
	ref, ok := a.Ref("from")
	if !ok {
		return rs.Fail(fmt.Errorf("records.related: missing from ref"))
	}
	rec, err := p.Records.Load(ref)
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
	page, err := p.UI.Open(route)
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithScreen(rs.Screen().OpenTab(page))
}

func (p *Prototype) resolveRouteArg(rs values.RunState, a values.Args) (values.Route, error) {
	if ref, ok := a.Ref("ref"); ok {
		rec, err := p.Records.Load(ref)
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
				eval := a.proto.Actions.Evaluate(values.KeyEvent{}, rs.Screen())
				lines := formatHelpLines(eval.Help())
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
				pg, err := a.proto.UI.Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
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
				pg, err := a.proto.UI.Open(values.Route{View: "portal"})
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
				pg, err := a.proto.UI.Open(values.Route{View: "rich", Params: values.Map{"kind": "task"}})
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
				pg, err := a.proto.UI.Open(values.Route{View: "explorer", Params: values.Map{"kinds": a.proto.Registry.Kinds()}})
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

func formatHelpLines(bindings []values.LiveBinding) []string {
	lines := make([]string, 0, len(bindings))
	for _, b := range bindings {
		key := b.Class
		if len(b.Keys) > 0 {
			key = strings.Join(b.Keys, " ")
		}
		lines = append(lines, fmt.Sprintf("- `%s`: %s (%s)", key, b.Capability.Name, b.Capability.Owner))
	}
	return lines
}
