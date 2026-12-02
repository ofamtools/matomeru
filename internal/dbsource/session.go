package dbsource

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/ext"
	"ofam.dev/matomeru/internal/sqlitedb"
	"ofam.dev/ochazuke/core"
)

// Open makes or reuses the database record of the SQLite file at path (the
// record whose path is the same file) and stamps openedAt; an archived one
// is restored. readOnly, when given, sets the record's readOnly field. The
// file must be SQLite; it is opened read-only to check and never created.
func (s *Source) Open(path string, readOnly *bool, now time.Time, actor core.Actor) (*data.Record, bool, error) {
	path = ExpandPath(path)
	c, err := sqlitedb.Open(path, true)
	if err != nil {
		return nil, false, err
	}
	c.Close()
	fields := map[string]any{"openedAt": now.UTC().Format(data.TimeFormat)}
	if readOnly != nil {
		fields["readOnly"] = *readOnly
	}
	have, err := s.Store.GetByField(KindDatabase, "path", path)
	if err == nil {
		if have.IsArchived() {
			if _, _, err := s.Store.Restore(have.Ref(), actor); err != nil {
				return nil, false, err
			}
		}
		rec, _, err := s.Store.Patch(data.PatchInput{Ref: have.Ref(), Fields: fields, Summary: "open database " + path}, actor)
		return rec, false, err
	}
	if !errors.Is(err, data.ErrNotFound) {
		return nil, false, err
	}
	fields["path"] = path
	fields["name"] = filepath.Base(path)
	fields["driver"] = "sqlite"
	if readOnly == nil {
		fields["readOnly"] = false
	}
	rec, _, err := s.Store.Create(data.CreateInput{Kind: KindDatabase, Fields: fields}, actor)
	return rec, true, err
}

// QueryRun is the outcome of one db.query run.
type QueryRun struct {
	Query  *data.Record    `json:"query"`
	Page   *data.Record    `json:"page,omitempty"`
	Result sqlitedb.Result `json:"result"`
}

// RunQuery runs the SQL of the db.query id against its database: read-only
// when the database is read-only (a write then fails with a clear error),
// in a transaction otherwise. It keeps at most database.queryRows rows, puts
// them on the query's result page (a ui.page whose root is a table, made on
// the first run) and records lastRunAt, rowCount, affected and lastError.
func (s *Source) RunQuery(ctx context.Context, id string, now time.Time, actor core.Actor) (QueryRun, error) {
	q, err := s.Store.Get(core.Ref{Kind: KindQuery, ID: id})
	if err != nil {
		return QueryRun{}, err
	}
	run := QueryRun{Query: q}
	dbRef, ok := q.RefField("database")
	if !ok {
		return run, fmt.Errorf("db.query %s names no database", id)
	}
	db, err := s.Store.Get(dbRef)
	if err != nil {
		return run, err
	}
	fields := map[string]any{"lastRunAt": now.UTC().Format(data.TimeFormat)}
	c, err := s.conn(*db, true)
	if err == nil {
		run.Result, err = c.Run(ctx, q.Text("sql"), s.settings().queryRows())
		c.Close()
		if errors.Is(err, sqlitedb.ErrReadOnly) {
			err = fmt.Errorf("%w (%v)", s.readOnlyError(*db), err)
		}
	}
	fields["rowCount"], fields["affected"], fields["lastError"] = len(run.Result.Rows), run.Result.Affected, ""
	if err != nil {
		fields["lastError"] = err.Error()
	} else if len(run.Result.Columns) > 0 {
		page, perr := s.resultPage(*q, run.Result, actor)
		if perr != nil {
			return run, perr
		}
		run.Page = page
		fields["resultPage"] = refValue(data.KindPage, page.ID)
	}
	rec, _, perr := s.Store.Patch(data.PatchInput{Ref: q.Ref(), Fields: fields, Summary: "run db.query " + id}, actor)
	if perr == nil {
		run.Query = rec
	}
	return run, errors.Join(err, perr)
}

// resultPage writes the rows of a run on the query's result page, making
// the page on the first run.
func (s *Source) resultPage(q data.Record, res sqlitedb.Result, actor core.Actor) (*data.Record, error) {
	cols := make([]any, len(res.Columns))
	for i, c := range res.Columns {
		cols[i] = c
	}
	rows := make([]any, len(res.Rows))
	for i, r := range res.Rows {
		rows[i] = r
	}
	title := "Query: " + q.Text("name")
	if q.Text("name") == "" {
		title = "Query " + q.ID
	}
	summary := fmt.Sprintf("%d rows", len(res.Rows))
	if res.Truncated {
		summary += " (more not kept: database.queryRows)"
	}
	fields := map[string]any{
		"title":    title,
		"pageKind": "screen",
		"summary":  summary,
		"root": map[string]any{
			"id": "db.query/" + q.ID + "/result", "kind": "table", "focusable": true,
			"traits": []any{"nav", "scroll", "filter"},
			"props":  map[string]any{"columns": cols, "rows": rows},
		},
	}
	if ref, ok := q.RefField("resultPage"); ok {
		if _, err := s.Store.Get(ref); err == nil {
			rec, _, err := s.Store.Patch(data.PatchInput{Ref: ref, Fields: fields, Summary: "db.query result " + q.ID}, actor)
			return rec, err
		}
	}
	rec, _, err := s.Store.Create(data.CreateInput{Kind: data.KindPage, Fields: fields}, actor)
	return rec, err
}

// PageTable moves a table's rows window by delta pages (or to offset when
// absolute) and returns the new offset; the offset is the table's local
// field, so the rows source serves the new window.
func (s *Source) PageTable(tableID string, delta int, offset *int, actor core.Actor) (int, error) {
	ref := core.Ref{Kind: KindTable, ID: tableID}
	next := s.tableOffset(tableID) + delta*s.settings().pageSize()
	if offset != nil {
		next = *offset
	}
	next = max(next, 0)
	if _, err := s.Store.Get(ref); errors.Is(err, data.ErrNotFound) {
		served, err := s.Records(context.Background(), KindTable)
		if err != nil {
			return 0, err
		}
		var found *data.Record
		for i := range served {
			if served[i].ID == tableID {
				found = &served[i]
			}
		}
		if found == nil {
			return 0, fmt.Errorf("no db.table %s", tableID)
		}
		if _, err := ext.Shadow(s.Store, *found, actor); err != nil {
			return 0, err
		}
	} else if err != nil {
		return 0, err
	}
	_, _, err := s.Store.Patch(data.PatchInput{Ref: ref, Fields: map[string]any{"offset": next}}, actor)
	return next, err
}
