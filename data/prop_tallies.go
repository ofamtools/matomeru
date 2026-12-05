package data

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"strings"
	"sync"
	"time"

	"ofam.dev/ochazuke/core"
)

// Usage tallies: how many records hold a value in each prop of each noun
// (prop_tallies) and how often each action ran and wrote change sets
// (action_tallies), kept as counters the store updates in the same
// transaction as the write, by SQLite triggers on records, local_overrides,
// relations and change_sets. Every writer of the file keeps them, any
// process or version, and reading usage is a lookup, never a scan.
//
// A prop is held by a record when its fields hold a non-empty value in it,
// when a local override holds one its fields leave empty, when a record
// column holds a value (universal_fields.json), or when a workspace relation
// marks it (pinned, marked). first_at is the earliest creation among the
// records that ever held it, last_at the latest update of one that holds
// it; types collects the JSON types its values had.
//
// The triggers are generated from universal_fields.json; their text's hash is
// the tallies' version, so a store whose triggers differ (a new install, a
// changed column list) rebuilds them and recounts once (RebuildTallies).

const tallyDDL = `
CREATE TABLE IF NOT EXISTS prop_tallies (
	kind     TEXT NOT NULL,
	prop     TEXT NOT NULL,
	count    INTEGER NOT NULL DEFAULT 0,
	first_at INTEGER,
	last_at  INTEGER,
	types    TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (kind, prop)
);
CREATE TABLE IF NOT EXISTS action_tallies (
	action      TEXT PRIMARY KEY,
	runs        INTEGER NOT NULL DEFAULT 0,
	last_run    INTEGER,
	change_sets INTEGER NOT NULL DEFAULT 0,
	last_change INTEGER
);
CREATE TABLE IF NOT EXISTS tally_versions (
	name    TEXT PRIMARY KEY,
	version TEXT NOT NULL
);
`

// tallyTriggerNames are every trigger the tallies own, dropped before a
// rebuild creates them again.
var tallyTriggerNames = []string{
	"prop_tally_records_ins", "prop_tally_records_upd", "prop_tally_records_del",
	"prop_tally_overrides_ins", "prop_tally_overrides_upd", "prop_tally_overrides_del",
	"prop_tally_relations_ins", "prop_tally_relations_upd", "prop_tally_relations_del",
	"action_tally_change_sets_ins",
}

const nonEmptyJ2 = `j2.type <> 'null' AND NOT (j2.type = 'text' AND j2.atom = '')
	AND NOT (j2.type = 'array' AND json_array_length(j2.value) = 0) AND NOT (j2.type = 'object' AND j2.value = '{}')`

// sqlQuote quotes s as an SQL string literal.
func sqlQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// heldSQL is the props the record row r (NEW or OLD) holds, as (prop, t):
// its non-empty fields, the local overrides its fields leave empty, and the
// record columns that hold a value.
func heldSQL(r string) string {
	var b strings.Builder
	fmt.Fprintf(&b, `SELECT j.key AS prop, j.type AS t FROM json_each(%[1]s.fields) j WHERE %[2]s
	UNION ALL SELECT o.field, json_type(o.value) FROM local_overrides o
		WHERE o.kind = %[1]s.kind AND o.id = %[1]s.id AND json_valid(o.value) AND json_type(o.value) <> 'null'
		AND NOT EXISTS (SELECT 1 FROM json_each(%[1]s.fields) j2 WHERE j2.key = o.field AND %[3]s)`,
		r, nonEmptyValue, nonEmptyJ2)
	for _, c := range universalFields() {
		if c.Relation != "" {
			continue
		}
		cond := fmt.Sprintf("%s.%s IS NOT NULL", r, c.Column)
		if c.Equals != "" {
			cond = fmt.Sprintf("%s.%s = %s", r, c.Column, sqlQuote(c.Equals))
		}
		fmt.Fprintf(&b, "\n\tUNION ALL SELECT %s, '' WHERE %s", sqlQuote(c.Name), cond)
	}
	return b.String()
}

