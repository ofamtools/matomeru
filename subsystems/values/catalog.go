package values

import (
	"maps"
	"slices"
)

// ParamSpec describes one named parameter of a VerbSpec.
type ParamSpec struct {
	Name        string   `json:"name"`
	Type        string   `json:"type"`
	Required    bool     `json:"required,omitempty"`
	Enum        []string `json:"enum,omitempty"`
	Description string   `json:"description,omitempty"`
}

// StepSpec is one atomic step inside a composedOf verb.
type StepSpec struct {
	Verb string `json:"verb"`
	Args Args   `json:"args,omitempty"`
	As   string `json:"as,omitempty"`
	When string `json:"when,omitempty"`
}

// VerbSpec declares one static Noun.method verb (atomic or composedOf).
type VerbSpec struct {
	ID          string      `json:"id"`
	NounKind    string      `json:"nounKind"`
	Method      string      `json:"method"`
	Description string      `json:"description,omitempty"`
	Params      []ParamSpec `json:"params,omitempty"`
	ComposedOf  []StepSpec  `json:"composedOf,omitempty"`
}

// IsComposed reports whether this verb expands into multiple atomic steps.
func (v VerbSpec) IsComposed() bool { return len(v.ComposedOf) > 0 }

// Expand resolves a verb into its ordered StepSpec list, cloning args cleanly.
func (v VerbSpec) Expand(args Args) []StepSpec {
	if !v.IsComposed() {
		cloned := make(Args, len(args))
		maps.Copy(cloned, args)
		return []StepSpec{{Verb: v.ID, Args: cloned}}
	}
	out := make([]StepSpec, len(v.ComposedOf))
	for i, step := range v.ComposedOf {
		merged := make(Args, len(step.Args)+len(args))
		maps.Copy(merged, step.Args)
		for k, val := range args {
			if _, exists := merged[k]; !exists {
				merged[k] = val
			}
		}
		step.Args = merged
		out[i] = step
	}
	return out
}

// BindingRule maps a key sequence or key class to a Noun.method for one NounKind + local Mode.
type BindingRule struct {
	NounKind    string   `json:"nounKind"`
	Mode        string   `json:"mode,omitempty"`
	Keys        []string `json:"keys,omitempty"`
	Class       string   `json:"class,omitempty"` // digit | alpha | printable | paste | any
	Verb        string   `json:"verb,omitempty"`
	Args        Args     `json:"args,omitempty"`
	AwaitChar   bool     `json:"awaitChar,omitempty"`
	Capture     bool     `json:"capture,omitempty"`
	ExceptModes []string `json:"exceptModes,omitempty"` // focused modes in which the rule does not dispatch
	Unbind      bool     `json:"unbind,omitempty"`
	Hint        string   `json:"hint,omitempty"`
}

// RouteSpec defines one route for a noun kind (matching defaults/routes/*.json).
type RouteSpec struct {
	Path         string   `json:"path"`
	SubjectKind  string   `json:"subjectKind"`
	Name         string   `json:"name"`
	Label        string   `json:"label"`
	PageTemplate string   `json:"pageTemplate"`
	FocusRef     string   `json:"focusRef,omitempty"`
	When         string   `json:"when,omitempty"`
	Fallback     []string `json:"fallback,omitempty"`
	Priority     int      `json:"priority,omitempty"`
	IsDefault    bool     `json:"isDefault,omitempty"`
}

// CatalogWriter lets Catalog and NounProfile persist verb and binding changes.
type CatalogWriter interface {
	RegisterVerb(v VerbSpec) (SaveResult, error)
	Bind(rule BindingRule) (SaveResult, error)
	Unbind(rule BindingRule) (SaveResult, error)
}

// NounProfile is the aggregate of one noun kind's verbs, bindings, and routes.
type NounProfile struct {
	kind     string
	verbs    []VerbSpec
	bindings []BindingRule
	routes   []RouteSpec
	writer   CatalogWriter
}

// NewNounProfile constructs a NounProfile aggregate.
func NewNounProfile(kind string, verbs []VerbSpec, bindings []BindingRule, routes []RouteSpec, writer CatalogWriter) NounProfile {
	return NounProfile{
		kind:     kind,
		verbs:    slices.Clone(verbs),
		bindings: slices.Clone(bindings),
		routes:   slices.Clone(routes),
		writer:   writer,
	}
}

