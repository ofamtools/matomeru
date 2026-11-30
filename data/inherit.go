package data

import (
	"fmt"
	"slices"
	"strings"

	"ofam.dev/ochazuke/core"
)

// Inherit directions.
const (
	InheritBoth = "both"
	InheritOut  = "out"
	InheritIn   = "in"
)

// Inherit depth limits: a recursive inherit with no depth walks
// InheritDefaultRecursiveDepth hops, and no inherit walks past InheritMaxDepth.
const (
	InheritDefaultRecursiveDepth = 2
	InheritMaxDepth              = 8
)

// InheritLineageKinds are the relation kinds an inherit leaves out when it
// names no kinds: they record where a record came from, which a target does
// not share with its source.
var InheritLineageKinds = []string{RelDerivedFrom, RelSplitFrom, RelJoinedFrom}

// inheritHierarchyFields are the single-valued refs IncludeRefs never copies:
// they place a record in a tree, which is the record's own position.
var inheritHierarchyFields = []string{"parent", "parentPane", "parentLane"}

// InheritOptions shape an InheritFrom. The zero value copies every direct
// relation but lineage, in both directions, and no ref fields.
type InheritOptions struct {
	// Kinds, when set, copies only these relation kinds.
	Kinds []string `json:"kinds,omitempty"`
	// ExcludeKinds are never copied. Empty with empty Kinds means
	// InheritLineageKinds.
	ExcludeKinds []string `json:"excludeKinds,omitempty"`
	// Direction is "both" (default), "out" (source --kind--> X) or "in"
	// (X --kind--> source).
	Direction string `json:"direction,omitempty"`
	// IncludeRefs copies the source's single-valued ref fields the target's
	// schema declares and the target has not set, hierarchy fields excepted.
	IncludeRefs bool `json:"includeRefs,omitempty"`
	// Recursive also copies relations of the records reached through the
	// source's relations, up to Depth hops.
	Recursive bool `json:"recursive,omitempty"`
	// Depth is the number of hops walked; 1 unless Recursive.
	Depth int `json:"depth,omitempty"`
}

// InheritResult reports what an InheritFrom did.
type InheritResult struct {
	Target     core.Ref `json:"target"`
	Source     core.Ref `json:"source"`
	Copied     int      `json:"copied"`
	Skipped    int      `json:"skipped"`
	RefsCopied []string `json:"refsCopied"`
}

// normalized fills defaults and checks the options.
func (o InheritOptions) normalized() (InheritOptions, error) {
	o.Direction = strings.ToLower(strings.TrimSpace(o.Direction))
	switch o.Direction {
	case "", InheritBoth:
		o.Direction = InheritBoth
	case InheritOut, "outgoing":
		o.Direction = InheritOut
	case InheritIn, "incoming":
		o.Direction = InheritIn
	default:
		return o, fmt.Errorf("data: inherit direction %q (want both, out or in)", o.Direction)
	}
	if len(o.Kinds) == 0 && len(o.ExcludeKinds) == 0 {
		o.ExcludeKinds = InheritLineageKinds
	}
	switch {
	case !o.Recursive:
		o.Depth = 1
	case o.Depth <= 1:
		o.Depth = InheritDefaultRecursiveDepth
	case o.Depth > InheritMaxDepth:
		o.Depth = InheritMaxDepth
	}
	return o, nil
}

func (o InheritOptions) copies(kind string) bool {
	if len(o.Kinds) > 0 && !slices.Contains(o.Kinds, kind) {
		return false
	}
	return !slices.Contains(o.ExcludeKinds, kind)
}

// InheritFrom gives target the relations of source: source --kind--> X
// becomes target --kind--> X and X --kind--> source becomes
// X --kind--> target. Relations target already has are skipped, so running
// it twice changes nothing the second time. Everything it copies is one
// change set, undone in one step; a nil change set means nothing changed.
func (s *Store) InheritFrom(target, source core.Ref, opts InheritOptions, actor core.Actor) (InheritResult, *ChangeSet, error) {
	res := InheritResult{Target: target, Source: source, RefsCopied: []string{}}
	opts, err := opts.normalized()
	if err != nil {
		return res, nil, err
	}
	if target.Kind == "" || target.ID == "" || source.Kind == "" || source.ID == "" {
		return res, nil, fmt.Errorf("data: inherit needs a target and a source")
	}
	if _, err := s.Get(target); err != nil {
		return res, nil, fmt.Errorf("inherit target: %w", err)
	}
	if _, err := s.Get(source); err != nil {
		return res, nil, fmt.Errorf("inherit source: %w", err)
	}
	if target == source {
		return res, nil, nil
	}
	summary := fmt.Sprintf("inherit %s from %s", RefText(target), RefText(source))
	cs, err := s.write(actor, "inherit_from", summary, 0, false, func(t *txn) error {
		res.Copied, res.Skipped, res.RefsCopied = 0, 0, []string{}
		if err := t.inheritRelations(target, source, opts, &res); err != nil {
			return err
		}
		if opts.IncludeRefs {
			return t.inheritRefs(target, source, &res)
		}
		return nil
	})
	return res, cs, err
}

