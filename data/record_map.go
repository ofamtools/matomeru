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
	out := RecordMap{Root: root, Depth: opts.Depth, Direction: opts.Direction}
	rootNode, isRecord, err := s.mapNode(root, 0)
	if err != nil {
		return RecordMap{}, err
	}
	if !isRecord {
		return RecordMap{}, fmt.Errorf("%w: %s", ErrNotFound, RefText(root))
	}
	nodes := map[core.Ref]RecordMapNode{root: rootNode}
	skipped := map[core.Ref]bool{} // archived records left out
	type edgeKey struct {
		from core.Ref
		kind string
		to   core.Ref
	}
	edges := map[edgeKey]RecordMapEdge{}
	frontier := []core.Ref{root}
	for depth := 1; depth <= opts.Depth && len(frontier) > 0 && !out.Truncated; depth++ {
		var next []core.Ref
		for _, at := range frontier {
			rels, err := s.Related(at, "", dir)
			if err != nil {
				return RecordMap{}, err
			}
			for _, rel := range rels {
				other := rel.Other(at)
				if skipped[other] {
					continue
				}
				if _, seen := nodes[other]; !seen {
					if len(nodes) >= opts.MaxNodes {
						out.Truncated = true
						continue
					}
					node, isRecord, err := s.mapNode(other, depth)
					if err != nil {
						return RecordMap{}, err
					}
					if node.Archived && !opts.IncludeArchived {
						skipped[other] = true
						continue
					}
					nodes[other] = node
					if isRecord {
						next = append(next, other)
					}
				}
				key := edgeKey{rel.From, rel.Kind, rel.To}
				if _, seen := edges[key]; seen {
					continue
				}
				way := MapDirOut
				if rel.From != at {
					way = MapDirIn
				}
				edges[key] = RecordMapEdge{From: rel.From, Kind: rel.Kind, To: rel.To, Direction: way}
			}
		}
		frontier = next
	}
	for _, n := range nodes {
		out.Nodes = append(out.Nodes, n)
	}
	slices.SortFunc(out.Nodes, func(a, b RecordMapNode) int {
		return cmp.Or(cmp.Compare(a.Depth, b.Depth), cmp.Compare(a.Ref.Kind, b.Ref.Kind),
			cmp.Compare(a.Title, b.Title), cmp.Compare(a.Ref.ID, b.Ref.ID))
	})
	for _, e := range edges {
		out.Edges = append(out.Edges, e)
	}
	slices.SortFunc(out.Edges, func(a, b RecordMapEdge) int {
		return cmp.Or(cmp.Compare(RefText(a.From), RefText(b.From)), cmp.Compare(a.Kind, b.Kind),
			cmp.Compare(RefText(a.To), RefText(b.To)))
	})
	return out, nil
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
