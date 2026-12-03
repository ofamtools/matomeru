package dbsource

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/ext"
	"ofam.dev/matomeru/internal/sqlitedb"
	"ofam.dev/ochazuke/core"
)

var actor = core.Actor{Kind: "user", ID: "test"}

// explored is a store (in a temp file) with the db.row writer installed and
// a SQLite file of n items to open.
func explored(t *testing.T, n int) (*Source, string) {
	t.Helper()
	dir := t.TempDir()
	store, err := data.Open(filepath.Join(dir, "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	src := &Source{Store: store, Settings: func() Settings { return Settings{PageSize: 10, QueryRows: 100, OwnReadOnly: true} }}
	store.SetRecordWriters(func(name string) data.RecordWriter {
		if name == SourceRows {
			return RowWriter{Source: src}
		}
		return nil
	})
	path := filepath.Join(dir, "explore.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE items (id INTEGER PRIMARY KEY, title TEXT, tableName TEXT)`); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= n; i++ {
		if _, err := db.Exec(`INSERT INTO items (title, tableName) VALUES (?, 't')`, fmt.Sprintf("item %d", i)); err != nil {
			t.Fatal(err)
		}
	}
	return src, path
}

func served(t *testing.T, src *Source, kind string) map[string]data.Record {
	t.Helper()
	recs, err := src.Records(context.Background(), kind)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]data.Record{}
	for _, r := range recs {
		out[r.ID] = r
	}
	return out
}

func title(t *testing.T, path, key string) any {
	t.Helper()
	c, err := sqlitedb.Open(path, true)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	row, ok, err := c.Get(context.Background(), "items", key)
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		return nil
	}
	return row.Values["title"]
}

// Opening serves the file's tables, columns and a window of rows; paging
// moves the window; reopening reuses the record.
func TestOpenServesTablesColumnsRowWindows(t *testing.T) {
	src, path := explored(t, 25)
	db, created, err := src.Open(path, nil, time.Now(), actor)
	if err != nil || !created {
		t.Fatalf("open = %v, created %v", err, created)
	}
	if again, created, err := src.Open(path, nil, time.Now(), actor); err != nil || created || again.ID != db.ID {
		t.Fatalf("reopen made a new record: %v %v", created, err)
	}
	tid := TableID(db.ID, "items")
	if tb := served(t, src, KindTable)[tid]; tb.Fields["rowCount"] != int64(25) {
		t.Fatalf("db.table %s = %+v", tid, tb)
	}
	if col := served(t, src, KindColumn)[ChildID(tid, "title")]; col.Fields["type"] != "TEXT" {
		t.Fatalf("db.column title = %+v", col)
	}
	rows := served(t, src, KindRow)
	first, ok := rows[ChildID(tid, "1")]
	if len(rows) != 10 || !ok || first.Fields["title"] != "item 1" || first.Fields["col_tableName"] != "t" || first.Fields[FieldTableName] != "items" {
		t.Fatalf("rows window = %d rows, first %+v", len(rows), first)
	}
	if off, err := src.PageTable(tid, 2, nil, actor); err != nil || off != 20 {
		t.Fatalf("page +2 = %d, %v", off, err)
	}
	rows = served(t, src, KindRow)
	if _, ok := rows[ChildID(tid, "21")]; len(rows) != 5 || !ok {
		t.Fatalf("window at 20 = %v", rows)
	}
}

// Sliding moves the window by rows or pages, clamped to the table, and
// takes a row's id for its table's: the edges are the true first and last rows.
func TestSlideTableClampsToTheTable(t *testing.T) {
	src, path := explored(t, 25)
	db, _, err := src.Open(path, nil, time.Now(), actor)
	if err != nil {
		t.Fatal(err)
	}
	tid := TableID(db.ID, "items")
	for _, c := range []struct {
		id, spec string
		want     int
	}{
		{ChildID(tid, "3"), "1", 1}, // a row id names its table
		{tid, "1p", 11},
		{tid, "end", 15}, // 25 rows, windows of 10: the last full window
		{tid, "5", 15},   // never past it
		{tid, "-1", 14},
		{tid, "start", 0},
		{tid, "-3", 0}, // never before the first row
	} {
		got, err := src.SlideTable(c.id, c.spec, actor)
		if err != nil || got != c.want {
			t.Fatalf("slide %s of %s = %d, %v; want %d", c.spec, c.id, got, err, c.want)
		}
	}
	if _, err := src.SlideTable(tid, "sideways", actor); err == nil {
		t.Fatal("a bad slide was accepted")
	}
}

