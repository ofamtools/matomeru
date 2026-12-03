package dbsource

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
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
	return s.moveTable(tableID, false, actor, func(cur, _ int) int {
		if offset != nil {
			return *offset
		}
		return cur + delta*s.settings().pageSize()
	})
}

// ScrollTable slides a table's rows window by rows rows (negative moves
// back), never before the first row nor past the last full window, and
// returns the new offset. A window one row on shows the row after the last
// one it showed, so a cursor at the window's edge goes on into the next
// row; a count beyond the table's length lands on its last window.
func (s *Source) ScrollTable(tableID string, rows int, actor core.Actor) (int, error) {
	return s.moveTable(tableID, true, actor, func(cur, count int) int {
		return min(max(cur+rows, 0), max(count-s.settings().pageSize(), 0))
	})
}

// SlideTable is ScrollTable with the distance as text: N rows (negative
// back), Np pages, "end" (the last window) or "start" (the first).
func (s *Source) SlideTable(tableID, spec string, actor core.Actor) (int, error) {
	spec = strings.TrimSpace(spec)
	const far = 1 << 40 // beyond any table; ScrollTable clamps it
	rows := 0
	switch {
	case spec == "end":
		rows = far
	case spec == "start":
		rows = -far
	default:
		pages := strings.HasSuffix(spec, "p")
		n, err := strconv.Atoi(strings.TrimSuffix(spec, "p"))
		if err != nil {
			return 0, fmt.Errorf("slide %q: want N rows, Np pages, end or start", spec)
		}
		rows = n
		if pages {
			rows = n * s.settings().pageSize()
		}
	}
	return s.ScrollTable(tableID, rows, actor)
}

// TableOf is the id of the table that id belongs to: the id itself for a
// db.table, the table of a db.row or db.column id.
func TableOf(id string) string {
	if dbID, table, _, ok := ParseID(id); ok {
		return TableID(dbID, table)
	}
	return id
}

// moveTable sets a table's window offset to next(current offset, row count);
// the row count is read only when needCount.
func (s *Source) moveTable(tableID string, needCount bool, actor core.Actor, next func(cur, count int) int) (int, error) {
	tableID = TableOf(tableID)
	ref := core.Ref{Kind: KindTable, ID: tableID}
	_, getErr := s.Store.Get(ref)
	if getErr != nil && !errors.Is(getErr, data.ErrNotFound) {
		return 0, getErr
	}
	count := 0
	if needCount || getErr != nil {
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
		count = intOf(found.Fields["rowCount"])
		if getErr != nil {
			if _, err := ext.Shadow(s.Store, *found, actor); err != nil {
				return 0, err
			}
		}
	}
	to := max(next(s.tableOffset(tableID), count), 0)
	_, _, err := s.Store.Patch(data.PatchInput{Ref: ref, Fields: map[string]any{"offset": to}}, actor)
	return to, err
}
