package data

import (
	"errors"
	"fmt"

	"ofam.dev/ochazuke/core"
)

// Join placement values: where a joined task goes when its sources differ.
const (
	JoinPlacementFirst  = "first"
	JoinPlacementShared = "shared"
)

// LineageOptions are the settings of one rewrite, split, join or refiner
// proposal write. The zero value turns everything off; DefaultLineageOptions
// is what every setting defaults to.
type LineageOptions struct {
	// PlaceAtSource inserts the new tasks directly before their anchor source
	// among its siblings, renumbering order inside the same change set.
	PlaceAtSource bool
	// JoinPlacement is JoinPlacementFirst (the joined task takes the place of
	// the source that comes first in the outline) or JoinPlacementShared
	// (parent and project only when every source shares them).
	JoinPlacement string
	// Fold archives raw sources once their rewrite, split or join is final.
	Fold bool
	// Pane is the pane that authored the write; "" relates none. A pane that
	// does not exist is skipped, never an error.
	Pane string
}

// DefaultLineageOptions returns the defaults of the lineage settings.
func DefaultLineageOptions() LineageOptions {
	return LineageOptions{PlaceAtSource: true, JoinPlacement: JoinPlacementFirst, Fold: true}
}

func lineageOptions(opts []LineageOptions) LineageOptions {
	if len(opts) == 0 {
		return DefaultLineageOptions()
	}
	return opts[0]
}

// lineagePlace says where new tasks of a lineage write go: the parent and
// project fields they take, and the source they are inserted before.
type lineagePlace struct {
	fields map[string]any
	anchor core.Ref
}

// lineagePlacement is the one placement step of every lineage write.
func (t *txn) lineagePlacement(sources []Record, opts LineageOptions) (lineagePlace, error) {
	var roots []TreeNode
	if len(sources) > 1 || opts.PlaceAtSource {
		var err error
		if roots, err = t.taskOutline(); err != nil {
			return lineagePlace{}, err
		}
	}
	ordered := outlineSorted(roots, sources)
	shared := len(sources) > 1 && opts.JoinPlacement == JoinPlacementShared
	place := lineagePlace{fields: lineageFields(ordered[0], sources, shared)}
	if opts.PlaceAtSource {
		place.anchor = lineageAnchor(ordered, place.fields, shared)
	}
	return place, nil
}

// lineageFields returns the parent and project fields new tasks take: the
// ones all sources share when shared, else the first source's.
func lineageFields(base Record, sources []Record, shared bool) map[string]any {
	if shared {
		return taskLineagePlacement(sources)
	}
	fields := map[string]any{}
	for _, name := range []string{"parent", "project"} {
		if value, ok := base.Value(name); ok {
			fields[name] = value
		}
	}
	return fields
}

// lineageAnchor returns the first source sharing the placed parent, or the
// zero Ref when shared sources sit under different parents.
func lineageAnchor(ordered []Record, fields map[string]any, shared bool) core.Ref {
	var anchor core.Ref
	parent, hasParent := fields["parent"]
	matches := 0
	for _, source := range ordered {
		value, ok := source.Value("parent")
		if ok != hasParent || (ok && !equalJSON(value, parent)) {
			continue
		}
		if matches == 0 {
			anchor = source.Ref()
		}
		matches++
	}
	if shared && matches != len(ordered) {
		return core.Ref{}
	}
	return anchor
}