// A cell edit writes the column in the file and undo writes it back; delete
// removes the row and undo puts it back at its key.
func TestRowEditDeleteAndUndo(t *testing.T) {
	src, path := explored(t, 3)
	db, _, err := src.Open(path, nil, time.Now(), actor)
	if err != nil {
		t.Fatal(err)
	}
	rid := ChildID(TableID(db.ID, "items"), "2")
	row := served(t, src, KindRow)[rid]
	if _, err := ext.Shadow(src.Store, row, actor); err != nil {
		t.Fatal(err)
	}
	_, cs, err := src.Store.Patch(data.PatchInput{Ref: row.Ref(), Fields: map[string]any{"title": "edited"}}, actor)
	if err != nil || title(t, path, "2") != "edited" {
		t.Fatalf("edit = %v, file title %v", err, title(t, path, "2"))
	}
	if _, err := src.Store.Undo(cs.Number, actor); err != nil || title(t, path, "2") != "item 2" {
		t.Fatalf("undo edit = %v, file title %v", err, title(t, path, "2"))
	}
	cs, err = src.Store.Delete(row.Ref(), actor)
	if err != nil || title(t, path, "2") != nil {
		t.Fatalf("delete = %v, file title %v", err, title(t, path, "2"))
	}
	if _, err := src.Store.Undo(cs.Number, actor); err != nil || title(t, path, "2") != "item 2" {
		t.Fatalf("undo delete = %v, file title %v", err, title(t, path, "2"))
	}
}

// A read-only database refuses a cell edit with a clear error and its file
// keeps the value; a query against it still reads.
func TestReadOnlyRefusesWrites(t *testing.T) {
	src, path := explored(t, 2)
	ro := true
	db, _, err := src.Open(path, &ro, time.Now(), actor)
	if err != nil {
		t.Fatal(err)
	}
	row := served(t, src, KindRow)[ChildID(TableID(db.ID, "items"), "1")]
	if _, err := ext.Shadow(src.Store, row, actor); err != nil {
		t.Fatal(err)
	}
	_, _, err = src.Store.Patch(data.PatchInput{Ref: row.Ref(), Fields: map[string]any{"title": "nope"}}, actor)
	if !errors.Is(err, sqlitedb.ErrReadOnly) || title(t, path, "1") != "item 1" {
		t.Fatalf("read-only edit = %v, file title %v", err, title(t, path, "1"))
	}
	q, _, err := src.Store.Create(data.CreateInput{Kind: KindQuery, Fields: map[string]any{
		"name": "write", "sql": "UPDATE items SET title = 'x'", "database": refValue(KindDatabase, db.ID)}}, actor)
	if err != nil {
		t.Fatal(err)
	}
	run, err := src.RunQuery(context.Background(), q.ID, time.Now(), actor)
	if !errors.Is(err, sqlitedb.ErrReadOnly) || run.Query.Text("lastError") == "" {
		t.Fatalf("write SQL on read-only = %v, lastError %q", err, run.Query.Text("lastError"))
	}
}

// A query run keeps its rows on a table result page and records the run.
func TestQueryRunMakesResultPage(t *testing.T) {
	src, path := explored(t, 4)
	db, _, err := src.Open(path, nil, time.Now(), actor)
	if err != nil {
		t.Fatal(err)
	}
	q, _, err := src.Store.Create(data.CreateInput{Kind: KindQuery, Fields: map[string]any{
		"name": "titles", "sql": "SELECT id, title FROM items WHERE id > 1", "database": refValue(KindDatabase, db.ID)}}, actor)
	if err != nil {
		t.Fatal(err)
	}
	run, err := src.RunQuery(context.Background(), q.ID, time.Now(), actor)
	if err != nil || run.Page == nil || len(run.Result.Rows) != 3 {
		t.Fatalf("run = %+v (%v)", run, err)
	}
	if v, _ := run.Query.Value("rowCount"); fmt.Sprint(v) != "3" || run.Query.Text("lastRunAt") == "" {
		t.Fatalf("query after run = %+v", run.Query.Fields)
	}
	if ref, ok := run.Query.RefField("resultPage"); !ok || ref.ID != run.Page.ID {
		t.Fatalf("resultPage = %v", run.Query.Fields["resultPage"])
	}
	again, err := src.RunQuery(context.Background(), q.ID, time.Now(), actor)
	if err != nil || again.Page.ID != run.Page.ID {
		t.Fatalf("second run made a new page: %v", err)
	}
}

// mtm's own database opens read-only while database.openOwnReadOnly is on,
// and writable when it is off.
func TestOwnDatabaseReadOnlySetting(t *testing.T) {
	for _, ownReadOnly := range []bool{true, false} {
		src, _ := explored(t, 1)
		src.Settings = func() Settings { return Settings{PageSize: 10, OwnReadOnly: ownReadOnly} }
		own, _, err := src.Open(src.Store.DBPath(), nil, time.Now(), actor)
		if err != nil {
			t.Fatal(err)
		}
		if got := src.ReadOnly(*own); got != ownReadOnly {
			t.Fatalf("openOwnReadOnly=%v: own database read-only = %v", ownReadOnly, got)
		}
	}
}
