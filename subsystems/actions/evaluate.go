// Package actions owns the ResponderChain (Child -> Parent -> Top Z Layer ->
// App, first claim wins), the multi-key Chord trie, and the composedOf step
// executor behind the actions facade: Evaluate, Execute, Cancel.
package actions

import (
	"maps"
	"slices"
	"strings"
	"unicode"

	"ofam.dev/matomeru/subsystems/values"
	"ofam.dev/ochazuke/trie"
)

// StepFunc is one engine-registered global step handler (store reads such as
// records.related, route.open, ui.notify, ui.pick).
type StepFunc = func(values.RunState, values.Args) values.RunState

// WildcardNoun is the NounKind whose bindings every record noun inherits.
const WildcardNoun = "*"

// Engine evaluates input against the live ResponderChain and executes the
// resulting commands as threaded RunState steps.
type Engine struct {
	catalog values.CatalogReader
	appRoot values.Capable
	globals map[string]StepFunc
}

// New builds an Engine over a catalog, an optional app root responder, and
// global step handlers.
func New(cat values.CatalogReader, appRoot values.Capable, globals map[string]StepFunc) *Engine {
	g := make(map[string]StepFunc, len(globals))
	maps.Copy(g, globals)
	return &Engine{catalog: cat, appRoot: appRoot, globals: g}
}

// Evaluate resolves one InputEvent against the Screen's top Z layer.
func (e *Engine) Evaluate(ev values.InputEvent, screen values.Screen) values.Evaluation {
	chain := e.Chain(screen)
	switch in := ev.(type) {
	case values.KeyEvent:
		return e.evalKey(in, screen, chain)
	case values.TimeoutEvent:
		return evalTimeout(in, screen, chain)
	case values.CommandEvent:
		cmd := in.Command
		trace := values.KeyTrace{Outcome: values.OutcomeMatched, Note: "command"}
		return values.NewEvaluation(values.OutcomeMatched, screen, &cmd, false, nil, chain, trace)
	}
	trace := values.KeyTrace{Outcome: values.OutcomeUnmatched, Note: "event not evaluated by actions"}
	return values.NewEvaluation(values.OutcomeUnmatched, screen, nil, false, nil, chain, trace)
}

// path walks the focused path of the top Z layer only, then the app root.
// Layers below Top().Z are never visited: the top layer traps input.
func (e *Engine) path(screen values.Screen) []values.Capable {
	path := screen.Top().Page.FocusedPath()
	if e.appRoot != nil {
		path = append(path, e.appRoot)
	}
	return path
}

// Chain builds the live ResponderChain for screen.
func (e *Engine) Chain(screen values.Screen) values.ResponderChain {
	path := e.path(screen)
	byName := map[string]values.Capability{}
	for _, obj := range path {
		for _, c := range obj.Capabilities() {
			if _, taken := byName[c.Name]; !taken {
				byName[c.Name] = c
			}
		}
	}
	all := e.captureBindings(byName)
	for depth, obj := range path {
		all = append(all, e.objectBindings(depth, obj)...)
	}
	sortByPrecedence(all)
	live, shadowed := partitionShadowed(all)
	return values.ResponderChain{Path: path, ByName: byName, Bindings: live, Shadowed: shadowed}
}

func (e *Engine) open() values.Catalog {
	if e.catalog == nil {
		return values.Catalog{}
	}
	return e.catalog.Open()
}

func (e *Engine) profile(kind string) values.NounProfile {
	if e.catalog == nil {
		return values.NewNounProfile(kind, nil, nil, nil, nil)
	}
	return e.catalog.ForNoun(kind)
}

func (e *Engine) captureBindings(byName map[string]values.Capability) []values.LiveBinding {
	var out []values.LiveBinding
	for _, rule := range e.open().CaptureBindings() {
		if rule.Unbind {
			continue
		}
		c, ok := byName[rule.Verb]
		if !ok {
			c, ok = e.staticCapability(rule.Verb, "", values.Ref{})
		}
		if ok {
			out = append(out, values.LiveBinding{Keys: rule.Keys, Class: rule.Class, Rule: rule, Capability: c, Capture: true})
		}
	}
	return out
}

