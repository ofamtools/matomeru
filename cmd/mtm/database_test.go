package main

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ofam.dev/matomeru/internal/dbsource"
)

// sqliteFile makes a SQLite file with an items table of n rows (never the
// owner's database).
func sqliteFile(t *testing.T, n int) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "explore.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE items (id INTEGER PRIMARY KEY, title TEXT)`); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= n; i++ {
		if _, err := db.Exec(`INSERT INTO items (title) VALUES (?)`, fmt.Sprintf("item %d", i)); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func fileTitle(t *testing.T, path string, id int) string {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var title string
	if err := db.QueryRow(`SELECT title FROM items WHERE id = ?`, id).Scan(&title); err != nil {
		t.Fatal(err)
	}
	return title
}

// The database session over the CLI and MCP: open a file, list its tables
// and a table's rows, edit a cell (the file changes) and undo it, run a
// query, and see a read-only database refuse the edit.
func TestDatabaseSessionCLI(t *testing.T) {
	servedCLI(t)
	c := cli{t: t, db: os.Getenv("MTM_DB")}
	path := sqliteFile(t, 60)

	db := decode[record](t, c.json("database", "open", path, "--format", "json"))
	if db.Kind != dbsource.KindDatabase || db.Fields["path"] != path {
		t.Fatalf("database open = %+v", db)
	}
	tid := dbsource.TableID(db.ID, "items")
	tables := decode[[]record](t, c.json("db.table", "list", "--field", "database="+db.ID, "--format", "json"))
	if len(tables) != 1 || tables[0].ID != tid {
		t.Fatalf("db.table list = %+v", tables)
	}
	rows := decode[[]record](t, c.json("db.row", "list", "--field", "dbTable="+tid, "--format", "json"))
	if len(rows) != dbsource.DefaultPageSize {
		t.Fatalf("db.row list: %d rows, want the %d-row window", len(rows), dbsource.DefaultPageSize)
	}
	c.ok("db.table", "page", tid)
	if rows = decode[[]record](t, c.json("db.row", "list", "--field", "dbTable="+tid, "--format", "json")); len(rows) != 10 {
		t.Fatalf("second page: %d rows", len(rows))
	}

	rid := dbsource.ChildID(tid, "55")
	c.ok("db.row", "edit", rid, "--field", "title=from the cli")
	if got := fileTitle(t, path, 55); got != "from the cli" {
		t.Fatalf("after edit the file holds %q", got)
	}
	c.ok("undo")
	if got := fileTitle(t, path, 55); got != "item 55" {
		t.Fatalf("after undo the file holds %q", got)
	}

	mcp := decode[struct {
		Items []record `json:"items"`
	}](t, c.ok("mcp", "call", "data.query", fmt.Sprintf(`{"kind":"db.row","parent":{"kind":"db.table","id":%q},"parentField":"dbTable"}`, tid)))
	if len(mcp.Items) != 10 {
		t.Fatalf("MCP data.query db.row: %d rows", len(mcp.Items))
	}

	q := decode[record](t, c.json("db.query", "create", "--field", "name=count", "--field", "sql=SELECT count(*) AS n FROM items",
		"--field", "database=database:"+db.ID, "--format", "json"))
	run := decode[struct {
		Result struct {
			Rows [][]any `json:"Rows"`
		} `json:"result"`
		Page *record `json:"page"`
	}](t, c.json("db.query", "run", q.ID))
	if run.Page == nil || len(run.Result.Rows) != 1 || fmt.Sprint(run.Result.Rows[0][0]) != "60" {
		t.Fatalf("db.query run = %+v", run)
	}

	c.ok("database", "open", path, "--read-only", "true")
	if msg := c.fails("db.row", "edit", rid, "--field", "title=refused"); !strings.Contains(msg, "read-only") {
		t.Fatalf("read-only edit error = %q", msg)
	}
	if got := fileTitle(t, path, 55); got != "item 55" {
		t.Fatalf("read-only database changed: %q", got)
	}
}
