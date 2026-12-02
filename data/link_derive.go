package data

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"ofam.dev/ochazuke/core"
)

// DeriveLinksOptions narrows a DeriveLinks run.
type DeriveLinksOptions struct {
	// Kinds are the source nouns whose rules run; empty runs every noun
	// that declares link rules.
	Kinds []string `json:"kinds,omitempty"`
	// IncludeArchived also runs the rules of archived records.
	IncludeArchived bool `json:"includeArchived,omitempty"`
	// DryRun reports what the run would do and writes nothing.
	DryRun bool `json:"dryRun,omitempty"`
}

// DeriveLinksResult is what a DeriveLinks run did (or, dry, would do).
type DeriveLinksResult struct {
	DryRun    bool           `json:"dryRun"`
	Scanned   map[string]int `json:"scanned"`   // source records per kind
	Related   map[string]int `json:"related"`   // relations added per "relation kind: rule"
	Unrelated map[string]int `json:"unrelated"` // derived relations removed per rule
	Created   map[string]int `json:"created"`   // target records made per kind
	Relations []Relation     `json:"relations,omitempty"`
	Records   []core.Ref     `json:"records,omitempty"`
	ChangeSet int64          `json:"changeSet,omitempty"`
}

// DeriveLinks runs the link rules over the stored records, as their create
// would have, in one change set (one undo). It is idempotent: a second run
// finds every relation in place and changes nothing. It runs even when
// AutoLink is off.
func (s *Store) DeriveLinks(opts DeriveLinksOptions, actor core.Actor) (DeriveLinksResult, error) {
	res := DeriveLinksResult{DryRun: opts.DryRun, Scanned: map[string]int{}, Related: map[string]int{},
		Unrelated: map[string]int{}, Created: map[string]int{}}
	kinds := s.linkRuleKinds(opts.Kinds)
	summary := "derive links: " + strings.Join(kinds, ", ")
	build := func(t *txn) error {
		t.forceLinks = true
		// Passes repeat while they change something, so a record whose
		// target an earlier record's rule created links to it too.
		for pass := 0; pass < linkDepthMax; pass++ {
			before := len(t.changes)
			for _, kind := range kinds {
				recs, err := recordsOfKind(t.tx, kind)
				if err != nil {
					return err
				}
				for _, rec := range recs {
					if rec.IsArchived() && !opts.IncludeArchived {
						continue
					}
					if pass == 0 {
						res.Scanned[kind]++
					}
					if err := t.deriveLinks(rec.Ref(), nil); err != nil {
						return fmt.Errorf("derive links of %s: %w", RefText(rec.Ref()), err)
					}
				}
			}
			if len(t.changes) == before {
				break
			}
		}
		res.count(t.changes)
		return nil
	}
	if opts.DryRun {
		return res, s.dryWrite(actor, build)
	}
	cs, err := s.write(actor, "relations.derive", summary, 0, false, build)
	if cs != nil {
		res.ChangeSet = cs.Number
	}
	return res, err
}

// count tallies the changes of a run.
func (r *DeriveLinksResult) count(changes []FieldChange) {
	for _, ch := range changes {
		switch ch.Op {
		case OpCreate:
			r.Created[ch.Ref.Kind]++
			r.Records = append(r.Records, ch.Ref)
		case OpRelate:
			if rel, err := decodeAs[Relation](ch.New); err == nil {
				r.Related[rel.Kind+": "+Text(rel.Meta[LinkMetaKey])]++
				r.Relations = append(r.Relations, rel)
			}
		case OpUnrelate:
			if rel, err := decodeAs[Relation](ch.Old); err == nil {
				r.Unrelated[rel.Kind+": "+Text(rel.Meta[LinkMetaKey])]++
			}
		}
	}
}

// linkRuleKinds is the nouns among want (every registered noun when empty)
// that declare link rules, in kind order.
func (s *Store) linkRuleKinds(want []string) []string {
	var out []string
	for _, schema := range s.reg.List() {
		if schema.HasLinkRules() && (len(want) == 0 || slices.Contains(want, schema.Kind)) {
			out = append(out, schema.Kind)
		}
	}
	slices.Sort(out)
	return out
}

// dryWrite runs build in a transaction it always rolls back.
func (s *Store) dryWrite(actor core.Actor, build func(t *txn) error) error {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // always rolled back
	t := &txn{s: s, tx: tx, now: time.Now().UTC(), touched: map[core.Ref]bool{}, actor: actor}
	if err := tx.QueryRow("SELECT COALESCE(MAX(number), 0) + 1 FROM change_sets").Scan(&t.num); err != nil {
		return err
	}
	return build(t)
}