// tallyUpsert adds inc to the tallies of the rows sel yields as
// (kind, prop, first_at, last_at, t).
func tallyUpsert(sel string, inc int) string {
	return fmt.Sprintf(`INSERT INTO prop_tallies (kind, prop, count, first_at, last_at, types)
	SELECT k, p, %[2]d, f, l, t FROM (%[1]s) WHERE 1
	ON CONFLICT (kind, prop) DO UPDATE SET count = count + %[2]d,
		first_at = MIN(COALESCE(first_at, excluded.first_at), excluded.first_at),
		last_at = MAX(COALESCE(last_at, excluded.last_at), excluded.last_at),
		types = CASE WHEN excluded.types = '' OR instr(',' || types || ',', ',' || excluded.types || ',') > 0 THEN types
			WHEN types = '' THEN excluded.types ELSE types || ',' || excluded.types END;`, sel, inc)
}

func tallyDecrement(kind, props string) string {
	return fmt.Sprintf("UPDATE prop_tallies SET count = count - 1 WHERE kind = %s AND prop IN (%s);", kind, props)
}

// recordTallyTriggers keep prop_tallies through record writes: a create
// adds what the record holds, a delete takes it away, an update (a retype
// too) moves what changed and stamps what it still holds.
func recordTallyTriggers() string {
	newHeld, oldHeld := heldSQL("NEW"), heldSQL("OLD")
	ins := tallyUpsert(fmt.Sprintf("SELECT NEW.kind AS k, h.prop AS p, NEW.created_at AS f, NEW.updated_at AS l, h.t AS t FROM (%s) h", newHeld), 1)
	del := tallyDecrement("OLD.kind", "SELECT prop FROM ("+oldHeld+")")
	gone := tallyDecrement("OLD.kind", fmt.Sprintf("SELECT prop FROM (%s) WHERE NOT (OLD.kind = NEW.kind AND prop IN (SELECT prop FROM (%s)))", oldHeld, newHeld))
	came := tallyUpsert(fmt.Sprintf("SELECT NEW.kind AS k, h.prop AS p, NEW.created_at AS f, NEW.updated_at AS l, h.t AS t FROM (%s) h WHERE NOT (OLD.kind = NEW.kind AND h.prop IN (SELECT prop FROM (%s)))", newHeld, oldHeld), 1)
	kept := tallyUpsert(fmt.Sprintf("SELECT NEW.kind AS k, h.prop AS p, NEW.created_at AS f, NEW.updated_at AS l, h.t AS t FROM (%s) h WHERE OLD.kind = NEW.kind AND h.prop IN (SELECT prop FROM (%s))", newHeld, oldHeld), 0)
	return fmt.Sprintf(`
CREATE TRIGGER prop_tally_records_ins AFTER INSERT ON records BEGIN
%s
END;
CREATE TRIGGER prop_tally_records_del AFTER DELETE ON records BEGIN
%s
END;
CREATE TRIGGER prop_tally_records_upd AFTER UPDATE ON records BEGIN
%s
%s
%s
END;`, ins, del, gone, came, kept)
}

// overrideTallyTriggers keep prop_tallies through local override writes: an
// override holds its prop for its record when the record exists and its
// fields leave the prop empty.
func overrideTallyTriggers() string {
	shadows := func(o string) string {
		return fmt.Sprintf(`EXISTS (SELECT 1 FROM records r WHERE r.kind = %[1]s.kind AND r.id = %[1]s.id
		AND NOT EXISTS (SELECT 1 FROM json_each(r.fields) j2 WHERE j2.key = %[1]s.field AND %[2]s))
		AND json_valid(%[1]s.value) AND json_type(%[1]s.value) <> 'null'`, o, nonEmptyJ2)
	}
	add := tallyUpsert(`SELECT NEW.kind AS k, NEW.field AS p, r.created_at AS f, r.updated_at AS l, json_type(NEW.value) AS t
		FROM records r WHERE r.kind = NEW.kind AND r.id = NEW.id AND `+shadows("NEW"), 1)
	sub := fmt.Sprintf("UPDATE prop_tallies SET count = count - 1 WHERE kind = OLD.kind AND prop = OLD.field AND %s;", shadows("OLD"))
	return fmt.Sprintf(`
CREATE TRIGGER prop_tally_overrides_ins AFTER INSERT ON local_overrides BEGIN
%[1]s
END;
CREATE TRIGGER prop_tally_overrides_del AFTER DELETE ON local_overrides BEGIN
%[2]s
END;
CREATE TRIGGER prop_tally_overrides_upd AFTER UPDATE ON local_overrides BEGIN
%[2]s
%[1]s
END;`, add, sub)
}

