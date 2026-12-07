// Package actions owns the ResponderChain (Child -> Parent -> Top Z Layer ->
// App, first claim wins), the multi-key Chord trie, and the composedOf step
// executor behind actions.Actions: Evaluate, Execute, Cancel.
package actions

import (
	"maps"
	"slices"
	"strings"
	"unicode"

	"ofam.dev/matomeru/subsystems/capabilities"
	"ofam.dev/matomeru/subsystems/values"
	"ofam.dev/ochazuke/trie"
)

// StepFunc is one engine-registered global step handler (store reads such as
// records.related, route.open, ui.notify, ui.pick).
type StepFunc = func(values.RunState, values.Args) values.RunState

// WildcardNoun is the NounKind whose bindings every record noun inherits.
const WildcardNoun = "*"

// engine evaluates input against the live ResponderChain and executes the
// resulting commands as threaded RunState steps.
type engine struct {
	catalog values.CatalogReader
	appRoot values.Capable
	globals map[string]StepFunc
}

// newEngine builds an engine over a catalog, an optional app root responder, and
// global step handlers.
func newEngine(cat values.CatalogReader, appRoot values.Capable, globals map[string]StepFunc) *engine {
	g := make(map[string]StepFunc, len(globals))
	maps.Copy(g, globals)
	return &engine{catalog: cat, appRoot: appRoot, globals: g}
}

