package data

import (
	"slices"
	"strings"

	"ofam.dev/ochazuke/core"
)

// AnchorKind is the noun a derived record's lineage resolves to: the task
// whose ancestor chain supplies the project, directory, repo, harness and
// context a prompt inherits.
const AnchorKind = KindTask

// PromptInheritedFields are the anchor-chain fields a prompt inherits, first
// non-empty value walking from the anchor task up to its root project.
var PromptInheritedFields = []string{"defaultDir", "repo", "defaultHarness", "defaultContextMd"}

// TaskAncestors returns the task and its parents, ordered from the task up
// to its root (the project). The walk stops at an unknown parent or the first
// repeat, so a parent cycle ends it; an unknown task returns nil.
func (s *Store) TaskAncestors(taskID string) []Record {
	var out []Record
	seen := map[string]bool{}
	for cur := strings.TrimSpace(taskID); cur != "" && !seen[cur]; {
		seen[cur] = true
		rec, err := s.Get(core.Ref{Kind: KindTask, ID: cur})
		if err != nil || rec == nil {
			break
		}
		out = append(out, *rec)
		cur, _ = taskParentID(*rec)
	}
	return out
}

// taskParentID returns the ID of rec's parent task, if it names one.
func taskParentID(rec Record) (string, bool) {
	parent, ok := rec.RefField("parent")
	if !ok || parent.Kind != KindTask {
		return "", false
	}
	id := strings.TrimSpace(parent.ID)
	return id, id != ""
}

// ancestorsEndAtRoot reports whether chain's last record has no parent task,
// that is, the walk reached a real root rather than a missing parent or a
// cycle. It also returns that dangling parent ID.
func ancestorsEndAtRoot(chain []Record) (bool, string) {
	if len(chain) == 0 {
		return false, ""
	}
	parent, ok := taskParentID(chain[len(chain)-1])
	return !ok, parent
}

// ResolvePromptAnchor resolves the task a record of derived lineage is
// anchored to: its own task-ref field when set, else the anchors of its
// derived_from sources, kept only when they all share one root project.
// Every step reads schema data (FieldSpec.RefKinds), never noun kinds.
func (s *Store) ResolvePromptAnchor(prompt Record) (core.Ref, bool) {
	if ref, ok := s.recordAnchorField(prompt); ok {
		return ref, true
	}
	visited := map[core.Ref]bool{prompt.Ref(): true}
	return s.sharedAnchor(s.sourceAnchors(prompt.Ref(), visited))
}

// ResolveSourcesAnchor resolves the anchor a new record derived from sources
// would have, before that record exists.
func (s *Store) ResolveSourcesAnchor(sources []core.Ref) (core.Ref, bool) {
	visited := map[core.Ref]bool{}
	var anchors []core.Ref
	for _, src := range sources {
		anchors = append(anchors, s.anchorsOf(src, visited)...)
	}
	return s.sharedAnchor(anchors)
}

// sourceAnchors collects the anchors of ref's derived_from sources, in
// relation position order.
func (s *Store) sourceAnchors(ref core.Ref, visited map[core.Ref]bool) []core.Ref {
	rels, err := s.Related(ref, RelDerivedFrom, Outgoing)
	if err != nil {
		return nil
	}
	slices.SortStableFunc(rels, func(a, b Relation) int { return a.Position - b.Position })
	var out []core.Ref
	for _, rel := range rels {
		out = append(out, s.anchorsOf(rel.To, visited)...)
	}
	return out
}

// anchorsOf returns src itself when it is an anchor, the anchor its schema's
// task-ref field names when set, or else the anchors of its own derived_from
// sources. visited guards lineage cycles.
func (s *Store) anchorsOf(src core.Ref, visited map[core.Ref]bool) []core.Ref {
	if visited[src] {
		return nil
	}
	visited[src] = true
	if src.Kind == AnchorKind {
		return []core.Ref{src}
	}
	rec, err := s.Get(src)
	if err != nil || rec == nil {
		return nil
	}
	if ref, ok := s.recordAnchorField(*rec); ok {
		return []core.Ref{ref}
	}
	return s.sourceAnchors(src, visited)
}

// recordAnchorField reads rec's anchor ref field (see AnchorField).
func (s *Store) recordAnchorField(rec Record) (core.Ref, bool) {
	schema, ok := s.reg.Get(rec.Kind)
	if !ok {
		return core.Ref{}, false
	}
	field, ok := AnchorField(schema)
	if !ok {
		return core.Ref{}, false
	}
	ref, ok := rec.RefField(field.Name)
	if !ok || ref.Kind != AnchorKind {
		return core.Ref{}, false
	}
	return ref, true
}

// AnchorField returns the first single-valued ref field of schema whose
// RefKinds name AnchorKind, other than the schema's hierarchy parent (a
// record's own place in its tree is not where it came from).
func AnchorField(schema Schema) (FieldSpec, bool) {
	parent := ""
	if schema.Hierarchy != nil {
		parent = schema.Hierarchy.ParentField
	}
	for _, f := range schema.Fields {
		if f.Type == core.ParamRef && !f.Repeatable && f.Name != parent && slices.Contains(f.RefKinds, AnchorKind) {
			return f, true
		}
	}
	return FieldSpec{}, false
}

// sharedAnchor returns the first anchor when every anchor shares one root
// project, and nothing for none or mixed projects (no guessing).
func (s *Store) sharedAnchor(anchors []core.Ref) (core.Ref, bool) {
	if len(anchors) == 0 {
		return core.Ref{}, false
	}
	root := s.RootTaskID(anchors[0].ID)
	for _, a := range anchors[1:] {
		if s.RootTaskID(a.ID) != root {
			return core.Ref{}, false
		}
	}
	return anchors[0], true
}

// PromptContext is what a prompt inherits from its anchor's ancestor chain.
type PromptContext struct {
	Anchor  core.Ref          `json:"anchor"`
	Project core.Ref          `json:"project"`
	Values  map[string]string `json:"values"`
}

// Value returns the inherited value of field (see PromptInheritedFields).
func (c PromptContext) Value(field string) string { return c.Values[field] }

// DefaultDir, Repo, DefaultHarness and DefaultContextMd name the inherited
// values a dispatch reads.
func (c PromptContext) DefaultDir() string       { return c.Value("defaultDir") }
func (c PromptContext) Repo() string             { return c.Value("repo") }
func (c PromptContext) DefaultHarness() string   { return c.Value("defaultHarness") }
func (c PromptContext) DefaultContextMd() string { return c.Value("defaultContextMd") }

// ResolvePromptContext resolves prompt's anchor and inherits the project and
// PromptInheritedFields from the anchor's ancestor chain, first non-empty
// value wins. The bool is false when the prompt has no single-project anchor.
func (s *Store) ResolvePromptContext(prompt Record) (PromptContext, bool) {
	anchor, ok := s.ResolvePromptAnchor(prompt)
	if !ok {
		return PromptContext{Values: map[string]string{}}, false
	}
	return s.anchorContext(anchor), true
}

// anchorContext inherits from anchor's ancestor chain.
func (s *Store) anchorContext(anchor core.Ref) PromptContext {
	ctx := PromptContext{Anchor: anchor, Values: map[string]string{}}
	chain := s.TaskAncestors(anchor.ID)
	if len(chain) > 0 {
		ctx.Project = core.Ref{Kind: KindTask, ID: s.RootTaskID(anchor.ID)}
	}
	for _, field := range PromptInheritedFields {
		for _, rec := range chain {
			if v := strings.TrimSpace(rec.Text(field)); v != "" {
				ctx.Values[field] = v
				break
			}
		}
	}
	return ctx
}
