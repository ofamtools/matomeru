package data

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"sync"
)

// Value tallies: how many active (unarchived) records hold each value of
// each enum property of each noun (value_tallies), kept by SQLite triggers in
// the same transaction as the record write, like the prop tallies
// (prop_tallies.go). Reading how many context items are PRs, or how many
// questions are open, is a lookup, never a scan.
//
// Which properties are tallied is data: every field a noun's schema gives a
// finite vocabulary (enum or enumFrom), listed in tallied_props. The
// triggers join that table, so a noun registered later only adds rows to it;
// the list's hash is the tallies' version, and a store whose list differs
// recounts once (rebuildValueTalliesTx). A value is the field's value as the
// record's fields hold it (a local override is not counted).

const valueTallyDDL = `
CREATE TABLE IF NOT EXISTS value_tallies (
	kind  TEXT NOT NULL,
	prop  TEXT NOT NULL,
	value TEXT NOT NULL,
	count INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (kind, prop, value)
);
CREATE TABLE IF NOT EXISTS tallied_props (
	kind TEXT NOT NULL,
	prop TEXT NOT NULL,
	PRIMARY KEY (kind, prop)
);
`

// valueTallyTriggerNames are every trigger the value tallies own.
var valueTallyTriggerNames = []string{"value_tally_records_ins", "value_tally_records_del", "value_tally_records_upd"}

// valuesOf is the (prop, v) rows of the tallied props the record row r (NEW
// or OLD) holds a non-empty value in, when r is active.
func valuesOf(r string) string {
	return fmt.Sprintf(`SELECT t.prop AS prop, CAST(json_extract(%[1]s.fields, '$."' || t.prop || '"') AS TEXT) AS v
		FROM tallied_props t WHERE t.kind = %[1]s.kind AND %[1]s.archive_status = 'active'`, r)
}

func valueTallyAdd(r string) string {
	return fmt.Sprintf(`INSERT INTO value_tallies (kind, prop, value, count)
	SELECT %[1]s.kind, x.prop, x.v, 1 FROM (%[2]s) x WHERE x.v IS NOT NULL AND x.v <> ''
	ON CONFLICT (kind, prop, value) DO UPDATE SET count = count + 1;`, r, valuesOf(r))
}

func valueTallySub(r string) string {
	return fmt.Sprintf(`UPDATE value_tallies SET count = count - 1 WHERE kind = %[1]s.kind
	AND (prop, value) IN (SELECT x.prop, x.v FROM (%[2]s) x WHERE x.v IS NOT NULL AND x.v <> '');`, r, valuesOf(r))
}

// valueTallyTriggersSQL keeps value_tallies through record writes: a create
// adds the values it holds, a delete takes them away, an update (an archive,
// a restore, a retype too) takes the old ones away and adds the new ones.
func valueTallyTriggersSQL() string {
	return fmt.Sprintf(`
CREATE TRIGGER value_tally_records_ins AFTER INSERT ON records BEGIN
%[1]s
END;
CREATE TRIGGER value_tally_records_del AFTER DELETE ON records BEGIN
%[2]s
END;
CREATE TRIGGER value_tally_records_upd AFTER UPDATE ON records BEGIN
%[3]s
%[4]s
END;`, valueTallyAdd("NEW"), valueTallySub("OLD"), valueTallySub("OLD"), valueTallyAdd("NEW"))
}

// valueTallyState is the registry revision the tallied props were last
// checked at.
type valueTallyState struct {
	mu  sync.Mutex
	rev int64
	ok  bool
}

