package dbsource

import (
	"context"
	"fmt"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/internal/sqlitedb"
)

// RowWriter writes db.row records back to their table: a patched field is
// an UPDATE of its column, a record the file does not hold is an INSERT,
// and every column unset (Store.Delete) is a DELETE, each in a transaction.
// Undo writes the old values back the same way, so a deleted row returns
// at its key. A read-only database refuses every write.
type RowWriter struct{ Source *Source }

// row finds the database record, table and key of a db.row id.
func (w RowWriter) row(id string) (data.Record, string, string, bool, error) {
	dbID, table, key, ok := ParseID(id)
	if !ok {
		return data.Record{}, "", "", false, nil
	}
	db, err := w.Source.Store.Get(data.Record{Kind: KindDatabase, ID: dbID}.Ref())
	if err != nil {
		return data.Record{}, "", "", false, nil
	}
	return *db, table, key, true, nil
}

// Current reads the row from the file: its columns are both what the
// source serves and what the writer's layer (the file) holds.
func (w RowWriter) Current(kind, id string) (map[string]any, map[string]any, bool, error) {
	db, table, key, ok, err := w.row(id)
	if err != nil || !ok || key == "" {
		return nil, nil, false, err
	}
	c, err := w.Source.conn(db, false)
	if err != nil {
		return nil, nil, false, err
	}
	defer c.Close()
	row, found, err := c.Get(context.Background(), table, key)
	if err != nil || !found {
		return nil, nil, false, err
	}
	fields := map[string]any{}
	for _, col := range row.Columns {
		fields[FieldForColumn(col)] = row.Values[col]
	}
	return fields, fields, true, nil
}

// Write updates, inserts or deletes the row. A new record (an id that names
// no row, as the store gives a created record) takes its table from the
// dbTable field it was created with.
func (w RowWriter) Write(kind, id string, set map[string]any, unset []string) error {
	db, table, key, ok, err := w.row(id)
	if err != nil {
		return err
	}
	if !ok {
		ref, isRef := data.AsRef(set[FieldTable])
		if !isRef {
			return fmt.Errorf("db.row %s: a new row needs its table (the table field)", id)
		}
		var dbID string
		if dbID, table, _, ok = ParseID(ref.ID); !ok {
			return fmt.Errorf("db.row %s: %s is not a table", id, data.RefText(ref))
		}
		rec, err := w.Source.Store.Get(data.Record{Kind: KindDatabase, ID: dbID}.Ref())
		if err != nil {
			return err
		}
		db, key = *rec, ""
	}
	if w.Source.ReadOnly(db) {
		return w.Source.readOnlyError(db)
	}
	cols := map[string]any{}
	for f, v := range set {
		if col := ColumnForField(f); col != "" {
			cols[col] = v
		}
	}
	var nulls []string
	for _, f := range unset {
		if col := ColumnForField(f); col != "" {
			nulls = append(nulls, col)
		}
	}
	c, err := w.Source.conn(db, true)
	if err != nil {
		return err
	}
	defer c.Close()
	ctx := context.Background()
	if key == "" || len(set) > 0 && !rowExists(ctx, c, table, key) {
		_, err := c.Insert(ctx, table, key, cols)
		return err
	}
	row, found, err := c.Get(ctx, table, key)
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("db.row %s: %s has no row %s", id, table, key)
	}
	if len(cols) == 0 && len(nulls) >= len(row.Columns) {
		return c.Delete(ctx, table, key)
	}
	return c.Update(ctx, table, key, cols, nulls)
}

func rowExists(ctx context.Context, c *sqlitedb.Conn, table, key string) bool {
	_, found, err := c.Get(ctx, table, key)
	return err == nil && found
}

// ArchiveField is empty: archiving a row only hides it in mtm; deleting it
// from the file is Store.Delete.
func (RowWriter) ArchiveField(string) string { return "" }