// Evaluate resolves one InputEvent against the Screen's top Z layer.
func (e *engine) Evaluate(ev values.InputEvent, screen values.Screen) values.Evaluation {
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

// Chain builds the live ResponderChain for screen.
func (e *engine) Chain(screen values.Screen) values.ResponderChain {
	path := screen.ResponderPath(e.appRoot)
	return newBindingTable(e.open(), e.globals).Build(path)
}

// BindingTable combines live capabilities with the catalog's binding rules.
type BindingTable struct {
	catalog values.Catalog
	globals map[string]StepFunc
}

func newBindingTable(cat values.Catalog, globals map[string]StepFunc) BindingTable {
	return BindingTable{catalog: cat, globals: globals}
}

// Build resolves bindings in precedence order against the focused path.
func (t BindingTable) Build(path []values.Capable) values.ResponderChain {
	byName := capabilities.Mapping(path)
	all := t.captureBindings(path, byName)
	if len(path) > 0 && !passThroughKeys(path[0]) {
		focusMode := focusedMode(path)
		for depth, obj := range path {
			all = append(all, t.objectBindings(depth, obj, focusMode)...)
		}
	}
	maxDepth, scopeOwner := exclusiveKeyScope(path)
	sortByPrecedence(all)
	live, shadowed := partitionShadowed(all, maxDepth, scopeOwner)
	return values.NewResponderChain(path, byName, live, shadowed)
}

// exclusiveKeyScope bounds ordinary dispatch at the first exclusive responder
// or its declared enclosing scope. Candidates outside it remain inspectable.
func exclusiveKeyScope(path []values.Capable) (int, values.Ref) {
	for depth, obj := range path {
		if !exclusiveKeys(obj) {
			continue
		}
		if scoped, ok := obj.(interface{ KeyScope() values.Ref }); ok {
			scope := scoped.KeyScope()
			if offset := slices.IndexFunc(path[depth:], func(r values.Capable) bool { return r.Ref() == scope }); offset >= 0 {
				return depth + offset, obj.Ref()
			}
		}
		return depth, obj.Ref()
	}
	return len(path), values.Ref{}
}

func (e *engine) open() values.Catalog {
	if e.catalog == nil {
		return values.Catalog{}
	}
	return e.catalog.Open()
}

func (t BindingTable) captureBindings(path []values.Capable, byName map[string]values.Capability) []values.LiveBinding {
	var out []values.LiveBinding
	focusMode := focusedMode(path)
	for _, rule := range t.catalog.CaptureBindings() {
		if rule.Unbind || !captureInPath(rule, path) || slices.Contains(rule.ExceptModes, focusMode) {
			continue
		}
		c, ok := byName[rule.Verb]
		if !ok {
			c, ok = t.staticCapability(rule.Verb, values.Ref{})
		}
		if ok {
			depth := captureDepth(path, c.Owner, rule.NounKind)
			if rule.Mode != "" && (depth < 0 || path[depth].NounKind() != rule.NounKind || path[depth].LocalMode() != rule.Mode) {
				continue
			}
			out = append(out, values.LiveBinding{Keys: rule.Keys, Class: rule.Class, Rule: rule, Capability: c, Depth: depth, Capture: true})
		}
	}
	return out
}

func captureInPath(rule values.BindingRule, path []values.Capable) bool {
	if rule.NounKind == "" {
		return true
	}
	for _, responder := range path {
		if responder.NounKind() == rule.NounKind && (rule.Mode == "" || rule.Mode == responder.LocalMode()) {
			return true
		}
	}
	return false
}

func captureDepth(path []values.Capable, owner values.Ref, noun string) int {
	for depth, obj := range path {
		if !owner.IsZero() && owner == obj.Ref() {
			return depth
		}
	}
	for depth, obj := range path {
		if noun == obj.NounKind() {
			return depth
		}
	}
	return len(path) - 1
}

func (t BindingTable) objectBindings(depth int, obj values.Capable, focusMode string) []values.LiveBinding {
	live := map[string]values.Capability{}
	for _, c := range obj.Capabilities() {
		live[c.Name] = c
	}
	base := ""
	if scoped, ok := obj.(interface{ BaseMode() string }); ok {
		base = scoped.BaseMode()
	}
	rules := modeBindings(t.catalog.Noun(obj.NounKind()), obj.LocalMode(), base)
	if _, isRecord := obj.(values.Record); isRecord {
		rules = append(rules, modeBindings(t.catalog.Noun(WildcardNoun), obj.LocalMode(), base)...)
	}
	unbound := map[string]bool{}
	for _, r := range rules {
		if r.Unbind && !slices.Contains(r.ExceptModes, focusMode) {
			unbound[ruleSig(r)] = true
		}
	}
	var out []values.LiveBinding
	for _, r := range rules {
		if r.Unbind || unbound[ruleSig(r)] || slices.Contains(r.ExceptModes, focusMode) {
			continue
		}
		c, ok := live[r.Verb]
		if !ok {
			c, ok = t.staticCapability(r.Verb, obj.Ref())
		}
		if ok {
			out = append(out, values.LiveBinding{Keys: r.Keys, Class: r.Class, Rule: r, Capability: c, Depth: depth})
		}
	}
	return out
}

// modeBindings resolves a declared base after the region's own rules.
func modeBindings(profile values.NounProfile, mode, base string) []values.BindingRule {
	rules := profile.Bindings(mode)
	if base == "" || base == mode {
		return rules
	}
	var specific, shared []values.BindingRule
	overrides := make(map[string]bool)
	for _, rule := range rules {
		if rule.Mode == "" {
			shared = append(shared, rule)
		} else {
			specific = append(specific, rule)
			overrides[ruleSig(rule)] = true
		}
	}
	for _, rule := range profile.Bindings(base) {
		if rule.Mode == base && !overrides[ruleSig(rule)] {
			specific = append(specific, rule)
		}
	}
	return append(specific, shared...)
}

// staticCapability resolves explicitly scoped binding rows to a composed
// catalog verb or global step. The rule owns the input context and the
// verb keeps its catalog identity.
func (t BindingTable) staticCapability(verb string, owner values.Ref) (values.Capability, bool) {
	if vs, ok := t.catalog.Verb(verb); ok && vs.IsComposed() {
		return values.Capability{Name: verb, Hint: vs.Description, Owner: owner}, true
	}
	if _, ok := t.globals[verb]; ok {
		return values.Capability{Name: verb, Owner: owner}, true
	}
	return values.Capability{}, false
}

func ruleSig(r values.BindingRule) string {
	if len(r.Keys) > 0 {
		return "keys:" + strings.Join(r.Keys, " ")
	}
	return "class:" + r.Class
}

func bindingSig(lb values.LiveBinding) string { return ruleSig(lb.Rule) }

// KeyClass is a binding's named class of input.
type KeyClass string

// classRank orders key classes from most to least specific; exact keys rank 0.
var classRank = map[KeyClass]int{"digit": 1, "alpha": 2, "printable": 3, "paste": 4, "any": 5}

func specificity(lb values.LiveBinding) int {
	if len(lb.Keys) > 0 {
		return 0
	}
	return KeyClass(lb.Class).Rank()
}

// Rank orders named classes by decreasing specificity.
func (c KeyClass) Rank() int {
	if r, ok := classRank[c]; ok {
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
		if d := precedenceDepth(a) - precedenceDepth(b); d != 0 {
			return d
		}
		return specificity(a) - specificity(b)
	})
}

