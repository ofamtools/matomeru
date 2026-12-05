package data

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	"ofam.dev/ochazuke/core"
)

// Record map directions: which relations a hop follows from a record.
const (
	MapDirBoth = "both" // relations either way
	MapDirOut  = "out"  // relations the record points from
	MapDirIn   = "in"   // relations that point at the record
)

// Record map bounds.
const (
	RecordMapDefaultDepth    = 2
	RecordMapMaxDepth        = 5
	RecordMapDefaultMaxNodes = 80
	RecordMapMaxNodes        = 500
)

// RecordMapOptions bound a record map. Zero values take the defaults: depth
// 2 (1..5), both directions, 80 nodes (1..500), archived records left out.
type RecordMapOptions struct {
	Depth           int    `json:"depth,omitempty"`
	Direction       string `json:"direction,omitempty"`
	MaxNodes        int    `json:"maxNodes,omitempty"`
	IncludeArchived bool   `json:"includeArchived,omitempty"`
}

// RecordMapNode is one record (or a relation end that is no record) on a
// map, Depth hops from its root.
type RecordMapNode struct {
	Ref      core.Ref `json:"ref"`
	Title    string   `json:"title"`
	Status   string   `json:"status,omitempty"`
	Depth    int      `json:"depth"`
	Archived bool     `json:"archived,omitempty"`
}

// RecordMapEdge is one relation on a map. Direction is "out" when the hop
// that found it followed it from From, "in" when from To.
type RecordMapEdge struct {
	From      core.Ref `json:"from"`
	Kind      string   `json:"kind"`
	To        core.Ref `json:"to"`
	Direction string   `json:"direction"`
}

// RecordMap is the graph of relations around Root, up to Depth hops.
type RecordMap struct {
	Root      core.Ref        `json:"root"`
	Depth     int             `json:"depth"`
	Direction string          `json:"direction"`
	Nodes     []RecordMapNode `json:"nodes"`
	Edges     []RecordMapEdge `json:"edges"`
	Truncated bool            `json:"truncated"`
}

// Node returns the node of ref on the map.
func (m RecordMap) Node(ref core.Ref) (RecordMapNode, bool) {
	for _, n := range m.Nodes {
		if n.Ref == ref {
			return n, true
		}
	}
	return RecordMapNode{}, false
}

// normalized returns opts with its defaults filled in and its bounds held.
func (opts RecordMapOptions) normalized() (RecordMapOptions, error) {
	if opts.Depth <= 0 {
		opts.Depth = RecordMapDefaultDepth
	}
	opts.Depth = min(opts.Depth, RecordMapMaxDepth)
	if opts.MaxNodes <= 0 {
		opts.MaxNodes = RecordMapDefaultMaxNodes
	}
	opts.MaxNodes = min(opts.MaxNodes, RecordMapMaxNodes)
	opts.Direction = strings.ToLower(strings.TrimSpace(opts.Direction))
	if opts.Direction == "" {
		opts.Direction = MapDirBoth
	}
	if _, err := mapRelationDir(opts.Direction); err != nil {
		return opts, err
	}
	return opts, nil
}

func mapRelationDir(dir string) (RelationDir, error) {
	switch dir {
	case MapDirBoth:
		return Both, nil
	case MapDirOut:
		return Outgoing, nil
	case MapDirIn:
		return Incoming, nil
	}
	return Both, fmt.Errorf("data: map direction %q is not both, out or in", dir)
}

type mapEdgeKey struct {
	from core.Ref
	kind string
	to   core.Ref
}

type recordMapBuilder struct {
	store     *Store
	opts      RecordMapOptions
	dir       RelationDir
	nodes     map[core.Ref]RecordMapNode
	skipped   map[core.Ref]bool
	edges     map[mapEdgeKey]RecordMapEdge
	truncated bool
}

// BuildRecordMap walks the relations around root breadth first, up to
// opts.Depth hops, the same way for every noun: each record it reaches is a
// node once (cycles end there), each relation an edge once. A relation end
// that is no stored record (a tag, the workspace) is a node that is not
// walked further. Nodes are ordered by depth, kind, title and ID; edges by
// from, kind and to. Truncated is set when MaxNodes stopped the walk.
func (s *Store) BuildRecordMap(root core.Ref, opts RecordMapOptions) (RecordMap, error) {
	opts, err := opts.normalized()
	if err != nil {
		return RecordMap{}, err
	}
	dir, _ := mapRelationDir(opts.Direction)
	rootNode, isRecord, err := s.mapNode(root, 0)
	if err != nil {
		return RecordMap{}, err
	}
	if !isRecord {
		return RecordMap{}, fmt.Errorf("%w: %s", ErrNotFound, RefText(root))
	}
	b := recordMapBuilder{
		store:   s,
		opts:    opts,
		dir:     dir,
		nodes:   map[core.Ref]RecordMapNode{root: rootNode},
		skipped: map[core.Ref]bool{},
		edges:   map[mapEdgeKey]RecordMapEdge{},
	}
	frontier := []core.Ref{root}
	for depth := 1; depth <= opts.Depth && len(frontier) > 0 && !b.truncated; depth++ {
		if frontier, err = b.expandFrontier(frontier, depth); err != nil {
			return RecordMap{}, err
		}
	}
	return b.finish(root), nil
}