func (e *Engine) objectBindings(depth int, obj values.Capable) []values.LiveBinding {
	live := map[string]values.Capability{}
	for _, c := range obj.Capabilities() {
		live[c.Name] = c
	}
	rules := e.profile(obj.NounKind()).Bindings(obj.LocalMode())
	if _, isRecord := obj.(values.Record); isRecord {
		rules = append(rules, e.profile(WildcardNoun).Bindings(obj.LocalMode())...)
	}
	unbound := map[string]bool{}
	for _, r := range rules {
		if r.Unbind {
			unbound[ruleSig(r)] = true
		}
	}
	var out []values.LiveBinding
	for _, r := range rules {
		if r.Unbind || unbound[ruleSig(r)] {
			continue
		}
		c, ok := live[r.Verb]
		if !ok {
			c, ok = e.staticCapability(r.Verb, obj.NounKind(), obj.Ref())
		}
		if ok {
			out = append(out, values.LiveBinding{Keys: r.Keys, Class: r.Class, Rule: r, Capability: c, Depth: depth})
		}
	}
	return out
}

// staticCapability makes a composed catalog verb or a global step bindable
// by an object that does not offer it as a live method.
func (e *Engine) staticCapability(verb, noun string, owner values.Ref) (values.Capability, bool) {
	if vs, ok := e.open().Verb(verb); ok && vs.IsComposed() && nounMatches(vs.NounKind, noun) {
		return values.Capability{Name: verb, Hint: vs.Description, Owner: owner}, true
	}
	if _, ok := e.globals[verb]; ok {
		return values.Capability{Name: verb, Owner: owner}, true
	}
	return values.Capability{}, false
}

func nounMatches(verbNoun, objNoun string) bool {
	return objNoun == "" || verbNoun == "" || verbNoun == WildcardNoun || verbNoun == objNoun
}

func ruleSig(r values.BindingRule) string {
	if len(r.Keys) > 0 {
		return "keys:" + strings.Join(r.Keys, " ")
	}
	return "class:" + r.Class
}

func bindingSig(lb values.LiveBinding) string { return ruleSig(lb.Rule) }

// classRank orders key classes from most to least specific; exact keys rank 0.
var classRank = map[string]int{"digit": 1, "alpha": 2, "printable": 3, "paste": 4, "any": 5}

func specificity(lb values.LiveBinding) int {
	if len(lb.Keys) > 0 {
		return 0
	}
	if r, ok := classRank[lb.Class]; ok {
		return r
	}
	return len(classRank) + 1
}

func captureRank(lb values.LiveBinding) int {
	if lb.Capture {
		return 0
	}
	return 1
}

// sortByPrecedence orders bindings: capture first, then depth ascending, then
// exact keys before classes (digit > alpha > printable > paste > any).
func sortByPrecedence(all []values.LiveBinding) {
	slices.SortStableFunc(all, func(a, b values.LiveBinding) int {
		if d := captureRank(a) - captureRank(b); d != 0 {
			return d
		}
		if d := a.Depth - b.Depth; d != 0 {
			return d
		}
		return specificity(a) - specificity(b)
	})
}

// partitionShadowed splits precedence-ordered bindings into the live table
// and the bindings an earlier claim shadowed.
func partitionShadowed(all []values.LiveBinding) (live, shadowed []values.LiveBinding) {
	claimed := map[string]values.Ref{}
	var classes []values.LiveBinding
	for _, lb := range all {
		owner, hit := claimed[bindingSig(lb)]
		if !hit {
			owner, hit = shadowingClass(classes, lb)
		}
		if hit {
			by := owner
			lb.ShadowedBy = &by
			shadowed = append(shadowed, lb)
			continue
		}
		claimed[bindingSig(lb)] = lb.Capability.Owner
		if len(lb.Keys) == 0 {
			classes = append(classes, lb)
		}
		live = append(live, lb)
	}
	return live, shadowed
}

