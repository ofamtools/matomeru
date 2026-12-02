// Package sqlitedb reads and writes any SQLite file: its tables, their
// columns, a window of their rows, one row by key, and free SQL. It is the
// I/O adapter behind the database, db.table, db.column, db.row and db.query
// nouns. It opens a file with the driver mtm's store uses (modernc sqlite),
// with a busy timeout, read-only (mode=ro) or read-write without creating
// the file (mode=rw), and never changes the file's journal mode: a WAL file
// stays WAL, so a reader runs beside the program holding it open and a
// writer waits for that program's write lock instead of failing.
package sqlitedb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	_ "modernc.org/sqlite" // the driver the store uses
)

// BusyTimeoutMS is how long a statement waits for another connection's lock.
const BusyTimeoutMS = 5000

// RowIDColumn is the key column of a table that has a rowid.
const RowIDColumn = "rowid"

// ErrReadOnly is returned for a write through a connection opened read-only.
var ErrReadOnly = errors.New("sqlitedb: the database is opened read-only")

// Conn is one open SQLite file.
type Conn struct {
	DB       *sql.DB
	Path     string
	ReadOnly bool
}

// DSN is the driver connection string of path: a file: URI with the busy
// timeout, mode=ro or mode=rw (never create).
func DSN(path string, readOnly bool) string {
	mode := "rw"
	if readOnly {
		mode = "ro"
	}
	u := url.URL{Path: path}
	return fmt.Sprintf("file:%s?mode=%s&_pragma=busy_timeout(%d)", u.EscapedPath(), mode, BusyTimeoutMS)
}

// Open opens the SQLite file at path. The file must exist; it is never
// created. A file that is not SQLite fails here.
func Open(path string, readOnly bool) (*Conn, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("sqlitedb: %w", err)
	}
	if st.IsDir() {
		return nil, fmt.Errorf("sqlitedb: %s is a directory", path)
	}
	db, err := sql.Open("sqlite", DSN(path, readOnly))
	if err != nil {
		return nil, fmt.Errorf("sqlitedb: open %s: %w", path, err)
	}
	db.SetMaxOpenConns(1)
	c := &Conn{DB: db, Path: path, ReadOnly: readOnly}
	var n int
	if err := db.QueryRow("SELECT count(*) FROM sqlite_master").Scan(&n); err != nil {
		db.Close()
		return nil, fmt.Errorf("sqlitedb: %s is not a SQLite database: %w", path, err)
	}
	return c, nil
}

// Close closes the file.
func (c *Conn) Close() error { return c.DB.Close() }

// Quote quotes an identifier for SQL.
func Quote(name string) string { return `"` + strings.ReplaceAll(name, `"`, `""`) + `"` }

// Table is one table or view of the file.
type Table struct {
	Name     string
	Type     string // table or view
	SQL      string
	RowCount int64
}

// Tables lists every table and view, sqlite's own tables included, with
// its row count.
func (c *Conn) Tables(ctx context.Context) ([]Table, error) {
	rows, err := c.DB.QueryContext(ctx, `SELECT name, type, coalesce(sql, '') FROM sqlite_master WHERE type IN ('table','view') ORDER BY name`)
	if err != nil {
		return nil, err
	}
	var out []Table
	for rows.Next() {
		var t Table
		if err := rows.Scan(&t.Name, &t.Type, &t.SQL); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		if err := c.DB.QueryRowContext(ctx, "SELECT count(*) FROM "+Quote(out[i].Name)).Scan(&out[i].RowCount); err != nil {
			out[i].RowCount = -1 // a view over a missing table: listed, not counted
		}
	}
	return out, nil
}

