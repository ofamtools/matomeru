package data

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"ofam.dev/ochazuke/core"
)

// MergeContextByValue makes context one record per value: for each canonKey
// held by more than one active context record, the oldest survives and the
// others are archived (never deleted). The survivor takes the union of their
// marks (official, pinned, starred), their notes, their relations (tags,
// notes about them, links; each related again to the survivor, the old
// relation kept), and every pane and task they were seen in (seenIn).
//
// Every context record's existing sighting count becomes an occurrence
// record that stands for it (count), with the pane, task and source the
// record knew (source historic when it knew none), and the survivor's
// cached tally is their sum. A context record whose count was already
// carried over (an occurrence with migratedFrom it) is not counted again, so
// a second run changes nothing; a run after new duplicates appeared merges
// only those.
//
// Survivors, archives and moved relations are change sets (batches of
// contextMergeBatch); the occurrence rows are bookkeeping (RecordOccurrences),
// which also relates each survivor to every pane and task its records were
// seen in (seenIn).

// ContextMergeReport is what MergeContextByValue found and did (or, on a
// dry run, would do).
type ContextMergeReport struct {
	Records          int  `json:"records"`          // active context records read
	Values           int  `json:"values"`           // distinct canonKeys
	DuplicatedValues int  `json:"duplicatedValues"` // canonKeys held by more than one record
	Survivors        int  `json:"survivors"`        // records kept for a duplicated value
	Archived         int  `json:"archived"`         // duplicates archived
	RelationsMoved   int  `json:"relationsMoved"`   // relations related again to a survivor
	Occurrences      int  `json:"occurrences"`      // occurrence rows carrying a count over
	Historic         int  `json:"historic"`         // of those, rows with no known source
	DryRun           bool `json:"dryRun,omitempty"`
}

// contextMergeBatch is how many records one merge change set writes.
const contextMergeBatch = 1000

func (s *Store) MergeContextByValue(dryRun bool, actor core.Actor) (ContextMergeReport, error) {
	rep := ContextMergeReport{DryRun: dryRun}
	res, err := s.Query(Query{Kind: KindContext})
	if err != nil {
		return rep, err
	}
	migrated, err := s.migratedContextIDs()
	if err != nil {
		return rep, err
	}
	groups := map[string][]Record{}
	var order []string
	for _, rec := range res.Items {
		key := rec.Text("canonKey")
		if key == "" {
			key = "id:" + rec.ID // no value key: a group of its own
		}
		if groups[key] == nil {
			order = append(order, key)
		}
		groups[key] = append(groups[key], rec)
	}
	rep.Records, rep.Values = len(res.Items), len(groups)
	plan := contextMergePlan{}
	for _, key := range order {
		plan.addGroup(groups[key], migrated, &rep)
		if err := s.planMovedRelations(&plan, groups[key], &rep); err != nil {
			return rep, err
		}
	}
	if dryRun {
		return rep, nil
	}
	return rep, s.applyContextMerge(plan, actor)
}