// shadowingClass reports an earlier class binding that claims lb's first key
// (a child "printable" swallowing a parent's exact "j").
func shadowingClass(classes []values.LiveBinding, lb values.LiveBinding) (values.Ref, bool) {
	if len(lb.Keys) == 0 {
		return values.Ref{}, false
	}
	probe := values.KeyEvent{Key: lb.Keys[0]}
	for _, c := range classes {
		if classMatches(c.Class, probe) {
			return c.Capability.Owner, true
		}
	}
	return values.Ref{}, false
}

func keyText(ev values.KeyEvent) string {
	if ev.Text != "" {
		return ev.Text
	}
	return ev.Key
}

func singleRune(ev values.KeyEvent) (rune, bool) {
	r := []rune(keyText(ev))
	if len(r) != 1 {
		return 0, false
	}
	return r[0], true
}

// classMatches reports whether a key class claims ev.
func classMatches(class string, ev values.KeyEvent) bool {
	switch class {
	case "any":
		return true
	case "paste":
		return ev.Key == "paste"
	}
	r, ok := singleRune(ev)
	if !ok {
		return false
	}
	switch class {
	case "printable":
		return unicode.IsPrint(r)
	case "alpha":
		return unicode.IsLetter(r)
	case "digit":
		return unicode.IsDigit(r)
	}
	return false
}

// level is one precedence group of the live table: the capture group, then
// one group per depth.
type level struct {
	exact   *trie.Trie[values.LiveBinding]
	classes []values.LiveBinding
}

func groupLevels(live []values.LiveBinding) []level {
	var out []level
	var entries []trie.Entry[values.LiveBinding]
	var classes []values.LiveBinding
	flush := func() {
		if len(entries) > 0 || len(classes) > 0 {
			out = append(out, level{exact: trie.Build(entries), classes: classes})
		}
		entries, classes = nil, nil
	}
	for i, lb := range live {
		if i > 0 && (live[i-1].Capture != lb.Capture || live[i-1].Depth != lb.Depth) {
			flush()
		}
		if len(lb.Keys) > 0 {
			entries = append(entries, trie.Entry[values.LiveBinding]{Keys: lb.Keys, Value: lb})
		} else {
			classes = append(classes, lb)
		}
	}
	flush()
	return out
}

func (lv level) classMatch(ev values.KeyEvent) (values.LiveBinding, bool) {
	for _, lb := range lv.classes {
		if classMatches(lb.Class, ev) {
			return lb, true
		}
	}
	return values.LiveBinding{}, false
}

func (e *Engine) evalKey(ev values.KeyEvent, screen values.Screen, chain values.ResponderChain) values.Evaluation {
	chord := screen.Chord()
	if ev.Key == "esc" && !chord.Idle() {
		return finish(values.OutcomeCancelled, ev, screen.WithChord(chord.Clear()), nil, chain, nil, "chord cancelled")
	}
	for _, lv := range groupLevels(chain.Bindings) {
		if res := lv.exact.Step(chord.Keys, ev.Key); res.Kind != trie.None {
			return stepResult(ev, screen, chain, res)
		}
		if !chord.Idle() {
			continue
		}
		if lb, ok := lv.classMatch(ev); ok {
			cmd := commandFor(lb, ev, true)
			return finish(values.OutcomeMatched, ev, screen, &cmd, chain, &lb, "class "+lb.Class)
		}
	}
	if !chord.Idle() {
		return brokenChord(ev, screen, chain)
	}
	if len(chain.Path) > 0 && chain.Path[0].LocalMode() == "terminal" {
		return finish(values.OutcomePassThrough, ev, screen, nil, chain, nil, "terminal leaf")
	}
	return finish(values.OutcomeUnmatched, ev, screen, nil, chain, nil, "no live binding")
}

