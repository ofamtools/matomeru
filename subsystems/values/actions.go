package values

import (
	"maps"
	"slices"
)

// InputEvent is any input entering actions.Evaluate.
type InputEvent interface{ isInputEvent() }

// KeyEvent represents one keyboard event.
type KeyEvent struct {
	Key  string
	Text string
}

// TimeoutEvent fires when a Pending Chord's PrefixTimeout elapses.
type TimeoutEvent struct {
	Token uint64
}

// EffectResultEvent delivers the output of an async Effect back to ActionRun.
type EffectResultEvent struct {
	RunID string
	Slot  string
	Value any
	Err   error
}

// CommandEvent invokes a verb directly (CLI, MCP, palette, tests).
type CommandEvent struct {
	Command Command
}

func (KeyEvent) isInputEvent()          {}
func (TimeoutEvent) isInputEvent()      {}
func (EffectResultEvent) isInputEvent() {}
func (CommandEvent) isInputEvent()      {}

// Outcome classifies the result of evaluating an InputEvent.
type Outcome uint8

const (
	OutcomeUnmatched Outcome = iota
	OutcomeMatched
	OutcomePending
	OutcomeCancelled
	OutcomePassThrough
)

// String returns the human name of Outcome.
func (o Outcome) String() string {
	switch o {
	case OutcomeMatched:
		return "Matched"
	case OutcomePending:
		return "Pending"
	case OutcomeCancelled:
		return "Cancelled"
	case OutcomePassThrough:
		return "PassThrough"
	default:
		return "Unmatched"
	}
}

// Capable is implemented by every interactive Value Object (TextInput, Table, Record, Page, Screen, App).
type Capable interface {
	NounKind() string
	LocalMode() string
	Ref() Ref
	Capabilities() []Capability
}

// Capability is one live Noun.method offered by an object instance for its current state.
type Capability struct {
	Name  string
	Hint  string
	Owner Ref
	Apply func(RunState, Args) RunState
}

// Command is one resolved verb invocation.
type Command struct {
	Verb  string `json:"verb"`
	Args  Args   `json:"args,omitempty"`
	Owner Ref    `json:"owner,omitempty"`
	Count int    `json:"count,omitempty"`
}

// LiveBinding is one active binding entry produced by walking Child -> Parent -> Top Z -> App.
type LiveBinding struct {
	Keys       []string
	Class      string
	Rule       BindingRule
	Capability Capability
	Depth      int // 0 = focused leaf; lower depth ALWAYS wins
	Capture    bool
	ShadowedBy *Ref // non-nil when an inner object claimed the same key/capability first
}

// ResponderChain is the walked live capability table (drives BOTH dispatch and ? Help).
type ResponderChain struct {
	Path     []Capable
	ByName   map[string]Capability // first object to claim "Noun.method" wins
	Bindings []LiveBinding
	Shadowed []LiveBinding
}

// Lookup finds the winning Capability for a Noun.method name.
func (rc ResponderChain) Lookup(verb string) (Capability, bool) {
	c, ok := rc.ByName[verb]
	return c, ok
}

// Hints returns formatted key hints for the footer / ? Help bar.
func (rc ResponderChain) Hints() []Hint {
	out := make([]Hint, 0, len(rc.Bindings))
	for _, lb := range rc.Bindings {
		label := lb.Rule.Hint
		if label == "" {
			label = lb.Capability.Hint
		}
		if label == "" {
			label = lb.Capability.Name
		}
		keyLabel := lb.Class
		if len(lb.Keys) > 0 {
			keyLabel = joinKeys(lb.Keys)
		}
		out = append(out, Hint{Key: keyLabel, Label: label, Target: lb.Capability.Owner})
	}
	return out
}

func joinKeys(keys []string) string {
	out := ""
	for i, k := range keys {
		if i > 0 {
			out += " "
		}
		out += k
	}
	return out
}

// Chord is the pure value object for in-flight multi-key sequences and ambiguous fallback.
type Chord struct {
	Keys     []string
	Fallback *Command
	NextKeys map[string]LiveBinding
	Token    uint64
}

// Idle reports whether no multi-key sequence is in flight.
func (c Chord) Idle() bool { return len(c.Keys) == 0 }

// Clear resets the Chord while preserving its monotonic Token counter.
func (c Chord) Clear() Chord { return Chord{Token: c.Token} }

// Hints returns which-key continuation hints for an active Chord.
func (c Chord) Hints() []Hint {
	out := make([]Hint, 0, len(c.NextKeys))
	for k, lb := range c.NextKeys {
		label := lb.Rule.Hint
		if label == "" {
			label = lb.Capability.Hint
		}
		if label == "" {
			label = lb.Capability.Name
		}
		out = append(out, Hint{Key: k, Label: label, Target: lb.Capability.Owner})
	}
	return out
}

// Candidate records one binding considered during key resolution for debugging.
type Candidate struct {
	Rule   BindingRule
	Depth  int
	Active bool
}

// KeyTrace preserves full debugging context for one resolved key.
type KeyTrace struct {
	Key        string
	Prefix     []string
	Outcome    Outcome
	Winner     *LiveBinding
	Candidates []Candidate
	Note       string
}

// Effect represents one side effect emitted outside pure Value Objects.
type Effect struct {
	Kind    string // "timeout" | "passToWidget" | "pty.attach" | "pty.detach" | "pty.resize" | "async"
	Token   uint64
	NodeID  string
	PaneID  string
	Key     KeyEvent
	Width   int
	Height  int
	Slot    string
	Payload Map
}