// TableCount is the number of tables and views.
func (c *Conn) TableCount(ctx context.Context) (int, error) {
	var n int
	err := c.DB.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type IN ('table','view')`).Scan(&n)
	return n, err
}

// Column is one column of a table (PRAGMA table_info).
type Column struct {
	Position int
	Name     string
	Type     string
	NotNull  bool
	Default  any
	PK       int // position in the primary key, 0 when not part of it
}

// Columns lists table's columns in declaration order.
func (c *Conn) Columns(ctx context.Context, table string) ([]Column, error) {
	rows, err := c.DB.QueryContext(ctx, `SELECT cid, name, type, "notnull", dflt_value, pk FROM pragma_table_info(?)`, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Column
	for rows.Next() {
		var col Column
		var notNull int
		if err := rows.Scan(&col.Position, &col.Name, &col.Type, &notNull, &col.Default, &col.PK); err != nil {
			return nil, err
		}
		col.NotNull = notNull != 0
		col.Default = Value(col.Default)
		out = append(out, col)
	}
	return out, rows.Err()
}

// KeyColumns are the columns that identify a row of table: rowid when the
// table has one, else its primary key columns in key order; none for a
// view, whose rows cannot be addressed.
func (c *Conn) KeyColumns(ctx context.Context, table string) ([]string, error) {
	if _, err := c.DB.ExecContext(ctx, "SELECT rowid FROM "+Quote(table)+" LIMIT 0"); err == nil {
		var typ string
		_ = c.DB.QueryRowContext(ctx, `SELECT type FROM sqlite_master WHERE name = ?`, table).Scan(&typ)
		if typ != "view" {
			return []string{RowIDColumn}, nil
		}
	}
	cols, err := c.Columns(ctx, table)
	if err != nil {
		return nil, err
	}
	keys := map[int]string{}
	for _, col := range cols {
		if col.PK > 0 {
			keys[col.PK] = col.Name
		}
	}
	out := make([]string, 0, len(keys))
	for i := 1; i <= len(keys); i++ {
		out = append(out, keys[i])
	}
	return out, nil
}

// Row is one row: its key (EncodeKey of its key columns' values, "" for a
// view's row) and its columns' values, in Columns order.
type Row struct {
	Key     string
	Columns []string
	Values  map[string]any
}

// Rows reads at most limit rows of table starting at offset, in key order
// (LIMIT/OFFSET: only the window is read, whatever the table's size).
func (c *Conn) Rows(ctx context.Context, table string, limit, offset int) ([]Row, error) {
	keys, err := c.KeyColumns(ctx, table)
	if err != nil {
		return nil, err
	}
	sel := make([]string, 0, len(keys)+1)
	for _, k := range keys {
		sel = append(sel, Quote(k))
	}
	order := ""
	if len(keys) > 0 {
		order = " ORDER BY " + strings.Join(sel, ", ")
	}
	sel = append(sel, "*")
	q := "SELECT " + strings.Join(sel, ", ") + " FROM " + Quote(table) + order + " LIMIT ? OFFSET ?"
	if limit <= 0 {
		limit = -1
	}
	rows, err := c.DB.QueryContext(ctx, q, limit, max(offset, 0))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	names, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	var out []Row
	for rows.Next() {
		vals := make([]any, len(names))
		ptrs := make([]any, len(names))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		row := Row{Columns: names[len(keys):], Values: map[string]any{}}
		for i, name := range row.Columns {
			row.Values[name] = Value(vals[len(keys)+i])
		}
		if len(keys) > 0 {
			kv := make([]any, len(keys))
			for i := range keys {
				kv[i] = Value(vals[i])
			}
			row.Key = EncodeKey(kv)
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// EncodeKey is the text form of a row key: the one value's text, or the
// JSON array of several.
func EncodeKey(vals []any) string {
	if len(vals) == 1 {
		return fmt.Sprint(vals[0])
	}
	b, _ := json.Marshal(vals)
	return string(b)
}

// decodeKey splits key into one value per key column.
func decodeKey(key string, n int) ([]any, error) {
	if n == 1 {
		return []any{key}, nil
	}
	var vals []any
	if err := json.Unmarshal([]byte(key), &vals); err != nil || len(vals) != n {
		return nil, fmt.Errorf("sqlitedb: key %q does not name %d key columns", key, n)
	}
	return vals, nil
}

// where builds the WHERE clause naming key's row.
func (c *Conn) where(ctx context.Context, table, key string) (string, []any, error) {
	keys, err := c.KeyColumns(ctx, table)
	if err != nil {
		return "", nil, err
	}
	if len(keys) == 0 {
		return "", nil, fmt.Errorf("sqlitedb: %s has no rowid or primary key; its rows cannot be addressed", table)
	}
	vals, err := decodeKey(key, len(keys))
	if err != nil {
		return "", nil, err
	}
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = Quote(k) + " = ?"
	}
	return " WHERE " + strings.Join(parts, " AND "), vals, nil
}

// Get reads the row of table with key; false when there is none.
func (c *Conn) Get(ctx context.Context, table, key string) (Row, bool, error) {
	where, args, err := c.where(ctx, table, key)
	if err != nil {
		return Row{}, false, err
	}
	rows, err := c.DB.QueryContext(ctx, "SELECT * FROM "+Quote(table)+where, args...)
	if err != nil {
		return Row{}, false, err
	}
	defer rows.Close()
	names, err := rows.Columns()
	if err != nil {
		return Row{}, false, err
	}
	if !rows.Next() {
		return Row{}, false, rows.Err()
	}
	vals := make([]any, len(names))
	ptrs := make([]any, len(names))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	if err := rows.Scan(ptrs...); err != nil {
		return Row{}, false, err
	}
	row := Row{Key: key, Columns: names, Values: map[string]any{}}
	for i, name := range names {
		row.Values[name] = Value(vals[i])
	}
	return row, true, nil
}

// inTx runs fn in one transaction, refusing on a read-only connection.
func (c *Conn) inTx(ctx context.Context, fn func(*sql.Tx) error) error {
	if c.ReadOnly {
		return ErrReadOnly
	}
	tx, err := c.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

// Update sets the columns of set and nulls the columns of unset on key's row
// of table, in one transaction. A row that is not there is an error.
func (c *Conn) Update(ctx context.Context, table, key string, set map[string]any, unset []string) error {
	where, wargs, err := c.where(ctx, table, key)
	if err != nil {
		return err
	}
	var parts []string
	var args []any
	for _, col := range sortedKeys(set) {
		parts = append(parts, Quote(col)+" = ?")
		args = append(args, set[col])
	}
	for _, col := range unset {
		if _, both := set[col]; !both {
			parts = append(parts, Quote(col)+" = NULL")
		}
	}
	if len(parts) == 0 {
		return nil
	}
	return c.inTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "UPDATE "+Quote(table)+" SET "+strings.Join(parts, ", ")+where, append(args, wargs...)...)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return fmt.Errorf("sqlitedb: %s has no row %s", table, key)
		}
		return nil
	})
}

// Insert adds a row of values to table and returns its key. A non-empty key
// puts the row back at that key (an undo of a delete).
func (c *Conn) Insert(ctx context.Context, table, key string, values map[string]any) (string, error) {
	keys, err := c.KeyColumns(ctx, table)
	if err != nil {
		return "", err
	}
	vals := map[string]any{}
	for k, v := range values {
		vals[k] = v
	}
	if key != "" && len(keys) > 0 {
		kv, err := decodeKey(key, len(keys))
		if err != nil {
			return "", err
		}
		for i, k := range keys {
			vals[k] = kv[i]
		}
	}
	cols := sortedKeys(vals)
	q := "INSERT INTO " + Quote(table) + " DEFAULT VALUES"
	args := make([]any, len(cols))
	if len(cols) > 0 {
		quoted := make([]string, len(cols))
		marks := make([]string, len(cols))
		for i, col := range cols {
			quoted[i], marks[i], args[i] = Quote(col), "?", vals[col]
		}
		q = "INSERT INTO " + Quote(table) + " (" + strings.Join(quoted, ", ") + ") VALUES (" + strings.Join(marks, ", ") + ")"
	}
	var newKey string
	err = c.inTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, q, args...)
		if err != nil {
			return err
		}
		switch {
		case len(keys) == 1 && keys[0] == RowIDColumn:
			id, err := res.LastInsertId()
			newKey = fmt.Sprint(id)
			return err
		case len(keys) > 0:
			kv := make([]any, len(keys))
			for i, k := range keys {
				kv[i] = vals[k]
			}
			newKey = EncodeKey(kv)
		}
		return nil
	})
	return newKey, err
}

// Delete removes key's row of table.
func (c *Conn) Delete(ctx context.Context, table, key string) error {
	where, args, err := c.where(ctx, table, key)
	if err != nil {
		return err
	}
	return c.inTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "DELETE FROM "+Quote(table)+where, args...)
		return err
	})
}

// Result is what a statement gave: the columns and at most the asked rows
// of a query (Truncated when there were more), or the rows a write changed.
type Result struct {
	Columns   []string
	Rows      [][]any
	Truncated bool
	Affected  int64
	Write     bool
}

// Run runs one SQL statement and keeps at most limit result rows (0 keeps
// all). On a read-only connection a write fails with ErrReadOnly; on a
// read-write one it runs in a transaction.
func (c *Conn) Run(ctx context.Context, query string, limit int) (Result, error) {
	var res Result
	run := func(q interface {
		QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	}) error {
		rows, err := q.QueryContext(ctx, query)
		if err != nil {
			return err
		}
		defer rows.Close()
		if res.Columns, err = rows.Columns(); err != nil {
			return err
		}
		for rows.Next() {
			if limit > 0 && len(res.Rows) == limit {
				res.Truncated = true
				break
			}
			vals := make([]any, len(res.Columns))
			ptrs := make([]any, len(vals))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				return err
			}
			for i := range vals {
				vals[i] = Value(vals[i])
			}
			res.Rows = append(res.Rows, vals)
		}
		return rows.Err()
	}
	if c.ReadOnly {
		err := run(c.DB)
		if err != nil && strings.Contains(err.Error(), "readonly") {
			err = fmt.Errorf("%w: %v", ErrReadOnly, err)
		}
		return res, err
	}
	err := c.inTx(ctx, func(tx *sql.Tx) error {
		if err := run(tx); err != nil {
			return err
		}
		if len(res.Columns) == 0 {
			res.Write = true
			if err := tx.QueryRowContext(ctx, "SELECT changes()").Scan(&res.Affected); err != nil {
				return err
			}
		}
		return nil
	})
	return res, err
}

// Value turns a driver value into what a record field holds: text for
// valid UTF-8 bytes, a "blob N bytes" note for other bytes, RFC 3339 text
// for a time, and the value itself otherwise.
func Value(v any) any {
	switch x := v.(type) {
	case []byte:
		if utf8.Valid(x) {
			return string(x)
		}
		return fmt.Sprintf("blob %d bytes", len(x))
	case time.Time:
		return x.Format(time.RFC3339Nano)
	}
	return v
}

func sortedKeys(m map[string]any) []string { return slices.Sorted(maps.Keys(m)) }
