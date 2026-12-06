// Package catalog is the clean-room catalog subsystem: one Engine holding
// every verb, binding rule and route, read as values.NounProfile and
// values.Catalog aggregates. Instances are data: the bundled verbs
// (defaults/verbs), the bundled routes (defaults/routes) and this package's
// own verbs.json and bindings.json.
package catalog

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"

	"ofam.dev/matomeru/subsystems/values"
)

// BindingKind is the noun kind of the record a Bind or Unbind SaveResult carries.
const BindingKind = "binding"

// VerbKind is the noun kind of the record a RegisterVerb SaveResult carries.
const VerbKind = "verb"

// Engine is the live catalog. It implements values.CatalogReader and
// values.CatalogWriter; every read is a snapshot of the current revision.
//
// A profile holds the rows declared for exactly its noun kind. The wildcard
// kind "*" is a profile of its own (ForNoun("*")): the rows every record
// shares, which a context chain reads after the focused noun's own.
type Engine struct {
	mu       sync.RWMutex
	rev      int64
	verbs    []values.VerbSpec
	verbAt   map[string]int
	bindings []values.BindingRule
	routes   []values.RouteSpec
}

var (
	_ values.CatalogReader = (*Engine)(nil)
	_ values.CatalogWriter = (*Engine)(nil)
)

// NewEmpty returns an Engine with no verbs, bindings or routes.
func NewEmpty() *Engine { return &Engine{verbAt: map[string]int{}} }

// New returns an Engine loaded with the prototype verbs and default bindings
// of this package, then the bundled Matomeru verbs (which replace a prototype
// verb of the same ID) and the bundled routes.
func New() (*Engine, error) {
	e := NewEmpty()
	seedVerbs, err := seedVerbs()
	if err != nil {
		return nil, err
	}
	bundledVerbs, err := bundledVerbs()
	if err != nil {
		return nil, err
	}
	for _, v := range slices.Concat(seedVerbs, bundledVerbs) {
		if _, err := e.RegisterVerb(v); err != nil {
			return nil, err
		}
	}
	if e.routes, err = bundledRoutes(); err != nil {
		return nil, err
	}
	rules, err := seedBindings()
	if err != nil {
		return nil, err
	}
	for _, rule := range rules {
		if _, err := e.Bind(rule); err != nil {
			return nil, err
		}
	}
	e.rev = 0
	return e, nil
}

// MustNew is New for the embedded data, which a test proves loads.
func MustNew() *Engine {
	e, err := New()
	if err != nil {
		panic("subsystems/catalog: " + err.Error())
	}
	return e
}

// Rev returns the catalog revision: it grows by one with every change.
func (e *Engine) Rev() int64 {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.rev
}

// ForNoun returns the profile of one noun kind at the current revision.
func (e *Engine) ForNoun(kind string) values.NounProfile {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.profile(kind)
}

// Open returns the whole catalog at the current revision.
func (e *Engine) Open() values.Catalog {
	e.mu.RLock()
	defer e.mu.RUnlock()
	profiles := map[string]values.NounProfile{}
	for _, kind := range e.kinds() {
		profiles[kind] = e.profile(kind)
	}
	var captures []values.BindingRule
	for _, b := range e.bindings {
		if b.Capture {
			captures = append(captures, cloneRule(b))
		}
	}
	return values.NewCatalog(e.verbs, profiles, captures, e)
}