func stepResult(ev values.KeyEvent, screen values.Screen, chain values.ResponderChain, res trie.Result[values.LiveBinding]) values.Evaluation {
	chord := screen.Chord()
	if res.Kind == trie.Exact {
		cmd := commandFor(*res.Value, ev, false)
		return finish(values.OutcomeMatched, ev, screen.WithChord(chord.Clear()), &cmd, chain, res.Value, "exact")
	}
	next := values.Chord{
		Keys:     append(slices.Clone(chord.Keys), ev.Key),
		Fallback: chord.Fallback,
		NextKeys: res.NextKeys,
		Token:    chord.Token + 1,
	}
	if res.Kind == trie.Ambiguous {
		fb := commandFor(*res.Value, ev, false)
		next.Fallback = &fb
	}
	fx := values.Effect{Kind: "timeout", Token: next.Token}
	trace := traceFor(ev, chord.Keys, values.OutcomePending, chain, res.Value, res.Kind.String())
	return values.NewEvaluation(values.OutcomePending, screen.WithChord(next), nil, false, &fx, chain, trace)
}

func brokenChord(ev values.KeyEvent, screen values.Screen, chain values.ResponderChain) values.Evaluation {
	chord := screen.Chord()
	cleared := screen.WithChord(chord.Clear())
	if chord.Fallback == nil {
		return finish(values.OutcomeUnmatched, ev, cleared, nil, chain, nil, "broken prefix")
	}
	cmd := *chord.Fallback
	trace := traceFor(ev, chord.Keys, values.OutcomeMatched, chain, nil, "fallback fired; replay key")
	return values.NewEvaluation(values.OutcomeMatched, cleared, &cmd, true, nil, chain, trace)
}

func evalTimeout(ev values.TimeoutEvent, screen values.Screen, chain values.ResponderChain) values.Evaluation {
	chord := screen.Chord()
	if chord.Token != ev.Token || chord.Fallback == nil {
		trace := values.KeyTrace{Prefix: chord.Keys, Outcome: values.OutcomeUnmatched, Note: "stale timeout"}
		return values.NewEvaluation(values.OutcomeUnmatched, screen, nil, false, nil, chain, trace)
	}
	cmd := *chord.Fallback
	trace := values.KeyTrace{Prefix: chord.Keys, Outcome: values.OutcomeMatched, Note: "timeout fallback"}
	return values.NewEvaluation(values.OutcomeMatched, screen.WithChord(chord.Clear()), &cmd, false, nil, chain, trace)
}

func commandFor(lb values.LiveBinding, ev values.KeyEvent, byClass bool) values.Command {
	args := make(values.Args, len(lb.Rule.Args)+1)
	maps.Copy(args, lb.Rule.Args)
	if byClass {
		args["text"] = keyText(ev)
	}
	return values.Command{Verb: lb.Rule.Verb, Args: args, Owner: lb.Capability.Owner}
}

func finish(out values.Outcome, ev values.KeyEvent, screen values.Screen, cmd *values.Command, chain values.ResponderChain, winner *values.LiveBinding, note string) values.Evaluation {
	trace := traceFor(ev, screen.Chord().Keys, out, chain, winner, note)
	return values.NewEvaluation(out, screen, cmd, false, nil, chain, trace)
}

func traceFor(ev values.KeyEvent, prefix []string, out values.Outcome, chain values.ResponderChain, winner *values.LiveBinding, note string) values.KeyTrace {
	cands := make([]values.Candidate, 0, len(chain.Bindings)+len(chain.Shadowed))
	for _, lb := range chain.Bindings {
		cands = append(cands, values.Candidate{Rule: lb.Rule, Depth: lb.Depth, Active: true})
	}
	for _, lb := range chain.Shadowed {
		cands = append(cands, values.Candidate{Rule: lb.Rule, Depth: lb.Depth})
	}
	return values.KeyTrace{Key: ev.Key, Prefix: slices.Clone(prefix), Outcome: out, Winner: winner, Candidates: cands, Note: note}
}
