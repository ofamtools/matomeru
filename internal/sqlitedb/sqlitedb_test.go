package sqlitedb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
)

// fixture makes a SQLite file with a rowid table of n rows, a WITHOUT
// ROWID table keyed by two columns, and a view.
func fixture(t *testing.T, n int) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fixture.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	stmts := []string{
		`CREATE TABLE items (id INTEGER PRIMARY KEY, title TEXT NOT NULL, qty INTEGER DEFAULT 0)`,
		`CREATE TABLE pairs (a TEXT, b INTEGER, v TEXT, PRIMARY KEY (a, b)) WITHOUT ROWID`,
		`CREATE VIEW item_titles AS SELECT title FROM items`,
		`INSERT INTO pairs VALUES ('x', 1, 'one'), ('x', 2, 'two')`,
	}
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	for i := 1; i <= n; i++ {
		if _, err := db.Exec(`INSERT INTO items (title, qty) VALUES (?, ?)`, fmt.Sprintf("item %d", i), i); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func open(t *testing.T, path string, ro bool) *Conn {
	t.Helper()
	c, err := Open(path, ro)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func TestTablesColumnsAndWindows(t *testing.T) {
	ctx := context.Background()
	c := open(t, fixture(t, 120), true)
	tables, err := c.Tables(ctx)
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int64{}
	for _, tb := range tables {
		counts[tb.Name] = tb.RowCount
	}
	if counts["items"] != 120 || counts["pairs"] != 2 || counts["item_titles"] != 120 {
		t.Fatalf("tables = %+v", tables)
	}
	cols, err := c.Columns(ctx, "items")
	if err != nil || len(cols) != 3 || cols[0].Name != "id" || cols[0].PK != 1 || !cols[1].NotNull || cols[2].Default != "0" {
		t.Fatalf("columns = %+v (%v)", cols, err)
	}
	rows, err := c.Rows(ctx, "items", 50, 100)
	if err != nil || len(rows) != 20 || rows[0].Key != "101" || rows[0].Values["title"] != "item 101" {
		t.Fatalf("window 100+50 = %d rows, first %+v (%v)", len(rows), rows, err)
	}
	pairs, err := c.Rows(ctx, "pairs", 10, 0)
	if err != nil || len(pairs) != 2 || pairs[1].Key != `["x",2]` {
		t.Fatalf("pairs = %+v (%v)", pairs, err)
	}
	view, err := c.Rows(ctx, "item_titles", 5, 0)
	if err != nil || len(view) != 5 || view[0].Key != "" {
		t.Fatalf("view rows = %+v (%v)", view, err)
	}
}

func TestWritesAndReadOnly(t *testing.T) {
	ctx := context.Background()
	path := fixture(t, 3)
	ro := open(t, path, true)
	if err := ro.Update(ctx, "items", "1", map[string]any{"title": "x"}, nil); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("read-only update = %v", err)
	}
	if _, err := ro.Run(ctx, `UPDATE items SET qty = 0`, 0); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("read-only write SQL = %v", err)
	}
	c := open(t, path, false)
	if err := c.Update(ctx, "items", "2", map[string]any{"title": "renamed"}, []string{"qty"}); err != nil {
		t.Fatal(err)
	}
	if row, ok, _ := c.Get(ctx, "items", "2"); !ok || row.Values["title"] != "renamed" || row.Values["qty"] != nil {
		t.Fatalf("after update = %+v", row)
	}
	if err := c.Update(ctx, "pairs", `["x",2]`, map[string]any{"v": "deux"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := c.Delete(ctx, "items", "2"); err != nil {
		t.Fatal(err)
	}
	if key, err := c.Insert(ctx, "items", "2", map[string]any{"title": "back", "qty": 7}); err != nil || key != "2" {
		t.Fatalf("insert at key 2 = %q, %v", key, err)
	}
	if key, err := c.Insert(ctx, "items", "", map[string]any{"title": "new"}); err != nil || key != "4" {
		t.Fatalf("insert = %q, %v", key, err)
	}
	res, err := c.Run(ctx, `SELECT title FROM items ORDER BY id`, 2)
	if err != nil || len(res.Rows) != 2 || !res.Truncated || res.Columns[0] != "title" {
		t.Fatalf("query = %+v (%v)", res, err)
	}
	res, err = c.Run(ctx, `UPDATE items SET qty = 1`, 0)
	if err != nil || !res.Write || res.Affected != 4 {
		t.Fatalf("write SQL = %+v (%v)", res, err)
	}
}

func TestOpenRefusesNonSQLite(t *testing.T) {
	if _, err := Open(filepath.Join(t.TempDir(), "missing.db"), true); err == nil {
		t.Fatal("a missing file opened (it must never be created)")
	}
}