// RegisterVerb adds a verb (atomic or composedOf), or replaces the verb with
// the same ID. NounKind and Method are read from the ID when left empty.
func (e *Engine) RegisterVerb(v values.VerbSpec) (values.SaveResult, error) {
	if v.ID == "" {
		return values.SaveResult{}, errors.New("catalog: a verb needs an id")
	}
	noun, method := SplitVerbID(v.ID)
	if v.NounKind == "" {
		v.NounKind = noun
	}
	if v.Method == "" {
		v.Method = method
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if i, ok := e.verbAt[v.ID]; ok {
		e.verbs[i] = v
	} else {
		e.verbAt[v.ID] = len(e.verbs)
		e.verbs = append(e.verbs, v)
	}
	e.rev++
	rec := verbRecord(v)
	return values.NewSaveResult(rec, e.rev, slices.Sorted(maps.Keys(rec.Raw()))), nil
}

// Bind adds a binding rule, or replaces the rule with the same noun kind,
// mode, keys, class and capture flag.
func (e *Engine) Bind(rule values.BindingRule) (values.SaveResult, error) {
	if err := checkRule(rule); err != nil {
		return values.SaveResult{}, err
	}
	rule = cloneRule(rule)
	e.mu.Lock()
	defer e.mu.Unlock()
	id := ruleID(rule)
	if i := slices.IndexFunc(e.bindings, func(b values.BindingRule) bool { return ruleID(b) == id }); i >= 0 {
		e.bindings[i] = rule
	} else {
		e.bindings = append(e.bindings, rule)
	}
	e.rev++
	return e.saved(rule), nil
}

// Unbind removes the rule with the same noun kind, mode, keys, class and
// capture flag. Removing a rule that is not there changes nothing and keeps
// the revision.
func (e *Engine) Unbind(rule values.BindingRule) (values.SaveResult, error) {
	if err := checkRule(rule); err != nil {
		return values.SaveResult{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	id := ruleID(rule)
	before := len(e.bindings)
	e.bindings = slices.DeleteFunc(e.bindings, func(b values.BindingRule) bool { return ruleID(b) == id })
	if len(e.bindings) == before {
		return values.NewSaveResult(ruleRecord(rule), e.rev, nil), nil
	}
	e.rev++
	return e.saved(rule), nil
}

// SplitVerbID splits "noun.method.path" at its first dot. An ID with no dot
// has no noun kind and is its own method.
func SplitVerbID(id string) (nounKind, method string) {
	noun, method, ok := strings.Cut(id, ".")
	if !ok {
		return "", id
	}
	return noun, method
}

func (e *Engine) profile(kind string) values.NounProfile {
	var verbs []values.VerbSpec
	for _, v := range e.verbs {
		if v.NounKind == kind {
			verbs = append(verbs, v)
		}
	}
	var bindings []values.BindingRule
	for _, b := range e.bindings {
		if b.NounKind == kind {
			bindings = append(bindings, cloneRule(b))
		}
	}
	var routes []values.RouteSpec
	for _, r := range e.routes {
		if r.SubjectKind == kind {
			routes = append(routes, r)
		}
	}
	return values.NewNounProfile(kind, verbs, bindings, routes, e)
}

// kinds lists every noun kind a verb, binding or route names, in first-seen order.
func (e *Engine) kinds() []string {
	var out []string
	seen := map[string]bool{}
	add := func(kind string) {
		if !seen[kind] {
			seen[kind] = true
			out = append(out, kind)
		}
	}
	for _, v := range e.verbs {
		add(v.NounKind)
	}
	for _, b := range e.bindings {
		add(b.NounKind)
	}
	for _, r := range e.routes {
		add(r.SubjectKind)
	}
	return out
}

func (e *Engine) saved(rule values.BindingRule) values.SaveResult {
	rec := ruleRecord(rule)
	return values.NewSaveResult(rec, e.rev, slices.Sorted(maps.Keys(rec.Raw())))
}

func checkRule(rule values.BindingRule) error {
	if rule.NounKind == "" {
		return errors.New("catalog: a binding rule needs a nounKind")
	}
	if len(rule.Keys) == 0 && rule.Class == "" {
		return errors.New("catalog: a binding rule needs keys or a class")
	}
	return nil
}

// ruleID names a rule by where it fires: two rules with the same ID cannot both be bound.
func ruleID(rule values.BindingRule) string {
	capture := ""
	if rule.Capture {
		capture = "capture"
	}
	return strings.Join([]string{rule.NounKind, rule.Mode, capture, rule.Class, strings.Join(rule.Keys, " ")}, "|")
}

func cloneRule(rule values.BindingRule) values.BindingRule {
	rule.Keys = slices.Clone(rule.Keys)
	if rule.Args != nil {
		rule.Args = maps.Clone(rule.Args)
	}
	return rule
}

// ruleRecord shows a rule as a record: every field of the rule is a field of the record.
func ruleRecord(rule values.BindingRule) values.Record {
	raw := values.Map{
		"nounKind": rule.NounKind,
		"mode":     rule.Mode,
		"keys":     slices.Clone(rule.Keys),
		"class":    rule.Class,
		"verb":     rule.Verb,
		"args":     map[string]any(cloneRule(rule).Args),
		"capture":  rule.Capture,
		"unbind":   rule.Unbind,
		"hint":     rule.Hint,
	}
	ref := values.Ref{Kind: BindingKind, ID: ruleID(rule)}
	return values.NewRecord(ref, values.Schema{Kind: BindingKind}, raw, nil, nil)
}

// verbRecord shows a verb as a record: every field of the verb is a field of the record.
func verbRecord(v values.VerbSpec) values.Record {
	raw := values.Map{
		"id":          v.ID,
		"nounKind":    v.NounKind,
		"method":      v.Method,
		"description": v.Description,
		"params":      slices.Clone(v.Params),
		"composedOf":  slices.Clone(v.ComposedOf),
	}
	ref := values.Ref{Kind: VerbKind, ID: v.ID}
	return values.NewRecord(ref, values.Schema{Kind: VerbKind}, raw, nil, nil)
}