// migratedContextIDs are the context records whose count an occurrence
// already carries over.
func (s *Store) migratedContextIDs() (map[string]bool, error) {
	rows, err := s.db.Query("SELECT json_extract(fields, '$.migratedFrom.id') FROM records WHERE kind = ? AND json_extract(fields, '$.migratedFrom.id') IS NOT NULL", KindContextOccurrence)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// contextMergePlan is every write the merge makes.
type contextMergePlan struct {
	archive     []PatchInput
	survivors   []PatchInput
	relate      []RelateInput
	occurrences []OccurrenceInput
}

// addGroup plans the merge of the records holding one value.
func (p *contextMergePlan) addGroup(recs []Record, migrated map[string]bool, rep *ContextMergeReport) {
	slices.SortStableFunc(recs, func(a, b Record) int { return a.CreatedAt.Compare(b.CreatedAt) })
	survivor := recs[0]
	var carried []OccurrenceInput
	for i, rec := range recs {
		if !migrated[rec.ID] {
			o := carriedOccurrence(rec, survivor.Ref())
			o.Tallied = i == 0 // the survivor's own count is its tally already
			carried = append(carried, o)
		}
	}
	rep.Occurrences += len(carried)
	for _, o := range carried {
		if o.Source == "historic" {
			rep.Historic++
		}
	}
	p.occurrences = append(p.occurrences, carried...)
	if len(recs) == 1 {
		return
	}
	rep.DuplicatedValues++
	rep.Survivors++
	if f := survivorFields(recs); len(f) > 0 {
		p.survivors = append(p.survivors, PatchInput{Ref: survivor.Ref(), Fields: f})
	}
	for _, dup := range recs[1:] {
		rep.Archived++
		p.archive = append(p.archive, PatchInput{Ref: dup.Ref(), Fields: map[string]any{ColArchiveStatus: ArchiveArchived}})
	}
}

// planMovedRelations relates the survivor of a value (its oldest record,
// recs sorted by addGroup) as each duplicate is related: the same kind,
// direction, other end and meta. Relations between the value's own records
// are left out.
func (s *Store) planMovedRelations(p *contextMergePlan, recs []Record, rep *ContextMergeReport) error {
	if len(recs) < 2 {
		return nil
	}
	survivor := recs[0].Ref()
	own := map[core.Ref]bool{}
	for _, rec := range recs {
		own[rec.Ref()] = true
	}
	for _, dup := range recs[1:] {
		rels, err := s.Related(dup.Ref(), "", Both)
		if err != nil {
			return err
		}
		for _, rel := range rels {
			in := RelateInput{From: rel.From, Kind: rel.Kind, To: rel.To, Meta: rel.Meta}
			if rel.From == dup.Ref() {
				in.From = survivor
			}
			if rel.To == dup.Ref() {
				in.To = survivor
			}
			if own[in.From] && own[in.To] {
				continue
			}
			rep.RelationsMoved++
			p.relate = append(p.relate, in)
		}
	}
	return nil
}

// survivorFields are the union of a value's records' marks and notes the
// survivor does not hold yet.
func survivorFields(recs []Record) map[string]any {
	f := map[string]any{}
	var notes []string
	starred := false
	for _, rec := range recs {
		for _, mark := range []string{"official", "pinned"} {
			if rec.Bool(mark) {
				f[mark] = true
			}
		}
		if n := strings.TrimSpace(rec.Text("notes")); n != "" && !slices.Contains(notes, n) {
			notes = append(notes, n)
		}
		starred = starred || rec.StarStatus == StarStarred
	}
	if joined := strings.Join(notes, "\n\n"); joined != strings.TrimSpace(recs[0].Text("notes")) {
		f["notes"] = joined
	}
	if starred && recs[0].StarStatus != StarStarred {
		f[ColStarStatus] = StarStarred
	}
	for _, mark := range []string{"official", "pinned"} {
		if recs[0].Bool(mark) {
			delete(f, mark) // the survivor has it already
		}
	}
	return f
}

// carriedOccurrence is the occurrence row that carries rec's sighting count
// over to the survivor.
func carriedOccurrence(rec Record, survivor core.Ref) OccurrenceInput {
	n, _ := number(rec.Fields[ContextOccurrencesField])
	at := rec.Time(ContextLastSeenField)
	if at.IsZero() {
		at = rec.UpdatedAt
	}
	o := OccurrenceInput{Context: survivor, Title: rec.Text("value"), Source: rec.Text("source"), At: at, Count: max(int(n), 1),
		Line: int(numberOr(rec.Fields["line"])), Col: int(numberOr(rec.Fields["col"])), MigratedFrom: rec.Ref()}
	if o.Source == "" {
		o.Source = "historic"
	}
	if p, ok := rec.RefField("pane"); ok {
		o.Pane = p
	}
	if t, ok := rec.RefField("task"); ok {
		o.Task = t
	}
	return o
}

func numberOr(v any) float64 {
	n, _ := number(v)
	return n
}

// applyContextMerge writes the plan: survivors, archives and relations as
// change sets (in batches), then the occurrence rows as bookkeeping.
func (s *Store) applyContextMerge(p contextMergePlan, actor core.Actor) error {
	for _, step := range []struct {
		action  string
		patches []PatchInput
	}{{"context.merge.survivors", p.survivors}, {"context.merge.archive", p.archive}} {
		for start := 0; start < len(step.patches); start += contextMergeBatch {
			batch := step.patches[start:min(start+contextMergeBatch, len(step.patches))]
			if _, err := s.PatchMany(batch, step.action, fmt.Sprintf("%s: %d context records", step.action, len(batch)), actor); err != nil {
				return err
			}
		}
	}
	if err := s.relateMergedContext(p.relate, actor); err != nil {
		return err
	}
	slices.SortStableFunc(p.occurrences, func(a, b OccurrenceInput) int { return cmp.Compare(a.At.UnixNano(), b.At.UnixNano()) })
	return s.RecordOccurrences(p.occurrences)
}

// relateMergedContext relates survivors as their duplicates were related,
// in one change set (a relation already there is left as it is).
func (s *Store) relateMergedContext(rels []RelateInput, actor core.Actor) error {
	if len(rels) == 0 {
		return nil
	}
	_, err := s.write(actor, "context.merge.relate", fmt.Sprintf("relate %d merged context items to where they were seen", len(rels)), 0, false, func(t *txn) error {
		for _, in := range rels {
			if have, err := findRelation(t.tx, in.From, in.Kind, in.To); err != nil || have != nil {
				if err != nil {
					return err
				}
				continue
			}
			if err := t.apply(FieldChange{Ref: in.From, Op: OpRelate, New: Relation{From: in.From, Kind: in.Kind, To: in.To, Meta: in.Meta, CreatedAt: time.Now()}}); err != nil {
				return err
			}
		}
		return nil
	})
	return err
}