// talliedProps lists, as "kind\x00prop", every field the registry's nouns
// give a finite vocabulary (an enum or an enumFrom source), sorted.
func (s *Store) talliedProps() []string {
	var out []string
	for _, schema := range s.reg.List() {
		for _, f := range schema.Fields {
			if (len(f.Enum) > 0 || f.EnumFrom != "") && f.Name != "" && !IsUniversalField(f.Name) {
				out = append(out, schema.Kind+"\x00"+f.Name)
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func valueTallyVersion(props []string) string {
	sum := sha256.Sum256([]byte(valueTallyTriggersSQL() + "\x01" + strings.Join(props, "\x01")))
	return hex.EncodeToString(sum[:8])
}

// ensureValueTallies brings the value tallies to the registry's tallied
// props: nothing when the registry did not move since the last check, a
// rebuild and recount (once) when the list or the triggers changed.
func (s *Store) ensureValueTallies() error {
	st := &s.values
	st.mu.Lock()
	defer st.mu.Unlock()
	rev := s.reg.Revision()
	if st.ok && st.rev == rev {
		return nil
	}
	if _, err := s.db.Exec(valueTallyDDL); err != nil {
		return fmt.Errorf("data: create value tally tables: %w", err)
	}
	props := s.talliedProps()
	var have string
	err := s.db.QueryRow("SELECT version FROM tally_versions WHERE name = 'values'").Scan(&have)
	if err != nil && err != sql.ErrNoRows {
		return fmt.Errorf("data: read value tally version: %w", err)
	}
	if have != valueTallyVersion(props) {
		s.wmu.Lock()
		err := s.inTx(func(tx *sql.Tx) error { return rebuildValueTalliesTx(tx, props) })
		s.wmu.Unlock()
		if err != nil {
			return err
		}
	}
	st.rev, st.ok = rev, true
	return nil
}

// inTx runs fn in one transaction, committed when fn succeeds.
func (s *Store) inTx(fn func(*sql.Tx) error) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// rebuildValueTalliesTx writes the tallied props, creates the triggers again
// and recounts every value from the records.
func rebuildValueTalliesTx(tx *sql.Tx, props []string) error {
	if _, err := tx.Exec(valueTallyDDL); err != nil {
		return err
	}
	for _, name := range valueTallyTriggerNames {
		if _, err := tx.Exec("DROP TRIGGER IF EXISTS " + name); err != nil {
			return err
		}
	}
	if _, err := tx.Exec("DELETE FROM tallied_props"); err != nil {
		return err
	}
	for _, p := range props {
		kind, prop, _ := strings.Cut(p, "\x00")
		if _, err := tx.Exec("INSERT INTO tallied_props (kind, prop) VALUES (?, ?)", kind, prop); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(valueTallyTriggersSQL()); err != nil {
		return fmt.Errorf("data: create value tally triggers: %w", err)
	}
	if _, err := tx.Exec("DELETE FROM value_tallies"); err != nil {
		return err
	}
	recount := `INSERT INTO value_tallies (kind, prop, value, count)
	SELECT r.kind, t.prop, CAST(json_extract(r.fields, '$."' || t.prop || '"') AS TEXT) AS v, COUNT(*)
	FROM records r JOIN tallied_props t ON t.kind = r.kind
	WHERE r.archive_status = 'active' AND v IS NOT NULL AND v <> ''
	GROUP BY r.kind, t.prop, v`
	if _, err := tx.Exec(recount); err != nil {
		return fmt.Errorf("data: count values: %w", err)
	}
	_, err := tx.Exec("INSERT INTO tally_versions (name, version) VALUES ('values', ?) ON CONFLICT (name) DO UPDATE SET version = excluded.version", valueTallyVersion(props))
	return err
}

// ValueTallies reads how many active records of kind hold each value of
// prop, from the tallies: a lookup, not a scan. A value no active record
// holds is absent; a prop the schema gives no finite vocabulary has none.
func (s *Store) ValueTallies(kind, prop string) (map[string]int, error) {
	if err := s.ensureValueTallies(); err != nil {
		return nil, err
	}
	rows, err := s.db.Query("SELECT value, count FROM value_tallies WHERE kind = ? AND prop = ? AND count > 0", kind, prop)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var v string
		var n int
		if err := rows.Scan(&v, &n); err != nil {
			return nil, err
		}
		out[v] = n
	}
	return out, rows.Err()
}

// RebuildValueTallies recounts the value tallies from the records (writers
// wait), whatever their version says.
func (s *Store) RebuildValueTallies() error {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	return s.inTx(func(tx *sql.Tx) error { return rebuildValueTalliesTx(tx, s.talliedProps()) })
}