// inheritNode is one record of the walk and the direction it is read in.
type inheritNode struct {
	ref core.Ref
	dir RelationDir
}

// inheritWalk is the state of one InheritFrom's relation walk.
type inheritWalk struct {
	target, source core.Ref
	opts           InheritOptions
	res            *InheritResult
	done           map[string]bool
}

// inheritRelations walks the source's relations breadth first. At depth 1
// they are the source's own; each further hop follows the far ends that are
// stored records, never visiting one twice.
func (t *txn) inheritRelations(target, source core.Ref, opts InheritOptions, res *InheritResult) error {
	w := inheritWalk{target: target, source: source, opts: opts, res: res, done: map[string]bool{}}
	var frontier []inheritNode
	if opts.Direction != InheritIn {
		frontier = append(frontier, inheritNode{source, Outgoing})
	}
	if opts.Direction != InheritOut {
		frontier = append(frontier, inheritNode{source, Incoming})
	}
	visited := map[inheritNode]bool{}
	for depth := 1; depth <= opts.Depth && len(frontier) > 0; depth++ {
		var next []inheritNode
		for _, n := range frontier {
			if visited[n] {
				continue
			}
			visited[n] = true
			reached, err := t.inheritStep(&w, n, depth < opts.Depth)
			if err != nil {
				return err
			}
			next = append(next, reached...)
		}
		frontier = next
	}
	return nil
}

// inheritStep copies n's relations onto the target and returns the stored
// records it reached when the walk goes deeper.
func (t *txn) inheritStep(w *inheritWalk, n inheritNode, deeper bool) ([]inheritNode, error) {
	rels, err := relationsOf(t.tx, n.ref, "", n.dir)
	if err != nil {
		return nil, err
	}
	var reached []inheritNode
	for _, rel := range rels {
		other := rel.Other(n.ref)
		if !w.opts.copies(rel.Kind) || other == w.target || other == w.source {
			continue
		}
		copied := Relation{From: w.target, Kind: rel.Kind, To: other, Meta: rel.Meta}
		if n.dir == Incoming {
			copied.From, copied.To = other, w.target
		}
		if err := t.inheritRelation(copied, w.done, w.res); err != nil {
			return nil, err
		}
		if !deeper {
			continue
		}
		if _, err := t.s.loadRecord(t.tx, other); err == nil {
			reached = append(reached, inheritNode{other, n.dir})
		}
	}
	return reached, nil
}

func (t *txn) inheritRelation(rel Relation, done map[string]bool, res *InheritResult) error {
	key := RefText(rel.From) + "\x00" + rel.Kind + "\x00" + RefText(rel.To)
	if done[key] {
		res.Skipped++
		return nil
	}
	done[key] = true
	existing, err := findRelation(t.tx, rel.From, rel.Kind, rel.To)
	if err != nil {
		return err
	}
	if existing != nil {
		res.Skipped++
		return nil
	}
	if err := t.apply(FieldChange{Ref: rel.From, Op: OpRelate, New: rel}); err != nil {
		return err
	}
	res.Copied++
	return nil
}

// inheritRefs copies the source's single-valued ref fields into the target
// fields of the same name that its schema declares and it has not set.
func (t *txn) inheritRefs(target, source core.Ref, res *InheritResult) error {
	schema, ok := t.s.reg.Get(target.Kind)
	if !ok {
		return nil
	}
	tgt, err := t.s.loadRecord(t.tx, target)
	if err != nil {
		return err
	}
	src, err := t.s.loadRecord(t.tx, source)
	if err != nil {
		return err
	}
	skip := slices.Clone(inheritHierarchyFields)
	if h := schema.EffectiveHierarchy(); h != nil {
		skip = append(skip, h.ParentField)
	}
	for _, f := range schema.Fields {
		val, ok := inheritRefValue(f, skip, tgt, src)
		if !ok {
			continue
		}
		if err := t.apply(FieldChange{Ref: target, Op: OpField, Field: f.Name, New: val, HasNew: true}); err != nil {
			return err
		}
		res.RefsCopied = append(res.RefsCopied, f.Name)
	}
	return nil
}

// inheritRefValue returns the source's value for field f when f is a
// single-valued ref the target has not set and the value fits f.
func inheritRefValue(f FieldSpec, skip []string, tgt, src *Record) (any, bool) {
	if f.Type != core.ParamRef || f.Repeatable || slices.Contains(skip, f.Name) {
		return nil, false
	}
	if _, set := AsRef(tgt.Fields[f.Name]); set || Text(tgt.Fields[f.Name]) != "" {
		return nil, false
	}
	val := src.Fields[f.Name]
	ref, ok := AsRef(val)
	if !ok || ref == tgt.Ref() || (len(f.RefKinds) > 0 && !slices.Contains(f.RefKinds, ref.Kind)) {
		return nil, false
	}
	return val, true
}