func (b *recordMapBuilder) expandFrontier(frontier []core.Ref, depth int) ([]core.Ref, error) {
	var next []core.Ref
	for _, at := range frontier {
		rels, err := b.store.mapEdges(at, b.dir, b.opts.IncludeArchived)
		if err != nil {
			return nil, err
		}
		for _, rel := range rels {
			added, err := b.addRelation(at, rel, depth)
			if err != nil {
				return nil, err
			}
			if added != nil {
				next = append(next, *added)
			}
		}
	}
	return next, nil
}

func (b *recordMapBuilder) addRelation(at core.Ref, rel Relation, depth int) (*core.Ref, error) {
	other := rel.Other(at)
	if b.skipped[other] {
		return nil, nil
	}
	var walkNext *core.Ref
	if _, seen := b.nodes[other]; !seen {
		if len(b.nodes) >= b.opts.MaxNodes {
			b.truncated = true
			return nil, nil
		}
		node, isRecord, err := b.store.mapNode(other, depth)
		if err != nil {
			return nil, err
		}
		if node.Archived && !b.opts.IncludeArchived {
			b.skipped[other] = true
			return nil, nil
		}
		b.nodes[other] = node
		if isRecord {
			walkNext = &other
		}
	}
	key := mapEdgeKey{rel.From, rel.Kind, rel.To}
	if _, seen := b.edges[key]; !seen {
		way := MapDirOut
		if rel.From != at {
			way = MapDirIn
		}
		b.edges[key] = RecordMapEdge{From: rel.From, Kind: rel.Kind, To: rel.To, Direction: way}
	}
	return walkNext, nil
}

func (b *recordMapBuilder) finish(root core.Ref) RecordMap {
	out := RecordMap{Root: root, Depth: b.opts.Depth, Direction: b.opts.Direction, Truncated: b.truncated}
	for _, n := range b.nodes {
		out.Nodes = append(out.Nodes, n)
	}
	slices.SortFunc(out.Nodes, func(x, y RecordMapNode) int {
		return cmp.Or(cmp.Compare(x.Depth, y.Depth), cmp.Compare(x.Ref.Kind, y.Ref.Kind),
			cmp.Compare(x.Title, y.Title), cmp.Compare(x.Ref.ID, y.Ref.ID))
	})
	for _, e := range b.edges {
		out.Edges = append(out.Edges, e)
	}
	slices.SortFunc(out.Edges, func(x, y RecordMapEdge) int {
		return cmp.Or(cmp.Compare(RefText(x.From), RefText(y.From)), cmp.Compare(x.Kind, y.Kind),
			cmp.Compare(RefText(x.To), RefText(y.To)))
	})
	return out
}

// mapEdges combines explicit relations on at with ref-field links (outgoing
// ref fields on at, and incoming ref fields on any schema that can point at
// at.Kind), so ref-backed nouns like turn, service and remote traverse in the
// same generic walk as relation-backed edges.
func (s *Store) mapEdges(at core.Ref, dir RelationDir, includeArchived bool) ([]Relation, error) {
	rels, err := s.Related(at, "", dir)
	if err != nil {
		return nil, err
	}
	if dir == Outgoing || dir == Both {
		rels = append(rels, s.outgoingRefEdges(at)...)
	}
	if dir == Incoming || dir == Both {
		rels = append(rels, s.incomingRefEdges(at, includeArchived)...)
	}
	return rels, nil
}

func (s *Store) outgoingRefEdges(at core.Ref) []Relation {
	rec, err := s.GetCurrent(at)
	if err != nil {
		return nil
	}
	var out []Relation
	for _, field := range s.Registry().schemaOrBare(rec.Kind).RefFieldNames() {
		if target, ok := rec.RefField(field); ok && target.Kind != "" && target.ID != "" && target != at {
			out = append(out, Relation{From: at, Kind: field, To: target})
		}
	}
	return out
}

func (s *Store) incomingRefEdges(at core.Ref, includeArchived bool) []Relation {
	var out []Relation
	for _, sc := range s.Registry().List() {
		out = append(out, s.incomingRefEdgesForSchema(sc, at, includeArchived)...)
	}
	return out
}

func (s *Store) incomingRefEdgesForSchema(sc Schema, at core.Ref, includeArchived bool) []Relation {
	var out []Relation
	for _, f := range sc.Fields {
		if f.Type != core.ParamRef || (len(f.RefKinds) > 0 && !slices.Contains(f.RefKinds, at.Kind)) {
			continue
		}
		res, err := s.Query(Query{Kind: sc.Kind, Parent: &at, ParentField: f.Name, IncludeArchived: includeArchived})
		if err != nil {
			continue
		}
		for _, rec := range res.Items {
			if rec.Ref() != at {
				out = append(out, Relation{From: rec.Ref(), Kind: f.Name, To: at})
			}
		}
	}
	return out
}

// mapNode is ref's node: its title as its noun presents it (else its ID)
// and the value of its primary status field. isRecord is false for an end
// that is no stored record.
func (s *Store) mapNode(ref core.Ref, depth int) (RecordMapNode, bool, error) {
	node := RecordMapNode{Ref: ref, Title: ref.ID, Depth: depth}
	rec, err := s.GetCurrent(ref)
	if errors.Is(err, ErrNotFound) {
		return node, false, nil
	}
	if err != nil {
		return node, false, err
	}
	node.Title = cmp.Or(strings.TrimSpace(RecordTitle(*rec, s.Registry(), s.Presentations())), rec.ID)
	node.Archived = rec.IsArchived()
	if field, _, ok := s.Registry().schemaOrBare(rec.Kind).PrimaryStatusField(); ok {
		node.Status = rec.Text(field)
	}
	return node, true, nil
}
