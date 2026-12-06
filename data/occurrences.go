package data

import (
	"database/sql"
	"fmt"
	"time"

	"ofam.dev/ochazuke/core"
)

// Occurrences: one context record per value (canonKey), and one occurrence
// record per sighting of it, with refs to the context item, the pane it was
// seen in, and the prompt or response record it was scraped from when there
// is one. (No task ref: the pane says it, and a task's page would list every
// sighting under it.) The context record keeps a cached tally
// (occurrences, firstSeenAt, lastSeenAt) updated in the same transaction
// that inserts the occurrences, and a seenIn relation to each pane it was
// seen in, so a project's context lists follow where it was seen.
// Readers never count occurrence rows.
//
// Recording occurrences is bookkeeping: it writes no change set and moves
// no store revision, so the caches keyed on the revision (tables, project
// snapshots) are not rebuilt for it. The rows are records like any other:
// listed, shown, filtered and editable.

// KindContextOccurrence is the noun of one sighting of a context item
// ("occurrence" alone names schedule.occurrence in the CLI).
const KindContextOccurrence = "context.occurrence"

// RelSeenIn relates a context item to each pane it was seen in.
const RelSeenIn = "seenIn"

// OccurrenceInput is one sighting of a context item.
type OccurrenceInput struct {
	Context core.Ref // the context record seen
	Title   string   // the value as it was seen
	Source  string   // prompt, response, screen, document, historic, ...
	Of      core.Ref // the prompt or response record, when there is one
	Pane    core.Ref
	At      time.Time
	Count   int // sightings the row stands for; 0 means 1
	Line    int
	Col     int
	// MigratedFrom is the context record whose count the row carries over
	// (MergeContextByValue).
	MigratedFrom core.Ref
	// Tallied says the context record's cached tally holds the row's count
	// already (a record's own count carried over): the tally is left as it is.
	Tallied bool
}

func refField(r core.Ref) any {
	if r.Kind == "" || r.ID == "" {
		return nil
	}
	return map[string]any{"kind": r.Kind, "id": r.ID}
}

func (in OccurrenceInput) fields() map[string]any {
	f := map[string]any{"title": in.Title, "source": in.Source, "at": in.At.UTC().Format(time.RFC3339), "count": max(in.Count, 1)}
	for name, ref := range map[string]core.Ref{"context": in.Context, "of": in.Of, "pane": in.Pane, "migratedFrom": in.MigratedFrom} {
		if v := refField(ref); v != nil {
			f[name] = v
		}
	}
	if in.Line > 0 {
		f["line"] = in.Line
	}
	if in.Col > 0 {
		f["col"] = in.Col
	}
	return f
}

// RecordOccurrences inserts one occurrence record per input, adds each to
// its context record's cached tally and relates the context record to the
// pane it was seen in, in one transaction, without a change set.
func (s *Store) RecordOccurrences(ins []OccurrenceInput) error {
	if s == nil || len(ins) == 0 {
		return nil
	}
	s.wmu.Lock()
	defer s.wmu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck
	for _, in := range ins {
		if err := s.recordOccurrence(tx, in); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.prepareWanted()
	return nil
}

const occurrenceTallySQL = `UPDATE records SET fields = json_set(fields,
	'$.` + ContextOccurrencesField + `', COALESCE(json_extract(fields, '$.` + ContextOccurrencesField + `'), 0) + ?,
	'$.` + ContextFirstSeenField + `', COALESCE(json_extract(fields, '$.` + ContextFirstSeenField + `'), ?),
	'$.` + ContextLastSeenField + `', CASE WHEN COALESCE(json_extract(fields, '$.` + ContextLastSeenField + `'), '') < ? THEN ? ELSE json_extract(fields, '$.` + ContextLastSeenField + `') END)
	WHERE kind = ? AND id = ?`

// occurrenceInsertSQL and occurrenceSeenInSQL are the other writes of one
// occurrence; like occurrenceTallySQL they run as prepared statements
// (record_statements.go).
const (
	occurrenceInsertSQL = "INSERT INTO records (kind, id, fields, created_at, updated_at) VALUES (?, ?, ?, ?, ?)"
	occurrenceSeenInSQL = "INSERT OR IGNORE INTO relations (" + relationCols + ") VALUES (?, ?, ?, ?, ?, ?, 0, '{}', ?)"
)

func (s *Store) recordOccurrence(tx *sql.Tx, in OccurrenceInput) error {
	if in.Context.ID == "" {
		return fmt.Errorf("data: occurrence without a context record")
	}
	if in.At.IsZero() {
		in.At = time.Now()
	}
	at := unixNano(in.At)
	if _, err := s.execIn(tx, occurrenceInsertSQL,
		KindContextOccurrence, newID(), toJSON(in.fields()), at, at); err != nil {
		return err
	}
	stamp := in.At.UTC().Format(TimeFormat)
	if !in.Tallied {
		if _, err := s.execIn(tx, occurrenceTallySQL, max(in.Count, 1), stamp, stamp, stamp, in.Context.Kind, in.Context.ID); err != nil {
			return err
		}
	}
	// seenIn goes to the pane (its task follows from the pane).
	for _, to := range []core.Ref{in.Pane} {
		if to.Kind == "" || to.ID == "" {
			continue
		}
		if _, err := s.execIn(tx, occurrenceSeenInSQL,
			newID(), in.Context.Kind, in.Context.ID, RelSeenIn, to.Kind, to.ID, at); err != nil {
			return err
		}
	}
	return nil
}

// occurrenceContextsOfSQL seeks the occurrences read from one record through
// the (kind, of.id) reference index (ensureRefIndexes), named so a store
// without planner statistics does not walk every occurrence.
const occurrenceContextsOfSQL = `SELECT DISTINCT json_extract(fields, '$.context.id') FROM records INDEXED BY idx_records_kind_ref_of
	WHERE kind = '` + KindContextOccurrence + `' AND json_extract(fields, '$.of.id') = ?`

// contextsSeenInSQL seeks the context records with a seenIn relation to one
// record (relations_to).
const contextsSeenInSQL = `SELECT from_id FROM relations WHERE to_kind = ? AND to_id = ? AND kind = '` + RelSeenIn + `' AND from_kind = '` + KindContext + `'`

// OccurrenceContextsOf returns the IDs of the context records that have an
// occurrence read from of (a response page, a document): what a capture of
// of has counted before, in this session or an earlier one.
func (s *Store) OccurrenceContextsOf(of core.Ref) (map[string]bool, error) {
	if s == nil || of.ID == "" {
		return nil, nil
	}
	return s.idSet(occurrenceContextsOfSQL, of.ID)
}

// ContextsSeenIn returns the IDs of the context records seen in pane before
// (their seenIn relation, written with their first occurrence there).
func (s *Store) ContextsSeenIn(pane core.Ref) (map[string]bool, error) {
	if s == nil || pane.ID == "" {
		return nil, nil
	}
	return s.idSet(contextsSeenInSQL, pane.Kind, pane.ID)
}

func (s *Store) idSet(query string, args ...any) (map[string]bool, error) {
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := map[string]bool{}
	for rows.Next() {
		var id sql.NullString
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		if id.Valid && id.String != "" {
			ids[id.String] = true
		}
	}
	return ids, rows.Err()
}
