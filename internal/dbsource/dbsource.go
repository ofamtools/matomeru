// Package dbsource serves the SQLite files a person opens as records: the
// database noun is mtm's own record of a file (path, readOnly, openedAt);
// its tables, their columns and a window of each table's rows are served
// live from the file as db.table, db.column and db.row records, and db.row
// edits are written back to the file through a data.RecordWriter, so the
// record page, `mtm db.row edit`, MCP data.patch and undo all change the
// file the one way served config records change their files.
package dbsource

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/internal/sqlitedb"
)

// The nouns this package serves or keeps.
const (
	KindDatabase = "database"
	KindTable    = "db.table"
	KindColumn   = "db.column"
	KindRow      = "db.row"
	KindQuery    = "db.query"
)

// Record source names (the recordSource of the served noun files).
const (
	SourceTables  = "database.tables"
	SourceColumns = "database.columns"
	SourceRows    = "database.rows"
)

// ProbeTables is the field probe that counts a SQLite file's tables.
const ProbeTables = "sqlite.tables"

// Fields of a db.row that are not columns of the table (dbTable is also
// the db.column field naming its table).
const (
	FieldTable     = "dbTable"
	FieldDatabase  = "database"
	FieldTableName = "tableName"
	FieldRowKey    = "rowKey"
	FieldColumns   = "columns"
	// collisionPrefix starts the field of a column whose name is one of
	// the row's own fields (a column called "tableName" is the field col_tableName).
	collisionPrefix = "col_"
)

var rowMeta = map[string]bool{FieldTable: true, FieldDatabase: true, FieldTableName: true, FieldRowKey: true, FieldColumns: true}

// Default setting values.
const (
	DefaultPageSize  = 50
	DefaultQueryRows = 500
)

// Settings are the database.* settings the source follows.
type Settings struct {
	PageSize    int  // database.pageSize: rows each table serves
	QueryRows   int  // database.queryRows: rows a query keeps
	OwnReadOnly bool // database.openOwnReadOnly: mtm's own file is read-only
}

func (s Settings) pageSize() int {
	if s.PageSize <= 0 {
		return DefaultPageSize
	}
	return s.PageSize
}

func (s Settings) queryRows() int {
	if s.QueryRows <= 0 {
		return DefaultQueryRows
	}
	return s.QueryRows
}

// Source serves the files of the store's database records.
type Source struct {
	Store    *data.Store
	Settings func() Settings

	mu      sync.Mutex
	revAt   int64    // change set the cached paths were read at
	revPath []string // database paths at revAt
}

func (s *Source) settings() Settings {
	if s.Settings == nil {
		return Settings{OwnReadOnly: true}
	}
	return s.Settings()
}

// Databases lists the unarchived database records.
func (s *Source) Databases() ([]data.Record, error) {
	res, err := s.Store.Query(data.Query{Kind: KindDatabase})
	return res.Items, err
}

// ExpandPath resolves ~ and makes path absolute and clean.
func ExpandPath(path string) string {
	path = strings.TrimSpace(path)
	if path == "~" || strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			path = filepath.Join(home, strings.TrimPrefix(path, "~"))
		}
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	return filepath.Clean(path)
}

// IsOwn reports whether path is the file of the store this source reads.
func (s *Source) IsOwn(path string) bool {
	own := strings.TrimPrefix(s.Store.DBPath(), "file:")
	if i := strings.IndexByte(own, '?'); i >= 0 {
		own = own[:i]
	}
	if own == "" || own == ":memory:" {
		return false
	}
	return ExpandPath(own) == ExpandPath(path)
}

// ReadOnly reports whether db's file is written: its readOnly field, or
// mtm's own file while database.openOwnReadOnly is on.
func (s *Source) ReadOnly(db data.Record) bool {
	if v, _ := db.Value("readOnly"); v == true {
		return true
	}
	return s.settings().OwnReadOnly && s.IsOwn(db.Text("path"))
}