// relationTallyTriggers keep the record columns kept as workspace relations
// (pinned, marked).
func relationTallyTriggers() string {
	var cases []string
	for _, c := range universalFields() {
		if c.Relation != "" {
			cases = append(cases, fmt.Sprintf("WHEN %s THEN %s", sqlQuote(c.Relation), sqlQuote(c.Name)))
		}
	}
	if len(cases) == 0 {
		return ""
	}
	name := func(r string) string { return fmt.Sprintf("CASE %s.kind %s END", r, strings.Join(cases, " ")) }
	from := func(r string) string {
		return fmt.Sprintf("%[1]s.from_kind = %[2]s AND %[1]s.from_id = %[3]s AND %[4]s IS NOT NULL",
			r, sqlQuote(WorkspaceRef.Kind), sqlQuote(WorkspaceRef.ID), name(r))
	}
	add := tallyUpsert(fmt.Sprintf("SELECT NEW.to_kind AS k, %s AS p, NEW.created_at AS f, NEW.created_at AS l, '' AS t WHERE %s", name("NEW"), from("NEW")), 1)
	sub := fmt.Sprintf("UPDATE prop_tallies SET count = count - 1 WHERE kind = OLD.to_kind AND prop = %s AND %s;", name("OLD"), from("OLD"))
	return fmt.Sprintf(`
CREATE TRIGGER prop_tally_relations_ins AFTER INSERT ON relations BEGIN
%[1]s
END;
CREATE TRIGGER prop_tally_relations_del AFTER DELETE ON relations BEGIN
%[2]s
END;
CREATE TRIGGER prop_tally_relations_upd AFTER UPDATE ON relations BEGIN
%[2]s
%[1]s
END;`, add, sub)
}

const actionTallyTrigger = `
CREATE TRIGGER action_tally_change_sets_ins AFTER INSERT ON change_sets BEGIN
INSERT INTO action_tallies (action, change_sets, last_change) VALUES (NEW.action, 1, NEW.created_at)
	ON CONFLICT (action) DO UPDATE SET change_sets = change_sets + 1, last_change = MAX(COALESCE(last_change, 0), excluded.last_change);
END;`

// tallyTriggersSQL is every tally trigger, as one script.
func tallyTriggersSQL() string {
	return recordTallyTriggers() + overrideTallyTriggers() + relationTallyTriggers() + actionTallyTrigger
}

// tallyVersion names the triggers' text: a store holding another version
// rebuilds its tallies.
func tallyVersion() string {
	sum := sha256.Sum256([]byte(tallyTriggersSQL()))
	return hex.EncodeToString(sum[:8])
}

// ensureIndexesAndTallies creates the query indexes, one index per
// reference field name (ensureRefIndexes) and the tallies (ensureTallies)
// of a store being opened.
func (s *Store) ensureIndexesAndTallies() error {
	if err := ensureQueryIndexes(s.db); err != nil {
		return err
	}
	if err := s.ensureRefIndexes(); err != nil {
		return err
	}
	if err := s.ensureTallies(); err != nil {
		return err
	}
	return s.ensureValueTallies()
}

// refIndexedFields are the reference field names with an index of their own
// (ensureRefIndexes): a Query by such a parent field prefers it.
var refIndexedFields sync.Map

func refFieldIndexed(field string) bool {
	_, ok := refIndexedFields.Load(field)
	return ok
}

// ensureRefIndexes creates one (kind, <field>.id) index per reference field
// name the registry's nouns declare, so the records pointing at a record
// (a Show page's reference sections, a parent query) are a seek, not a scan
// of the kind: a context item's occurrences, a schedule's occurrences.
func (s *Store) ensureRefIndexes() error {
	for _, schema := range s.reg.List() {
		for _, f := range schema.Fields {
			if f.Type != core.ParamRef || !plainField(f.Name) || indexedParentFields[f.Name] {
				continue
			}
			stmt := fmt.Sprintf("CREATE INDEX IF NOT EXISTS idx_records_kind_ref_%[1]s ON records (kind, json_extract(fields, '$.%[1]s.id'))", f.Name)
			if _, err := s.db.Exec(stmt); err != nil {
				return fmt.Errorf("data: index ref %s: %w", f.Name, err)
			}
			refIndexedFields.Store(f.Name, true)
		}
	}
	return nil
}

