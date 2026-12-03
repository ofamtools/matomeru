package data

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// FieldUse is how much one prop of one noun is used: how many records hold
// a value in it, the first creation and last update among them, and the
// JSON types its values have (fields only).
type FieldUse struct {
	Count      int
	First      time.Time
	Last       time.Time
	ValueTypes []string
}

// FieldUsage is the usage of each prop, by noun and prop name.
type FieldUsage map[string]map[string]FieldUse

func (u FieldUsage) add(kind, name string, use FieldUse) {
	if u[kind] == nil {
		u[kind] = map[string]FieldUse{}
	}
	have, ok := u[kind][name]
	if !ok {
		u[kind][name] = use
		return
	}
	have.Count += use.Count
	if have.First.IsZero() || (!use.First.IsZero() && use.First.Before(have.First)) {
		have.First = use.First
	}
	if use.Last.After(have.Last) {
		have.Last = use.Last
	}
	for _, t := range use.ValueTypes {
		if !slices.Contains(have.ValueTypes, t) {
			have.ValueTypes = append(have.ValueTypes, t)
		}
	}
	u[kind][name] = have
}

// nonEmptyValue is the condition under which a json_each row j holds a
// value: not null, not an empty string, list or object. false is a value.
const nonEmptyValue = `j.type <> 'null' AND NOT (j.type = 'text' AND j.atom = '')
	AND NOT (j.type = 'array' AND json_array_length(j.value) = 0) AND NOT (j.type = 'object' AND j.value = '{}')`

// FieldUsage reads which props the stored records of kinds hold a value in
// (every kind when kinds is empty): every key of their fields and local
// overrides, declared or not, and every record column. Each part is one
// grouped query over all of kinds, so a scan costs three reads however many
// nouns there are. A kind with no records is absent.
func (s *Store) FieldUsage(kinds []string) (FieldUsage, error) {
	out := FieldUsage{}
	where, args := kindFilter("r.kind", kinds)
	if err := s.fieldKeyUsage(out, where, args); err != nil {
		return nil, err
	}
	if err := s.localKeyUsage(out, where, args); err != nil {
		return nil, err
	}
	if err := s.columnUsage(out, where, args); err != nil {
		return nil, err
	}
	return out, s.relationColumnUsage(out, kinds)
}

// kindFilter is "AND col IN (...)" for kinds, or nothing for every kind.
func kindFilter(col string, kinds []string) (string, []any) {
	if len(kinds) == 0 {
		return "", nil
	}
	args := make([]any, len(kinds))
	for i, k := range kinds {
		args[i] = k
	}
	return " AND " + col + " IN (" + placeholders(len(kinds)) + ")", args
}

func (s *Store) fieldKeyUsage(out FieldUsage, where string, args []any) error {
	rows, err := s.db.Query(`SELECT r.kind, j.key, COUNT(*), MIN(r.created_at), MAX(r.updated_at), group_concat(DISTINCT j.type)
		FROM records r, json_each(r.fields) j WHERE `+nonEmptyValue+where+` GROUP BY r.kind, j.key`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var kind, key, types string
		var n int
		var first, last int64
		if err := rows.Scan(&kind, &key, &n, &first, &last, &types); err != nil {
			return err
		}
		out.add(kind, key, FieldUse{Count: n, First: fromNano(first), Last: fromNano(last), ValueTypes: strings.Split(types, ",")})
	}
	return rows.Err()
}

// localKeyUsage counts the local overrides that hold a value in a key the
// record's own fields leave empty, so a record is counted once per key.
func (s *Store) localKeyUsage(out FieldUsage, where string, args []any) error {
	rows, err := s.db.Query(`SELECT o.kind, o.field, COUNT(*), MIN(r.created_at), MAX(r.updated_at), group_concat(DISTINCT json_type(o.value))
		FROM local_overrides o JOIN records r ON r.kind = o.kind AND r.id = o.id
		WHERE json_valid(o.value) AND json_type(o.value) <> 'null'
		AND NOT EXISTS (SELECT 1 FROM json_each(r.fields) j WHERE j.key = o.field AND `+nonEmptyValue+`)`+where+`
		GROUP BY o.kind, o.field`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var kind, key, types string
		var n int
		var first, last int64
		if err := rows.Scan(&kind, &key, &n, &first, &last, &types); err != nil {
			return err
		}
		out.add(kind, key, FieldUse{Count: n, First: fromNano(first), Last: fromNano(last), ValueTypes: strings.Split(types, ",")})
	}
	return rows.Err()
}