// readOnlyError says why a write to db was refused and how to allow it.
func (s *Source) readOnlyError(db data.Record) error {
	how := "set its readOnly field to false"
	if v, _ := db.Value("readOnly"); v != true {
		how = "it is mtm's own database: turn the setting database.openOwnReadOnly off"
	}
	return fmt.Errorf("database %s is read-only (%s): %w", db.Text("name"), how, sqlitedb.ErrReadOnly)
}

// conn opens db's file, read-only unless write is asked and db is writable.
func (s *Source) conn(db data.Record, write bool) (*sqlitedb.Conn, error) {
	return sqlitedb.Open(ExpandPath(db.Text("path")), !write || s.ReadOnly(db))
}

func refValue(kind, id string) map[string]any { return map[string]any{"kind": kind, "id": id} }

// TableID is the id of table of the database record dbID.
func TableID(dbID, table string) string { return dbID + "/" + url.PathEscape(table) }

// ChildID is the id of a column or row (by key) of a table.
func ChildID(tableID, name string) string { return tableID + "/" + url.PathEscape(name) }

// ParseID splits a db.table, db.column or db.row id into the database
// record id, the table name and the column name or row key ("" for a table).
func ParseID(id string) (dbID, table, rest string, ok bool) {
	parts := strings.SplitN(id, "/", 3)
	if len(parts) < 2 || parts[0] == "" {
		return "", "", "", false
	}
	table, err := url.PathUnescape(parts[1])
	if err != nil {
		return "", "", "", false
	}
	if len(parts) == 3 {
		if rest, err = url.PathUnescape(parts[2]); err != nil {
			return "", "", "", false
		}
	}
	return parts[0], table, rest, true
}

// Records serves kind's records from every open database.
func (s *Source) Records(ctx context.Context, kind string) ([]data.Record, error) {
	dbs, err := s.Databases()
	if err != nil {
		return nil, err
	}
	var out []data.Record
	var errs []error
	for _, db := range dbs {
		recs, err := s.recordsOf(ctx, kind, db)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", db.Text("path"), err))
		}
		out = append(out, recs...)
	}
	if len(out) == 0 && len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return out, nil // a file that went missing does not hide the others
}

func (s *Source) recordsOf(ctx context.Context, kind string, db data.Record) ([]data.Record, error) {
	c, err := s.conn(db, false)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	tables, err := c.Tables(ctx)
	if err != nil {
		return nil, err
	}
	dbRef := refValue(KindDatabase, db.ID)
	var out []data.Record
	for _, t := range tables {
		tid := TableID(db.ID, t.Name)
		tref := refValue(KindTable, tid)
		switch kind {
		case KindTable:
			out = append(out, data.Record{Kind: KindTable, ID: tid, Fields: map[string]any{
				"database": dbRef, "name": t.Name, "type": t.Type, "rowCount": t.RowCount, "offset": 0, "sql": t.SQL,
			}})
		case KindColumn:
			cols, err := c.Columns(ctx, t.Name)
			if err != nil {
				return out, err
			}
			for _, col := range cols {
				out = append(out, data.Record{Kind: KindColumn, ID: ChildID(tid, col.Name), Fields: map[string]any{
					FieldTable: tref, "database": dbRef, "name": col.Name, "type": col.Type, "notnull": col.NotNull,
					"pk": col.PK, "default": col.Default, "position": col.Position,
				}})
			}
		case KindRow:
			offset := s.tableOffset(tid)
			rows, err := c.Rows(ctx, t.Name, s.settings().pageSize(), offset)
			if err != nil {
				continue // a view over a missing table: its rows are not served
			}
			for i, row := range rows {
				key := row.Key
				idKey := key
				if key == "" {
					idKey = fmt.Sprintf("#%d", offset+i) // a view's row: shown, not addressable
				}
				out = append(out, data.Record{Kind: KindRow, ID: ChildID(tid, idKey), Fields: RowFields(tref, dbRef, t.Name, key, row)})
			}
		}
	}
	return out, nil
}