// taskOutline returns every task, archived ones too, as the outline tree.
func (t *txn) taskOutline() ([]TreeNode, error) {
	rows, err := t.tx.Query("SELECT " + recordCols + " FROM records WHERE kind = '" + KindTask + "' ORDER BY created_at, rowid")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var recs []Record
	for rows.Next() {
		rec, err := scanRecord(rows)
		if err != nil {
			return nil, err
		}
		t.s.coerce(&rec)
		recs = append(recs, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return BuildTree(recs, "parent", "order", true), nil
}

// outlineSorted returns sources in outline order (the given order for those
// the outline does not hold).
func outlineSorted(roots []TreeNode, sources []Record) []Record {
	rank := map[core.Ref]int{}
	var walk func(nodes []TreeNode)
	walk = func(nodes []TreeNode) {
		for _, n := range nodes {
			rank[n.Record.Ref()] = len(rank)
			walk(n.Children)
		}
	}
	walk(roots)
	out := append([]Record(nil), sources...)
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && lessRank(rank, out[j], out[j-1]); j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

func lessRank(rank map[core.Ref]int, a, b Record) bool {
	ra, aok := rank[a.Ref()]
	rb, bok := rank[b.Ref()]
	return aok && bok && ra < rb
}

// insertSiblings puts refs directly before anchor among anchor's siblings,
// in the given order, and renumbers the siblings' order field where it
// changes. The refs must already be created in this change set.
func (t *txn) insertSiblings(anchor core.Ref, refs []core.Ref) error {
	if len(refs) == 0 || anchor == (core.Ref{}) {
		return nil
	}
	roots, err := t.taskOutline()
	if err != nil {
		return err
	}
	siblings, ok := siblingsOf(roots, anchor)
	if !ok {
		return nil
	}
	ordered, err := t.siblingOrder(siblings, anchor, refs)
	if err != nil {
		return err
	}
	return t.renumberOrder(ordered)
}

// siblingOrder returns the siblings with refs (loaded) placed before anchor
// and any sibling already among refs left out of its old place.
func (t *txn) siblingOrder(siblings []TreeNode, anchor core.Ref, refs []core.Ref) ([]Record, error) {
	isNew := make(map[core.Ref]bool, len(refs))
	for _, ref := range refs {
		isNew[ref] = true
	}
	var ordered []Record
	for _, sib := range siblings {
		ref := sib.Record.Ref()
		if isNew[ref] {
			continue
		}
		if ref == anchor {
			added, err := t.loadRecords(refs)
			if err != nil {
				return nil, err
			}
			ordered = append(ordered, added...)
		}
		ordered = append(ordered, sib.Record)
	}
	return ordered, nil
}

func (t *txn) loadRecords(refs []core.Ref) ([]Record, error) {
	out := make([]Record, 0, len(refs))
	for _, ref := range refs {
		rec, err := t.s.loadRecord(t.tx, ref)
		if err != nil {
			return nil, err
		}
		out = append(out, *rec)
	}
	return out, nil
}

// renumberOrder sets each record's order field to its 1-based position where
// it differs.
func (t *txn) renumberOrder(ordered []Record) error {
	for i, rec := range ordered {
		want := int64(i + 1)
		if have, ok := rec.Value("order"); ok {
			if n, isNum := number(have); isNum && int64(n) == want {
				continue
			}
		}
		if err := t.patch(PatchInput{Ref: rec.Ref(), Fields: map[string]any{"order": want}}); err != nil {
			return fmt.Errorf("data: order %s: %w", RefText(rec.Ref()), err)
		}
	}
	return nil
}

func siblingsOf(nodes []TreeNode, ref core.Ref) ([]TreeNode, bool) {
	for _, n := range nodes {
		if n.Record.Ref() == ref {
			return nodes, true
		}
	}
	for _, n := range nodes {
		if sibs, ok := siblingsOf(n.Children, ref); ok {
			return sibs, true
		}
	}
	return nil, false
}

// relateAuthorPane records pane --created--> ref inside the open change set.
// An empty or unknown pane records nothing.
func (t *txn) relateAuthorPane(pane string, refs []core.Ref) error {
	if pane == "" {
		return nil
	}
	from := core.Ref{Kind: KindPane, ID: pane}
	if _, err := t.s.loadRecord(t.tx, from); err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		return err
	}
	for _, ref := range refs {
		if err := t.apply(FieldChange{Ref: from, Op: OpRelate, New: Relation{From: from, Kind: RelCreated, To: ref}}); err != nil {
			return err
		}
	}
	return nil
}