// ensureTallies creates the tally tables and, when the store's triggers
// are not the current ones, rebuilds them and recounts (once per version).
func (s *Store) ensureTallies() error {
	if _, err := s.db.Exec(tallyDDL); err != nil {
		return fmt.Errorf("data: create tally tables: %w", err)
	}
	var have string
	err := s.db.QueryRow("SELECT version FROM tally_versions WHERE name = 'props'").Scan(&have)
	if err == nil && have == tallyVersion() {
		return nil
	}
	if err != nil && err != sql.ErrNoRows {
		return fmt.Errorf("data: read tally version: %w", err)
	}
	_, err = s.RebuildTallies()
	return err
}

// TallyRebuild reports a rebuild: the prop and action rows it counted.
type TallyRebuild struct {
	Props   int    `json:"props"`
	Actions int    `json:"actions"`
	Version string `json:"version"`
}

// RebuildTallies drops and creates the tally triggers and recounts every
// prop tally, every value tally (value_tallies.go) and the change-set counts
// of every action from the records, overrides, relations and change sets, in
// one transaction (writers wait).
// Action run counts are kept: the action log owns them (SeedActionRuns).
func (s *Store) RebuildTallies() (TallyRebuild, error) {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return TallyRebuild{}, err
	}
	defer tx.Rollback() //nolint:errcheck
	rep, err := rebuildTalliesTx(tx)
	if err != nil {
		return TallyRebuild{}, err
	}
	if err := rebuildValueTalliesTx(tx, s.talliedProps()); err != nil {
		return TallyRebuild{}, err
	}
	return rep, tx.Commit()
}

func rebuildTalliesTx(tx *sql.Tx) (TallyRebuild, error) {
	for _, name := range tallyTriggerNames {
		if _, err := tx.Exec("DROP TRIGGER IF EXISTS " + name); err != nil {
			return TallyRebuild{}, err
		}
	}
	if _, err := tx.Exec(tallyTriggersSQL()); err != nil {
		return TallyRebuild{}, fmt.Errorf("data: create tally triggers: %w", err)
	}
	rep := TallyRebuild{Version: tallyVersion()}
	var err error
	if rep.Props, err = recountPropTallies(tx); err != nil {
		return TallyRebuild{}, err
	}
	if rep.Actions, err = recountActionChangeSets(tx); err != nil {
		return TallyRebuild{}, err
	}
	if _, err := tx.Exec("INSERT INTO tally_versions (name, version) VALUES ('props', ?) ON CONFLICT (name) DO UPDATE SET version = excluded.version", rep.Version); err != nil {
		return TallyRebuild{}, err
	}
	return rep, nil
}

// recountPropTallies sets every prop tally to a recount of the store.
func recountPropTallies(tx *sql.Tx) (int, error) {
	usage, err := scanFieldUsage(tx, nil)
	if err != nil {
		return 0, fmt.Errorf("data: count prop usage: %w", err)
	}
	if _, err := tx.Exec("DELETE FROM prop_tallies"); err != nil {
		return 0, err
	}
	n := 0
	for kind, props := range usage {
		for prop, use := range props {
			if _, err := tx.Exec("INSERT INTO prop_tallies (kind, prop, count, first_at, last_at, types) VALUES (?, ?, ?, ?, ?, ?)",
				kind, prop, use.Count, nanoOrNil(use.First), nanoOrNil(use.Last), strings.Join(use.ValueTypes, ",")); err != nil {
				return 0, err
			}
			n++
		}
	}
	return n, nil
}

// recountActionChangeSets sets every action's change-set tally to a count
// of the change sets; runs are kept.
func recountActionChangeSets(tx *sql.Tx) (int, error) {
	if _, err := tx.Exec("UPDATE action_tallies SET change_sets = 0, last_change = NULL"); err != nil {
		return 0, err
	}
	res, err := tx.Exec(`INSERT INTO action_tallies (action, change_sets, last_change)
		SELECT action, COUNT(*), MAX(created_at) FROM change_sets WHERE 1 GROUP BY action
		ON CONFLICT (action) DO UPDATE SET change_sets = excluded.change_sets, last_change = excluded.last_change`)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}

