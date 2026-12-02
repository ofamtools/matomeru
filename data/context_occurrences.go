package data

import (
	"cmp"
	"fmt"
	"time"

	"ofam.dev/ochazuke/core"
)

// Sighting fields of a context record (data/nouns/context.json): how many
// times the item was seen in its pane, and when first and last.
const (
	ContextOccurrencesField = "occurrences"
	ContextFirstSeenField   = "firstSeenAt"
	ContextLastSeenField    = "lastSeenAt"
)

// ContextOccurrencesReport is what BackfillContextOccurrences found and did.
type ContextOccurrencesReport struct {
	Records    int  `json:"records"`    // context records read (archived too)
	CanonKeys  int  `json:"canonKeys"`  // distinct canonKeys
	Groups     int  `json:"groups"`     // distinct pane + canonKey pairs
	Duplicates int  `json:"duplicates"` // records sharing a pair with an older record
	Missing    int  `json:"missing"`    // records lacking any sighting field
	Updated    int  `json:"updated"`    // records written (0 on a dry run)
	DryRun     bool `json:"dryRun,omitempty"`
}

// contextBackfillBatch is how many records one backfill change set writes.
const contextBackfillBatch = 500

// contextSightingRow is one context record as the backfill reads it: its
// pane + canonKey group and which sighting fields it lacks.
type contextSightingRow struct {
	id, group                string
	noCount, noFirst, noLast bool
}

// contextSpan is the earliest creation and latest update in a group.
type contextSpan struct{ first, last int64 }

// BackfillContextOccurrences gives every context record without sighting
// fields its sightings as the records already in the store tell them: each
// record counts as one sighting (so the total of a canonKey across panes is
// the number of its records), and firstSeenAt/lastSeenAt are the earliest
// creation and latest update among the records of the same pane and
// canonKey. Only missing fields are written, so a second run writes nothing.
// The fields are bookkeeping fields: UpdatedAt does not move.
func (s *Store) BackfillContextOccurrences(dryRun bool, actor core.Actor) (ContextOccurrencesReport, error) {
	rep := ContextOccurrencesReport{DryRun: dryRun}
	all, spans, err := s.readContextSightings(&rep)
	if err != nil {
		return rep, err
	}
	var batch []PatchInput
	for _, r := range all {
		fields := r.missingFields(spans[r.group])
		if len(fields) == 0 {
			continue
		}
		rep.Missing++
		batch = append(batch, PatchInput{Ref: core.Ref{Kind: KindContext, ID: r.id}, Fields: fields})
		if len(batch) < contextBackfillBatch {
			continue
		}
		if err := s.writeBackfillBatch(&rep, batch, actor); err != nil {
			return rep, err
		}
		batch = nil
	}
	return rep, s.writeBackfillBatch(&rep, batch, actor)
}

func (r contextSightingRow) missingFields(sp contextSpan) map[string]any {
	stamp := func(n int64) string { return time.Unix(0, n).UTC().Format(TimeFormat) }
	fields := map[string]any{}
	if r.noCount {
		fields[ContextOccurrencesField] = 1
	}
	if r.noFirst {
		fields[ContextFirstSeenField] = stamp(sp.first)
	}
	if r.noLast {
		fields[ContextLastSeenField] = stamp(sp.last)
	}
	return fields
}

func (s *Store) writeBackfillBatch(rep *ContextOccurrencesReport, batch []PatchInput, actor core.Actor) error {
	if len(batch) == 0 || rep.DryRun {
		return nil
	}
	if _, err := s.PatchMany(batch, "context.occurrences.backfill", fmt.Sprintf("backfill sightings of %d context records", len(batch)), actor); err != nil {
		return err
	}
	rep.Updated += len(batch)
	return nil
}

// readContextSightings reads every context record's group and missing
// sighting fields, and each group's span, counting into rep.
func (s *Store) readContextSightings(rep *ContextOccurrencesReport) ([]contextSightingRow, map[string]contextSpan, error) {
	rows, err := s.db.Query(`SELECT id, COALESCE(json_extract(fields, '$.pane.id'), ''), COALESCE(json_extract(fields, '$.canonKey'), ''), created_at, updated_at,
		json_extract(fields, '$.` + ContextOccurrencesField + `') IS NULL, json_extract(fields, '$.` + ContextFirstSeenField + `') IS NULL, json_extract(fields, '$.` + ContextLastSeenField + `') IS NULL
		FROM records WHERE kind = '` + KindContext + `' ORDER BY created_at, seq`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var all []contextSightingRow
	spans := map[string]contextSpan{}
	canon := map[string]bool{}
	for rows.Next() {
		var r contextSightingRow
		var pane, key string
		var created, updated int64
		if err := rows.Scan(&r.id, &pane, &key, &created, &updated, &r.noCount, &r.noFirst, &r.noLast); err != nil {
			return nil, nil, err
		}
		// A record without a canonKey is a group of its own.
		r.group = cmp.Or(key, "\x00id:"+r.id) + "\x00" + pane
		canon[key] = key != ""
		sp, seen := spans[r.group]
		if seen {
			rep.Duplicates++
			sp = contextSpan{first: min(sp.first, created), last: max(sp.last, updated)}
		} else {
			sp = contextSpan{first: created, last: updated}
		}
		spans[r.group] = sp
		all = append(all, r)
	}
	delete(canon, "")
	rep.Records, rep.CanonKeys, rep.Groups = len(all), len(canon), len(spans)
	return all, spans, rows.Err()
}
