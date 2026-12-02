package data

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"
)

// OrderKey is one key of a noun's declared record ordering (Schema.Orderings),
// outermost first. Exactly one of Field or Marks names what it compares:
//
//   - Field: a record field or envelope column (id, kind, createdAt,
//     updatedAt, archiveStatus, starStatus). A text value that reads as an
//     RFC 3339 time compares as that time. With SumBy, the value is the sum
//     of Field over every record of the noun (archived ones too) that holds
//     the same SumBy value, a record without Field counting as Field's
//     declared default.
//   - Marks: 1 when the record carries any of the marks (PromptContextMarks:
//     its true bool fields, "starred", "pinned" for a workspace pin), else 0.
//     With Desc the marked records come first: the first group.
type OrderKey struct {
	Field string   `json:"field,omitempty"`
	Marks []string `json:"marks,omitempty"`
	SumBy string   `json:"sumBy,omitempty"`
	Desc  bool     `json:"desc,omitempty"`
}

// OrderingNames lists the orderings a schema declares, sorted.
func (s Schema) OrderingNames() []string {
	return slices.Sorted(maps.Keys(s.Orderings))
}

// Ordering returns the ordering named name, falling back to the schema's
// default ordering when name is blank or not declared; nil when the noun
// declares none.
func (s Schema) Ordering(name string) (string, []OrderKey) {
	if keys, ok := s.Orderings[strings.TrimSpace(name)]; ok {
		return strings.TrimSpace(name), keys
	}
	if keys, ok := s.Orderings[s.DefaultOrdering]; ok {
		return s.DefaultOrdering, keys
	}
	return "", nil
}

// OrderingSettingKey is the setting that picks the ordering of kind's
// records by name ("<kind>.sort"); a blank or unknown value gives the
// schema's defaultOrdering.
func OrderingSettingKey(kind string) string { return kind + ".sort" }

// SetOrderingChoices sets the ordering name picked per noun kind (from the
// "<kind>.sort" settings). Kinds not in choices use their defaultOrdering.
func (s *Store) SetOrderingChoices(choices map[string]string) {
	if s == nil {
		return
	}
	cp := maps.Clone(choices)
	s.orderingChoices.Store(&cp)
}

// OrderingName is the name of the ordering kind's records follow now; ""
// when the noun declares none.
func (s *Store) OrderingName(kind string) string {
	name, _ := s.ordering(kind)
	return name
}

func (s *Store) ordering(kind string) (string, []OrderKey) {
	if s == nil || s.reg == nil {
		return "", nil
	}
	schema, ok := s.reg.Get(kind)
	if !ok || len(schema.Orderings) == 0 {
		return "", nil
	}
	choice := ""
	if m := s.orderingChoices.Load(); m != nil {
		choice = (*m)[kind]
	}
	return schema.Ordering(choice)
}

// OrderRecords sorts recs (records of kind, or records shaped like them) by
// the ordering kind follows now, stably: records equal on every key keep
// their order. A noun without a declared ordering leaves recs as they are.
func (s *Store) OrderRecords(kind string, recs []Record) error {
	_, keys := s.ordering(kind)
	return s.OrderRecordsBy(kind, keys, recs)
}

// OrderRecordsBy sorts recs stably by keys.
func (s *Store) OrderRecordsBy(kind string, keys []OrderKey, recs []Record) error {
	perm, err := s.OrderPermutation(kind, keys, recs)
	if err != nil || perm == nil {
		return err
	}
	sorted := make([]Record, len(recs))
	for i, j := range perm {
		sorted[i] = recs[j]
	}
	copy(recs, sorted)
	return nil
}

// OrderPermutation returns the positions of recs in the order keys give
// (stable), for a caller that sorts something shaped by those records; nil
// when there is nothing to order.
func (s *Store) OrderPermutation(kind string, keys []OrderKey, recs []Record) ([]int, error) {
	if len(keys) == 0 || len(recs) < 2 {
		return nil, nil
	}
	columns := make([][]any, len(keys))
	marks := &orderMarks{s: s, kind: kind}
	for k, key := range keys {
		col, err := s.orderColumn(kind, key, recs, marks)
		if err != nil {
			return nil, err
		}
		columns[k] = col
	}
	idx := make([]int, len(recs))
	for i := range idx {
		idx[i] = i
	}
	slices.SortStableFunc(idx, func(a, b int) int { return compareOrderRow(keys, columns, a, b) })
	return idx, nil
}

func compareOrderRow(keys []OrderKey, columns [][]any, a, b int) int {
	for k, key := range keys {
		c := compareValues(columns[k][a], columns[k][b])
		if key.Desc {
			c = -c
		}
		if c != 0 {
			return c
		}
	}
	return 0
}

// orderMarks reads the workspace pins once per ordering, when a key needs them.
type orderMarks struct {
	s      *Store
	kind   string
	pinned map[string]bool
	read   bool
}

func (m *orderMarks) of(rec Record) (map[string]bool, error) {
	if !m.read {
		pinned, err := m.s.workspacePinnedIDs(m.kind)
		if err != nil {
			return nil, err
		}
		m.pinned, m.read = pinned, true
	}
	return PromptContextMarks(rec, m.pinned[rec.ID]), nil
}