func nanoOrNil(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.UnixNano()
}

// FieldUsage reads which props the stored records of kinds hold a value in
// (every kind when kinds is empty), from the tallies: a lookup, not a scan.
// A kind with no record holding any prop is absent.
func (s *Store) FieldUsage(kinds []string) (FieldUsage, error) {
	where, args := kindFilter("kind", kinds)
	rows, err := s.db.Query("SELECT kind, prop, count, COALESCE(first_at, 0), COALESCE(last_at, 0), types FROM prop_tallies WHERE count > 0"+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := FieldUsage{}
	for rows.Next() {
		var kind, prop, types string
		var n int
		var first, last int64
		if err := rows.Scan(&kind, &prop, &n, &first, &last, &types); err != nil {
			return nil, err
		}
		use := FieldUse{Count: n, First: fromNanoOrZero(first), Last: fromNanoOrZero(last)}
		if types != "" {
			use.ValueTypes = strings.Split(types, ",")
		}
		out.add(kind, prop, use)
	}
	return out, rows.Err()
}

func fromNanoOrZero(n int64) time.Time {
	if n == 0 {
		return time.Time{}
	}
	return fromNano(n)
}

// WorkspaceRelationUsage reads only the record columns kept as relations
// from the workspace (pinned, marked), for every kind.
func (s *Store) WorkspaceRelationUsage() (FieldUsage, error) {
	all, err := s.FieldUsage(nil)
	if err != nil {
		return nil, err
	}
	out := FieldUsage{}
	for kind, props := range all {
		for name, use := range props {
			if IsWorkspaceStatusField(name) {
				out.add(kind, name, use)
			}
		}
	}
	return out, nil
}

// ActionTally is how often one action ran (the app's dispatch, TallyActionRun)
// and how many change sets name it.
type ActionTally struct {
	Runs       int
	LastRun    time.Time
	ChangeSets int
	LastChange time.Time
}

// ActionTallies reads every action's tally.
func (s *Store) ActionTallies() (map[string]ActionTally, error) {
	rows, err := s.db.Query("SELECT action, runs, COALESCE(last_run, 0), change_sets, COALESCE(last_change, 0) FROM action_tallies")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]ActionTally{}
	for rows.Next() {
		var action string
		var t ActionTally
		var lastRun, lastChange int64
		if err := rows.Scan(&action, &t.Runs, &lastRun, &t.ChangeSets, &lastChange); err != nil {
			return nil, err
		}
		t.LastRun, t.LastChange = fromNanoOrZero(lastRun), fromNanoOrZero(lastChange)
		out[action] = t
	}
	return out, rows.Err()
}

// TallyActionRun counts one run of action at at. It writes no change set.
func (s *Store) TallyActionRun(action string, at time.Time) error {
	if s == nil || s.db == nil || action == "" {
		return nil
	}
	_, err := s.db.Exec(`INSERT INTO action_tallies (action, runs, last_run) VALUES (?, 1, ?)
		ON CONFLICT (action) DO UPDATE SET runs = runs + 1, last_run = MAX(COALESCE(last_run, 0), excluded.last_run)`, action, at.UnixNano())
	return err
}

// SeedActionRuns gives the action tallies the runs of a log written before
// they were kept, once per store: it reports whether it seeded.
func (s *Store) SeedActionRuns(runs map[string]ActionTally) (bool, error) {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback() //nolint:errcheck
	var have int
	if err := tx.QueryRow("SELECT COUNT(*) FROM tally_versions WHERE name = 'actionRuns'").Scan(&have); err != nil || have > 0 {
		return false, err
	}
	for action, t := range runs {
		if _, err := tx.Exec(`INSERT INTO action_tallies (action, runs, last_run) VALUES (?, ?, ?)
			ON CONFLICT (action) DO UPDATE SET runs = runs + excluded.runs, last_run = MAX(COALESCE(last_run, 0), excluded.last_run)`,
			action, t.Runs, nanoOrNil(t.LastRun)); err != nil {
			return false, err
		}
	}
	if _, err := tx.Exec("INSERT INTO tally_versions (name, version) VALUES ('actionRuns', '1')"); err != nil {
		return false, err
	}
	return true, tx.Commit()
}
