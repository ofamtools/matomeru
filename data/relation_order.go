package data

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"ofam.dev/ochazuke/core"
)

// Where a relation goes among its siblings: the stored relations of the same
// kind from the same record, read in position order (relationsOf).
const (
	RelationMoveUp     = "up"
	RelationMoveDown   = "down"
	RelationMoveTop    = "top"
	RelationMoveBottom = "bottom"
)

// RelationMoves lists the Where values of MoveRelationInput, in the order a
// picker offers them.
var RelationMoves = []string{RelationMoveUp, RelationMoveDown, RelationMoveTop, RelationMoveBottom}

// MoveRelationInput names one stored relation (From -Kind-> To) and where it
// goes among its siblings. Where is one of RelationMoves; when Where is empty,
// Position (1-based, clamped to the siblings) is the place it moves to.
type MoveRelationInput struct {
	From     core.Ref
	Kind     string
	To       core.Ref
	Where    string
	Position int
}

// RelationMoveResult says where the relation was and is now among Count
// siblings (both 1-based). Moved is false when it already stood there (an
// edge: up on the first, down on the last); ChangeSet is nil then.
type RelationMoveResult struct {
	From      int        `json:"from"`
	To        int        `json:"to"`
	Count     int        `json:"count"`
	Moved     bool       `json:"moved"`
	ChangeSet *ChangeSet `json:"changeSet,omitempty"`
}

// relationMoveTarget is the 0-based index a relation at i of n goes to for
// in, and whether in names a place at all.
func relationMoveTarget(in MoveRelationInput, i, n int) (int, error) {
	switch strings.ToLower(strings.TrimSpace(in.Where)) {
	case RelationMoveUp:
		return max(i-1, 0), nil
	case RelationMoveDown:
		return min(i+1, n-1), nil
	case RelationMoveTop:
		return 0, nil
	case RelationMoveBottom:
		return n - 1, nil
	case "":
		if in.Position > 0 {
			return min(in.Position, n) - 1, nil
		}
		return 0, errors.New("data: move relation needs where (up, down, top, bottom) or a position")
	}
	return 0, fmt.Errorf("data: move relation: unknown where %q (want up, down, top or bottom)", in.Where)
}

// MoveRelation moves one stored relation among its siblings and renumbers
// them 1..n in their new order, in one change set: every sibling whose
// position changes is written as an unrelate of its old row and a relate of
// the same row (ID, meta and creation time kept) at its new position, so
// Undo puts every position back. A move to where the relation already is
// changes nothing and returns Moved false with no change set. Relations of
// another kind, or from another record, are not touched.
func (s *Store) MoveRelation(in MoveRelationInput, actor core.Actor) (RelationMoveResult, error) {
	var res RelationMoveResult
	if in.Kind == "" || in.From.Kind == "" || in.From.ID == "" || in.To.Kind == "" || in.To.ID == "" {
		return res, errors.New("data: move relation needs from, kind and to")
	}
	in.From, in.Kind = s.storedEdge(in.From, in.Kind)
	summary := fmt.Sprintf("move %s -%s-> %s %s", RefText(in.From), in.Kind, RefText(in.To), relationMoveLabel(in))
	cs, err := s.write(actor, "relation.move", summary, 0, false, func(t *txn) error {
		siblings, err := relationsOf(t.tx, in.From, in.Kind, Outgoing)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(siblings, func(rel Relation) bool { return rel.To == in.To })
		if i < 0 {
			return fmt.Errorf("%w: relation %s -%s-> %s", ErrNotFound, RefText(in.From), in.Kind, RefText(in.To))
		}
		j, err := relationMoveTarget(in, i, len(siblings))
		if err != nil {
			return err
		}
		res = RelationMoveResult{From: i + 1, To: j + 1, Count: len(siblings), Moved: i != j}
		if i == j {
			return nil
		}
		moved := siblings[i]
		order := slices.Insert(slices.Delete(slices.Clone(siblings), i, i+1), j, moved)
		return t.renumberRelations(order)
	})
	res.ChangeSet = cs
	return res, err
}

// renumberRelations gives order its positions 1..n, rewriting only the
// relations whose position changes. All the unrelates come before the
// relates, so no two rows of one (from, kind, to) are ever stored at once.
func (t *txn) renumberRelations(order []Relation) error {
	var changed []Relation
	for i, rel := range order {
		if rel.Position == i+1 {
			continue
		}
		if err := t.apply(FieldChange{Ref: rel.From, Op: OpUnrelate, Old: rel}); err != nil {
			return err
		}
		rel.Position = i + 1
		changed = append(changed, rel)
	}
	for _, rel := range changed {
		if err := t.apply(FieldChange{Ref: rel.From, Op: OpRelate, New: rel}); err != nil {
			return err
		}
	}
	return nil
}

func relationMoveLabel(in MoveRelationInput) string {
	if in.Where != "" {
		return in.Where
	}
	return fmt.Sprintf("to %d", in.Position)
}

// RelationPlace is the stored relation a Show section row stands for
// (From -Kind-> To) and its place among its siblings. Index is 1-based; Index
// and Count are 0 when the siblings were not read, as for a row on the
// incoming side, whose siblings belong to the other record.
type RelationPlace struct {
	From  core.Ref
	Kind  string
	To    core.Ref
	Index int
	Count int
}

// First and Last report the place at the ends of its siblings; both are
// false when the place among them is not known.
func (p RelationPlace) First() bool { return p.Index == 1 }
func (p RelationPlace) Last() bool  { return p.Count > 0 && p.Index == p.Count }

// relationPlaces places every stored relation of rels by ID. The siblings of
// an outgoing match are all in rels (the record, or the project's task, is
// their source) in position order, so their index and count are known.
func relationPlaces(rels []RelationMatch) map[string]*RelationPlace {
	type siblings struct {
		from core.Ref
		kind string
	}
	out := map[string]*RelationPlace{}
	counts := map[siblings]int{}
	for _, m := range rels {
		if m.ID == "" || out[m.ID] != nil {
			continue
		}
		out[m.ID] = &RelationPlace{From: m.From, Kind: m.Kind, To: m.To}
	}
	for _, m := range rels {
		if m.ID == "" || m.Direction != Outgoing {
			continue
		}
		key := siblings{m.From, m.Kind}
		counts[key]++
		out[m.ID].Index = counts[key]
	}
	for _, p := range out {
		if p.Index > 0 {
			p.Count = counts[siblings{p.From, p.Kind}]
		}
	}
	return out
}

// ClearRelations removes every stored relation of kind from the record from,
// in one change set, so one Undo puts them all back in their order. It
// returns how many it removed; with none, nothing changes. Relations of
// another kind, or from another record, are not touched.
func (s *Store) ClearRelations(from core.Ref, kind string, actor core.Actor) (int, *ChangeSet, error) {
	if kind == "" || from.Kind == "" || from.ID == "" {
		return 0, nil, errors.New("data: clear relations needs from and kind")
	}
	from, kind = s.storedEdge(from, kind)
	removed := 0
	summary := fmt.Sprintf("clear %s -%s->", RefText(from), kind)
	cs, err := s.write(actor, "relation.clear", summary, 0, false, func(t *txn) error {
		rels, err := relationsOf(t.tx, from, kind, Outgoing)
		if err != nil {
			return err
		}
		for _, rel := range rels {
			if err := t.apply(FieldChange{Ref: rel.From, Op: OpUnrelate, Old: rel}); err != nil {
				return err
			}
		}
		removed = len(rels)
		return nil
	})
	return removed, cs, err
}