// columnUsage counts the record columns that live in the records table,
// one aggregate triple per column in one grouped query.
func (s *Store) columnUsage(out FieldUsage, where string, args []any) error {
	cols, parts, condArgs := columnAggregates()
	if len(cols) == 0 {
		return nil
	}
	rows, err := s.db.Query("SELECT r.kind, "+strings.Join(parts, ", ")+" FROM records r WHERE 1 = 1"+where+" GROUP BY r.kind",
		append(condArgs, args...)...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var kind string
		vals := make([]*int64, 3*len(cols))
		dest := []any{&kind}
		for i := range vals {
			dest = append(dest, &vals[i])
		}
		if err := rows.Scan(dest...); err != nil {
			return err
		}
		for i, c := range cols {
			if n := vals[3*i]; n != nil && *n > 0 {
				out.add(kind, c.Name, FieldUse{Count: int(*n), First: nanoOrZero(vals[3*i+1]), Last: nanoOrZero(vals[3*i+2])})
			}
		}
	}
	return rows.Err()
}

// columnAggregates are the record columns kept in the records table, and
// per column the count, first creation and last update of the records that
// hold a value in it, as SQL aggregates with their arguments.
func columnAggregates() ([]universalField, []string, []any) {
	var cols []universalField
	var parts []string
	var args []any
	for _, c := range universalFields() {
		if c.Relation != "" {
			continue
		}
		cond := c.Column + " IS NOT NULL"
		if c.Equals != "" {
			cond = c.Column + " = ?"
			args = append(args, c.Equals, c.Equals, c.Equals)
		}
		parts = append(parts, fmt.Sprintf("SUM(CASE WHEN %[1]s THEN 1 ELSE 0 END), MIN(CASE WHEN %[1]s THEN created_at END), MAX(CASE WHEN %[1]s THEN updated_at END)", cond))
		cols = append(cols, c)
	}
	return cols, parts, args
}

// WorkspaceRelationUsage reads only the record columns kept as relations
// from the workspace (pinned, marked), for every kind: what a relation write
// can change without touching a record.
func (s *Store) WorkspaceRelationUsage() (FieldUsage, error) {
	out := FieldUsage{}
	return out, s.relationColumnUsage(out, nil)
}

// relationColumnUsage counts the record columns kept as relations from the
// workspace (pinned, marked).
func (s *Store) relationColumnUsage(out FieldUsage, kinds []string) error {
	byRel := map[string]string{}
	var rels []any
	for _, c := range universalFields() {
		if c.Relation != "" {
			byRel[c.Relation] = c.Name
			rels = append(rels, c.Relation)
		}
	}
	if len(rels) == 0 {
		return nil
	}
	where, args := kindFilter("to_kind", kinds)
	rows, err := s.db.Query(`SELECT to_kind, kind, COUNT(*), MIN(created_at), MAX(created_at) FROM relations
		WHERE from_kind = ? AND from_id = ? AND kind IN (`+placeholders(len(rels))+`)`+where+` GROUP BY to_kind, kind`,
		append(append([]any{WorkspaceRef.Kind, WorkspaceRef.ID}, rels...), args...)...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var kind, rel string
		var n int
		var first, last int64
		if err := rows.Scan(&kind, &rel, &n, &first, &last); err != nil {
			return err
		}
		out.add(kind, byRel[rel], FieldUse{Count: n, First: fromNano(first), Last: fromNano(last)})
	}
	return rows.Err()
}

func nanoOrZero(n *int64) time.Time {
	if n == nil {
		return time.Time{}
	}
	return fromNano(*n)
}