// orderColumn is the value key gives each of recs.
func (s *Store) orderColumn(kind string, key OrderKey, recs []Record, marks *orderMarks) ([]any, error) {
	col := make([]any, len(recs))
	switch {
	case len(key.Marks) > 0:
		for i, rec := range recs {
			have, err := marks.of(rec)
			if err != nil {
				return nil, err
			}
			col[i] = 0
			if slices.ContainsFunc(key.Marks, func(m string) bool { return have[strings.ToLower(m)] }) {
				col[i] = 1
			}
		}
	case key.SumBy != "":
		return s.sumColumn(kind, key, recs)
	default:
		for i, rec := range recs {
			col[i] = orderValue(fieldValue(rec, key.Field))
		}
	}
	return col, nil
}

// sumColumn is key.Field summed over the records sharing each record's
// key.SumBy value; a record without one counts its own value.
func (s *Store) sumColumn(kind string, key OrderKey, recs []Record) ([]any, error) {
	byValue := make([]string, len(recs))
	for i, rec := range recs {
		byValue[i] = rec.Text(key.SumBy)
	}
	totals, err := s.SumFieldBy(kind, key.Field, key.SumBy, byValue)
	if err != nil {
		return nil, err
	}
	def := s.fieldDefaultNumber(kind, key.Field)
	col := make([]any, len(recs))
	for i, rec := range recs {
		col[i] = def
		if n, ok := number(fieldValue(rec, key.Field)); ok {
			col[i] = n
		}
		if t, ok := totals[byValue[i]]; ok {
			col[i] = t
		}
	}
	return col, nil
}

// CurrentOrdering is the name and keys of the ordering kind follows now.
func (s *Store) CurrentOrdering(kind string) (string, []OrderKey) { return s.ordering(kind) }

// orderValue makes a text value that reads as an RFC 3339 time compare as
// that time (stored times differ in their fraction width, so their text does
// not order them).
func orderValue(v any) any {
	if s, ok := v.(string); ok && len(s) >= len("2006-01-02T15:04:05Z") && s[4] == '-' && s[10] == 'T' {
		if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
			return t.UnixNano()
		}
	}
	return v
}

func (s *Store) fieldDefaultNumber(kind, field string) float64 {
	if s == nil || s.reg == nil {
		return 0
	}
	schema, _ := s.reg.Get(kind)
	f, _ := schema.Field(field)
	n, _ := number(f.Default)
	return n
}

// SumFieldBy returns, for each of keys, the sum of field over every record
// of kind (archived ones too) whose byField holds that key. A record without
// field counts as field's declared default. Keys no record holds are absent.
// A few keys are read through an IN list; many read the whole kind once per
// store revision (fieldTotals).
func (s *Store) SumFieldBy(kind, field, byField string, keys []string) (map[string]float64, error) {
	out := map[string]float64{}
	want := map[string]bool{}
	for _, k := range keys {
		want[k] = true
	}
	delete(want, "")
	sel, ok := s.sumQuery(kind, field, byField)
	if !ok || len(want) == 0 {
		return out, nil
	}
	def := s.fieldDefaultNumber(kind, field)
	var all map[string]float64
	var err error
	if len(want) > sqlInBatchSize {
		all, err = s.fieldTotals(sel+" GROUP BY 1", def)
	} else {
		list := slices.Sorted(maps.Keys(want))
		args := []any{def}
		for _, k := range list {
			args = append(args, k)
		}
		all, err = s.readTotals(sel+fmt.Sprintf(" AND json_extract(fields, '$.%s') IN (%s) GROUP BY 1", byField, placeholders(len(list))), args...)
	}
	for k := range want {
		if t, found := all[k]; found {
			out[k] = t
		}
	}
	return out, err
}

// sumQuery is the SELECT of SumFieldBy, without its grouping. The kind is
// written into the text (a plain identifier, as the fields are) so a
// partial index on byField for that kind (idx_records_context_canonkey)
// serves it.
func (s *Store) sumQuery(kind, field, byField string) (string, bool) {
	if s == nil || s.db == nil || !safeJSONField(kind) || !safeJSONField(field) || !safeJSONField(byField) {
		return "", false
	}
	return fmt.Sprintf("SELECT json_extract(fields, '$.%s'), SUM(COALESCE(json_extract(fields, '$.%s'), ?)) FROM records WHERE kind = '%s'", byField, field, kind), true
}

// readTotals runs a totals query: (value, sum) rows.
func (s *Store) readTotals(query string, args ...any) (map[string]float64, error) {
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	sums := map[string]float64{}
	for rows.Next() {
		var k any
		var total float64
		if err := rows.Scan(&k, &total); err != nil {
			return nil, err
		}
		sums[Text(k)] = total
	}
	return sums, rows.Err()
}

// totalsMemo keeps the last whole-kind totals query SumFieldBy ran and its
// rows, for the store revision it ran at.
type totalsMemo struct {
	mu    sync.Mutex
	query string
	rev   int64
	sums  map[string]float64
}

// fieldTotals runs a whole-kind totals query, reusing the last answer while
// no change set has been written since.
func (s *Store) fieldTotals(query string, def float64) (map[string]float64, error) {
	rev, err := s.LatestChangeSetNumber()
	if err != nil {
		return nil, err
	}
	s.totals.mu.Lock()
	defer s.totals.mu.Unlock()
	if s.totals.query == query && s.totals.rev == rev && s.totals.sums != nil {
		return s.totals.sums, nil
	}
	sums, err := s.readTotals(query, def)
	if err != nil {
		return nil, err
	}
	s.totals.query, s.totals.rev, s.totals.sums = query, rev, sums
	return sums, nil
}