// tableOffset is the start of a table's rows window: the offset its shadow
// record holds (a local override set by an edit or db.table page).
func (s *Source) tableOffset(tableID string) int {
	rec, err := s.Store.Get(data.Record{Kind: KindTable, ID: tableID}.Ref())
	if err != nil {
		return 0
	}
	v, _ := rec.Value("offset")
	return max(intOf(v), 0)
}

// intOf is v as an int (a JSON number or a Go integer), 0 for any other.
func intOf(v any) int {
	switch x := v.(type) {
	case float64:
		return int(x)
	case int:
		return x
	case int64:
		return int(x)
	}
	return 0
}

// RowFields are a db.row's fields: its own (table, database, tableName,
// rowKey, columns) and one per column (FieldForColumn).
func RowFields(tableRef, dbRef map[string]any, table, key string, row sqlitedb.Row) map[string]any {
	cols := make([]any, 0, len(row.Columns))
	fields := map[string]any{FieldTable: tableRef, FieldDatabase: dbRef, FieldTableName: table, FieldRowKey: key}
	for _, col := range row.Columns {
		f := FieldForColumn(col)
		cols = append(cols, f)
		fields[f] = row.Values[col]
	}
	fields[FieldColumns] = cols
	return fields
}

// FieldForColumn is the row field of a column (a column named after one of
// the row's own fields is col_<name>).
func FieldForColumn(col string) string {
	if rowMeta[col] || strings.HasPrefix(col, collisionPrefix) && rowMeta[strings.TrimPrefix(col, collisionPrefix)] {
		return collisionPrefix + col
	}
	return col
}

// ColumnForField is the column of a row field, "" for the row's own fields.
func ColumnForField(field string) string {
	if rowMeta[field] {
		return ""
	}
	if rest, ok := strings.CutPrefix(field, collisionPrefix); ok && (rowMeta[rest] || strings.HasPrefix(rest, collisionPrefix)) {
		return rest
	}
	return field
}

// Revision moves when a database record changes (a store change set, which
// also covers a table's offset) or a database file is written.
func (s *Source) Revision(string) int64 {
	n, _ := s.Store.LatestChangeSetNumber()
	s.mu.Lock()
	if n != s.revAt || s.revPath == nil {
		s.revAt, s.revPath = n, []string{}
		if dbs, err := s.Databases(); err == nil {
			for _, db := range dbs {
				s.revPath = append(s.revPath, ExpandPath(db.Text("path")))
			}
		}
	}
	paths := s.revPath
	s.mu.Unlock()
	h := fnv.New64a()
	fmt.Fprint(h, n)
	for _, p := range paths {
		for _, f := range []string{p, p + "-wal"} {
			if st, err := os.Stat(f); err == nil {
				fmt.Fprint(h, "|", f, st.Size(), st.ModTime().UnixNano())
			}
		}
	}
	return int64(h.Sum64() >> 1)
}

func init() {
	data.RegisterFieldProbe(ProbeTables, func(v any) any {
		p := strings.TrimSpace(data.Text(v))
		if p == "" {
			return nil
		}
		c, err := sqlitedb.Open(ExpandPath(p), true)
		if err != nil {
			return nil
		}
		defer c.Close()
		n, err := c.TableCount(context.Background())
		if err != nil {
			return nil
		}
		return n
	})
}

// Setting names (defaults/settings/database.json).
const (
	SettingPageSize    = "database.pageSize"
	SettingQueryRows   = "database.queryRows"
	SettingOwnReadOnly = "database.openOwnReadOnly"
)

// SettingsFrom reads the database settings through the given accessors
// (a settings store's Int and Bool).
func SettingsFrom(intOf func(string, int) int, boolOf func(string, bool) bool) Settings {
	return Settings{
		PageSize:    intOf(SettingPageSize, DefaultPageSize),
		QueryRows:   intOf(SettingQueryRows, DefaultQueryRows),
		OwnReadOnly: boolOf(SettingOwnReadOnly, true),
	}
}