func precedenceDepth(binding values.LiveBinding) int {
	if binding.Capture {
		return 0
	}
	return binding.Depth
}

// partitionShadowed separates live bindings from candidates shadowed by an
// earlier claim or outside the exclusive key scope.
func partitionShadowed(all []values.LiveBinding, maxDepth int, scopeOwner values.Ref) (live, shadowed []values.LiveBinding) {
	claimed := map[string]values.Ref{}
	var classes []values.LiveBinding
	for _, lb := range all {
		owner, hit := claimed[bindingSig(lb)]
		if !hit {
			owner, hit = shadowingClass(classes, lb)
		}
		if !hit && !lb.Capture && lb.Depth > maxDepth {
			owner, hit = scopeOwner, true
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
		if KeyClass(c.Class).Matches(probe) {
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

// Matches reports whether the key class claims ev.
func (class KeyClass) Matches(ev values.KeyEvent) bool {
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

// DispatchLevels compiles each precedence level's exact keys and classes.
type DispatchLevels struct {
	levels []level
}

func compileDispatch(live []values.LiveBinding) DispatchLevels {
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
		if i > 0 && (live[i-1].Capture != lb.Capture || precedenceDepth(live[i-1]) != precedenceDepth(lb)) {
			flush()
		}
		if len(lb.Keys) > 0 {
			entries = append(entries, trie.Entry[values.LiveBinding]{Keys: lb.Keys, Value: lb})
		} else {
			classes = append(classes, lb)
		}
	}
	flush()
	return DispatchLevels{levels: out}
}

func (lv level) stepExact(prefix []string, key string) trie.Result[values.LiveBinding] {
	return lv.exact.Step(prefix, key)
}

func (lv level) classMatch(ev values.KeyEvent) (values.LiveBinding, bool) {
	for _, lb := range lv.classes {
		if KeyClass(lb.Class).Matches(ev) {
			return lb, true
		}
	}
	return values.LiveBinding{}, false
}

// Step takes the first exact or class match in precedence order.
func (d DispatchLevels) Step(chord values.Chord, ev values.KeyEvent) (trie.Result[values.LiveBinding], *values.LiveBinding) {
	for _, lv := range d.levels {
		if res := lv.stepExact(chord.Keys(), ev.Key); res.Kind != trie.None {
			return res, nil
		}
		if chord.Idle() {
			if binding, ok := lv.classMatch(ev); ok {
				return trie.Result[values.LiveBinding]{}, &binding
			}
		}
	}
	return trie.Result[values.LiveBinding]{}, nil
}

func (e *engine) evalKey(ev values.KeyEvent, screen values.Screen, chain values.ResponderChain) values.Evaluation {
	chord := screen.Chord()
	if ev.Key == "esc" && !chord.Idle() {
		return finish(values.OutcomeCancelled, ev, screen.WithChord(chord.Clear()), nil, chain, nil, "chord cancelled")
	}
	if command, ok := chord.CharacterCommand(); ok {
		if !KeyClass("printable").Matches(ev) {
			return finish(values.OutcomePending, ev, screen, nil, chain, nil, "awaiting one printable character")
		}
		if command.Args == nil {
			command.Args = values.Args{}
		}
		command.Args["char"] = keyText(ev)
		return finish(values.OutcomeMatched, ev, screen.WithChord(chord.Clear()), &command, chain, nil, "character captured")
	}
	dispatch := compileDispatch(chain.Bindings())
	exact, byClass := dispatch.Step(chord, ev)
	if exact.Kind != trie.None {
		return stepResult(ev, screen, chain, exact)
	}
	if byClass != nil {
		cmd := commandFor(*byClass, ev, true)
		if byClass.Rule.AwaitChar {
			return awaitCharacter(ev, screen, chain, *byClass, cmd)
		}
		return finish(values.OutcomeMatched, ev, screen, &cmd, chain, byClass, "class "+byClass.Class)
	}
	if !chord.Idle() {
		return brokenChord(ev, screen, chain)
	}
	if path := chain.Path(); len(path) > 0 && passThroughKeys(path[0]) {
		return finish(values.OutcomePassThrough, ev, screen, nil, chain, nil, "focused input sink")
	}
	return finish(values.OutcomeUnmatched, ev, screen, nil, chain, nil, "no live binding")
}

func focusedMode(path []values.Capable) string {
	if len(path) == 0 {
		return ""
	}
	return path[0].LocalMode()
}

func exclusiveKeys(obj values.Capable) bool {
	target, ok := obj.(interface{ ExclusiveKeys() bool })
	return ok && target.ExclusiveKeys()
}

func passThroughKeys(obj values.Capable) bool {
	target, ok := obj.(interface{ PassThroughKeys() bool })
	return ok && target.PassThroughKeys()
}

func stepResult(ev values.KeyEvent, screen values.Screen, chain values.ResponderChain, res trie.Result[values.LiveBinding]) values.Evaluation {
	chord := screen.Chord()
	if res.Value != nil && res.Value.Rule.AwaitChar {
		return awaitCharacter(ev, screen, chain, *res.Value, commandFor(*res.Value, ev, false))
	}
	if res.Kind == trie.Exact {
		cmd := commandFor(*res.Value, ev, false)
		return finish(values.OutcomeMatched, ev, screen.WithChord(chord.Clear()), &cmd, chain, res.Value, "exact")
	}
	var fallback *values.Command
	if res.Kind == trie.Ambiguous {
		fb := commandFor(*res.Value, ev, false)
		fallback = &fb
	}
	next := chord.Extend(ev.Key, fallback, res.NextKeys)
	fx := values.Effect{Kind: "timeout", Token: next.Token()}
	trace := traceFor(ev, chord.Keys(), values.OutcomePending, chain, res.Value, res.Kind.String())
	return values.NewEvaluation(values.OutcomePending, screen.WithChord(next), nil, false, &fx, chain, trace)
}

func awaitCharacter(ev values.KeyEvent, screen values.Screen, chain values.ResponderChain, binding values.LiveBinding, command values.Command) values.Evaluation {
	next := screen.Chord().AwaitCharacter(ev.Key, command)
	return finish(values.OutcomePending, ev, screen.WithChord(next), nil, chain, &binding, "awaiting one printable character")
}

func brokenChord(ev values.KeyEvent, screen values.Screen, chain values.ResponderChain) values.Evaluation {
	chord := screen.Chord()
	cleared := screen.WithChord(chord.Clear())
	cmd, ok := chord.Fallback()
	if !ok {
		return finish(values.OutcomeUnmatched, ev, cleared, nil, chain, nil, "broken prefix")
	}
	trace := traceFor(ev, chord.Keys(), values.OutcomeMatched, chain, nil, "fallback fired; replay key")
	return values.NewEvaluation(values.OutcomeMatched, cleared, &cmd, true, nil, chain, trace)
}

func evalTimeout(ev values.TimeoutEvent, screen values.Screen, chain values.ResponderChain) values.Evaluation {
	chord := screen.Chord()
	cmd, ok := chord.Fallback()
	if chord.Token() != ev.Token || !ok {
		trace := values.KeyTrace{Prefix: chord.Keys(), Outcome: values.OutcomeUnmatched, Note: "stale timeout"}
		return values.NewEvaluation(values.OutcomeUnmatched, screen, nil, false, nil, chain, trace)
	}
	trace := values.KeyTrace{Prefix: chord.Keys(), Outcome: values.OutcomeMatched, Note: "timeout fallback"}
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
	trace := traceFor(ev, screen.Chord().Keys(), out, chain, winner, note)
	return values.NewEvaluation(out, screen, cmd, false, nil, chain, trace)
}

func traceFor(ev values.KeyEvent, prefix []string, out values.Outcome, chain values.ResponderChain, winner *values.LiveBinding, note string) values.KeyTrace {
	cands := make([]values.Candidate, 0, len(chain.Bindings())+len(chain.Shadowed()))
	for _, lb := range chain.Bindings() {
		cands = append(cands, values.Candidate{Rule: lb.Rule, Depth: lb.Depth, Active: true})
	}
	for _, lb := range chain.Shadowed() {
		cands = append(cands, values.Candidate{Rule: lb.Rule, Depth: lb.Depth})
	}
	return values.KeyTrace{Key: ev.Key, Prefix: slices.Clone(prefix), Outcome: out, Winner: winner, Candidates: cands, Note: note}
}