// StepTrace records one atomic step executed during an ActionRun.
type StepTrace struct {
	Verb    string
	Owner   Ref
	Skipped bool
	Err     string
}

// RunState is the immutable value object threaded across composedOf steps.
type RunState struct {
	Screen  Screen
	Values  Map
	Effects []Effect
	Steps   []StepTrace
	Err     error
}

// WithScreen returns a copy with s.
func (rs RunState) WithScreen(s Screen) RunState { rs.Screen = s; return rs }

// WithValue stores v under "$prev" and (when name != "") "$step.<name>".
func (rs RunState) WithValue(name string, v any) RunState {
	next := make(Map, len(rs.Values)+2)
	maps.Copy(next, rs.Values)
	next["$prev"] = v
	if name != "" {
		next["$step."+name] = v
	}
	rs.Values = next
	return rs
}

// WithEffect appends one or more side effects.
func (rs RunState) WithEffect(fx ...Effect) RunState {
	rs.Effects = append(slices.Clone(rs.Effects), fx...)
	return rs
}

// WithStep appends one StepTrace entry.
func (rs RunState) WithStep(st StepTrace) RunState {
	rs.Steps = append(slices.Clone(rs.Steps), st)
	return rs
}

// Fail records an error and short-circuits remaining steps.
func (rs RunState) Fail(err error) RunState { rs.Err = err; return rs }

// Evaluation is the rich result object returned by actions.Evaluate(ev, screen).
type Evaluation struct {
	outcome   Outcome
	screen    Screen
	command   *Command
	replay    bool
	timeoutFx *Effect
	chain     ResponderChain
	trace     KeyTrace
}

// NewEvaluation constructs an Evaluation result object.
func NewEvaluation(outcome Outcome, screen Screen, cmd *Command, replay bool, timeoutFx *Effect, chain ResponderChain, trace KeyTrace) Evaluation {
	return Evaluation{
		outcome:   outcome,
		screen:    screen,
		command:   cmd,
		replay:    replay,
		timeoutFx: timeoutFx,
		chain:     chain,
		trace:     trace,
	}
}

func (e Evaluation) Outcome() Outcome        { return e.outcome }
func (e Evaluation) Ready() bool             { return e.outcome == OutcomeMatched && e.command != nil }
func (e Evaluation) Pending() bool           { return e.outcome == OutcomePending }
func (e Evaluation) PassThrough() bool       { return e.outcome == OutcomePassThrough }
func (e Evaluation) NeedsReplay() bool       { return e.replay }
func (e Evaluation) Screen() Screen          { return e.screen }
func (e Evaluation) Chain() ResponderChain   { return e.chain }
func (e Evaluation) Help() []LiveBinding     { return slices.Clone(e.chain.Bindings) }
func (e Evaluation) Shadowed() []LiveBinding { return slices.Clone(e.chain.Shadowed) }
func (e Evaluation) Trace() KeyTrace         { return e.trace }

// Command returns the resolved Command when Ready().
func (e Evaluation) Command() (Command, bool) {
	if e.command == nil {
		return Command{}, false
	}
	return *e.command, true
}

// TimeoutEffect returns the timer Effect when Pending().
func (e Evaluation) TimeoutEffect() (Effect, bool) {
	if e.timeoutFx == nil {
		return Effect{}, false
	}
	return *e.timeoutFx, true
}

// ActionRun is the accumulating result object returned by actions.Execute(eval) / actions.Cancel(run).
type ActionRun struct {
	state     RunState
	completed bool
	cancelled bool
	resumeFn  func(RunState, EffectResultEvent) ActionRun
}

// NewActionRun constructs an ActionRun result object.
func NewActionRun(state RunState, completed bool, resumeFn func(RunState, EffectResultEvent) ActionRun) ActionRun {
	return ActionRun{state: state, completed: completed, resumeFn: resumeFn}
}

func (r ActionRun) Screen() Screen { return r.state.Screen }
func (r ActionRun) Values() Map {
	out := make(Map, len(r.state.Values))
	maps.Copy(out, r.state.Values)
	return out
}
func (r ActionRun) Effects() []Effect  { return slices.Clone(r.state.Effects) }
func (r ActionRun) Steps() []StepTrace { return slices.Clone(r.state.Steps) }
func (r ActionRun) Completed() bool    { return r.completed }
func (r ActionRun) Cancelled() bool    { return r.cancelled }
func (r ActionRun) Failed() bool       { return r.state.Err != nil }
func (r ActionRun) Err() error         { return r.state.Err }
func (r ActionRun) State() RunState    { return r.state }

// ErrorToast converts the run's error into a Toast notification.
func (r ActionRun) ErrorToast() Toast {
	if r.state.Err == nil {
		return Toast{}
	}
	return Toast{Message: r.state.Err.Error(), Tone: "error"}
}

// Resume continues an ActionRun after an async Effect completes.
func (r ActionRun) Resume(ev EffectResultEvent) ActionRun {
	if r.resumeFn == nil {
		return r
	}
	return r.resumeFn(r.state, ev)
}

// MarkCancelled returns a cancelled copy of ActionRun.
func (r ActionRun) MarkCancelled() ActionRun {
	r.cancelled = true
	r.completed = true
	return r
}