func (np NounProfile) Kind() string        { return np.kind }
func (np NounProfile) Verbs() []VerbSpec   { return slices.Clone(np.verbs) }
func (np NounProfile) Routes() []RouteSpec { return slices.Clone(np.routes) }

// Verb returns the VerbSpec matching method (or full ID).
func (np NounProfile) Verb(method string) (VerbSpec, bool) {
	for _, v := range np.verbs {
		if v.Method == method || v.ID == method {
			return v, true
		}
	}
	return VerbSpec{}, false
}

// Bindings returns all BindingRules matching localMode (or mode-agnostic rules when rule.Mode == "").
func (np NounProfile) Bindings(localMode string) []BindingRule {
	out := make([]BindingRule, 0, len(np.bindings))
	for _, b := range np.bindings {
		if b.Capture {
			continue
		}
		if b.Mode == "" || b.Mode == localMode {
			out = append(out, b)
		}
	}
	return out
}

// Bind adds a BindingRule via the catalog writer.
func (np NounProfile) Bind(rule BindingRule) (SaveResult, error) {
	if rule.NounKind == "" {
		rule.NounKind = np.kind
	}
	if np.writer == nil {
		return SaveResult{}, nil
	}
	return np.writer.Bind(rule)
}

// RegisterVerb adds (or replaces) a verb of this noun kind via the catalog writer.
func (np NounProfile) RegisterVerb(v VerbSpec) (SaveResult, error) {
	if v.NounKind == "" {
		v.NounKind = np.kind
	}
	if np.writer == nil {
		return SaveResult{}, nil
	}
	return np.writer.RegisterVerb(v)
}

// Unbind removes a BindingRule via the catalog writer.
func (np NounProfile) Unbind(rule BindingRule) (SaveResult, error) {
	if rule.NounKind == "" {
		rule.NounKind = np.kind
	}
	if np.writer == nil {
		return SaveResult{}, nil
	}
	return np.writer.Unbind(rule)
}

// Catalog is the full aggregate of all verbs, bindings, and routes across every noun kind.
type Catalog struct {
	verbs    map[string]VerbSpec
	byNoun   map[string]NounProfile
	captures []BindingRule
	writer   CatalogWriter
}

// NewCatalog constructs a Catalog aggregate.
func NewCatalog(verbs []VerbSpec, profiles map[string]NounProfile, captures []BindingRule, writer CatalogWriter) Catalog {
	vmap := make(map[string]VerbSpec, len(verbs))
	for _, v := range verbs {
		vmap[v.ID] = v
	}
	pmap := make(map[string]NounProfile, len(profiles))
	maps.Copy(pmap, profiles)
	return Catalog{
		verbs:    vmap,
		byNoun:   pmap,
		captures: slices.Clone(captures),
		writer:   writer,
	}
}

// Noun returns the NounProfile for kind (or an empty profile wired to the writer).
func (c Catalog) Noun(kind string) NounProfile {
	if np, ok := c.byNoun[kind]; ok {
		return np
	}
	return NewNounProfile(kind, nil, nil, nil, c.writer)
}

// Verb returns any registered VerbSpec by full ID ("Noun.method").
func (c Catalog) Verb(id string) (VerbSpec, bool) {
	v, ok := c.verbs[id]
	return v, ok
}

// AllVerbs returns every statically registered VerbSpec (Law 1).
func (c Catalog) AllVerbs() []VerbSpec {
	out := make([]VerbSpec, 0, len(c.verbs))
	for _, v := range c.verbs {
		out = append(out, v)
	}
	return out
}

// RegisterVerb adds (or replaces) a verb via the catalog writer.
func (c Catalog) RegisterVerb(v VerbSpec) (SaveResult, error) {
	if c.writer == nil {
		return SaveResult{}, nil
	}
	return c.writer.RegisterVerb(v)
}

// CaptureBindings returns outer-first capture override bindings (e.g. ctrl+a, ctrl+c).
func (c Catalog) CaptureBindings() []BindingRule { return slices.Clone(c.captures) }

// CatalogReader lets actions inspect the catalog without importing subsystems/catalog.
type CatalogReader interface {
	ForNoun(kind string) NounProfile
	Open() Catalog
}
