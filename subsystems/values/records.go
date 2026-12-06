package values

import (
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
)

// Map is a convenience alias for untyped field maps.
type Map = map[string]any

// Args carries named parameters to verbs and capabilities.
type Args map[string]any

// String returns key as string or fallback when absent.
func (a Args) String(key, fallback string) string {
	if a == nil {
		return fallback
	}
	if s, ok := a[key].(string); ok {
		return s
	}
	return fallback
}

// Int returns key as int or fallback when absent.
func (a Args) Int(key string, fallback int) int {
	if a == nil {
		return fallback
	}
	switch v := a[key].(type) {
	case int:
		return v
	case float64:
		return int(v)
	}
	return fallback
}

// Bool returns key as bool or fallback when absent.
func (a Args) Bool(key string, fallback bool) bool {
	if a == nil {
		return fallback
	}
	if b, ok := a[key].(bool); ok {
		return b
	}
	return fallback
}

// Strings returns key as []string.
func (a Args) Strings(key string) []string {
	if a == nil {
		return nil
	}
	switch v := a[key].(type) {
	case []string:
		return slices.Clone(v)
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// Ref returns key as Ref when present (accepting Ref, Record, or "kind:id" string).
func (a Args) Ref(key string) (Ref, bool) {
	if a == nil {
		return Ref{}, false
	}
	switch v := a[key].(type) {
	case Ref:
		return v, !v.IsZero()
	case Record:
		return v.Ref(), !v.Ref().IsZero()
	case string:
		return ParseRef(v)
	}
	return Ref{}, false
}

// Ref uniquely identifies one domain record ("kind:id").
type Ref struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

// String formats Ref as "kind:id".
func (r Ref) String() string {
	if r.Kind == "" && r.ID == "" {
		return ""
	}
	return r.Kind + ":" + r.ID
}

// IsZero reports whether Ref is empty.
func (r Ref) IsZero() bool { return r.Kind == "" && r.ID == "" }

// ParseRef parses "kind:id" into Ref.
func ParseRef(s string) (Ref, bool) {
	kind, id, ok := strings.Cut(strings.TrimSpace(s), ":")
	if !ok || kind == "" || id == "" {
		return Ref{}, false
	}
	return Ref{Kind: kind, ID: id}, true
}

// FieldKind classifies a Field's value type.
type FieldKind string

const (
	FieldText   FieldKind = "text"
	FieldChoice FieldKind = "choice"
	FieldBool   FieldKind = "bool"
	FieldRef    FieldKind = "ref"
	FieldNumber FieldKind = "number"
	FieldTime   FieldKind = "time"
	FieldList   FieldKind = "list"
)

// ChoiceOption is one valid option for a choice/enum field.
type ChoiceOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
	Tone  string `json:"tone,omitempty"`
	Count int    `json:"count,omitempty"`
}

// Field unifies schema metadata and record value (no Prop vs PropValue split).
type Field struct {
	Name    string         `json:"name"`
	Label   string         `json:"label"`
	Kind    FieldKind      `json:"kind"`
	Value   any            `json:"value,omitempty"`
	Tone    string         `json:"tone,omitempty"`
	Choices []ChoiceOption `json:"choices,omitempty"`
	RefKind string         `json:"refKind,omitempty"`
}

// IsZero reports whether the field value is empty.
func (f Field) IsZero() bool {
	if f.Value == nil {
		return true
	}
	switch v := f.Value.(type) {
	case string:
		return v == ""
	case bool:
		return !v
	case []string:
		return len(v) == 0
	case []any:
		return len(v) == 0
	}
	return false
}

// IsChoice reports whether the field has finite choice options.
func (f Field) IsChoice() bool { return f.Kind == FieldChoice || len(f.Choices) > 0 }

// PossibleValues returns all declared choices for this field.
func (f Field) PossibleValues() []ChoiceOption { return slices.Clone(f.Choices) }

// DisplayText returns a human-readable string for the field value.
func (f Field) DisplayText() string {
	if f.Value == nil {
		return ""
	}
	switch v := f.Value.(type) {
	case string:
		return v
	case Ref:
		return v.String()
	case []string:
		return strings.Join(v, ", ")
	default:
		return fmt.Sprint(v)
	}
}

// AsBool extracts a boolean value when present.
func (f Field) AsBool() (bool, bool) {
	b, ok := f.Value.(bool)
	return b, ok
}

// AsRef extracts a Ref value when present.
func (f Field) AsRef() (Ref, bool) {
	switch v := f.Value.(type) {
	case Ref:
		return v, !v.IsZero()
	case string:
		return ParseRef(v)
	}
	return Ref{}, false
}

// Schema describes one noun kind's complete field & display contract (zero omitted fields).
type Schema struct {
	Kind           string   `json:"kind"`
	Title          string   `json:"title"`
	Plural         string   `json:"plural"`
	Icon           string   `json:"icon,omitempty"`
	SummaryField   string   `json:"summaryField,omitempty"`
	DefaultColumns []string `json:"defaultColumns,omitempty"`
	Fields         []Field  `json:"fields"`
}

// FieldDef returns the schema definition for name.
func (s Schema) FieldDef(name string) (Field, bool) {
	for _, f := range s.Fields {
		if f.Name == name {
			return f, true
		}
	}
	return Field{}, false
}

// QuerySpec describes a record query across the records subsystem.
type QuerySpec struct {
	Kind   string   `json:"kind,omitempty"`
	Query  string   `json:"query,omitempty"`
	Where  Map      `json:"where,omitempty"`
	SortBy string   `json:"sortBy,omitempty"`
	Desc   bool     `json:"desc,omitempty"`
	Limit  int      `json:"limit,omitempty"`
	Hops   []string `json:"hops,omitempty"`
	// Page asks for one page of the result, cut where the records are
	// stored. Nil means unpaged: every matching row. &Pagination{} is page 1
	// at the default size.
	Page *Pagination `json:"page,omitempty"`
}

// Pagination is the one universal page descriptor: a request names a page
// with Number and Size; a result carries the same page with TotalItems
// filled in.
type Pagination struct {
	Number     int `json:"number,omitempty"`     // 1-based; <= 0 defaults to 1
	Size       int `json:"size,omitempty"`       // <= 0 defaults to DefaultPageSize
	TotalItems int `json:"totalItems,omitempty"` // matching items across all pages (set on results)
}

// EffectiveNumber returns the 1-based page number (1 by default, and for nil).
func (p *Pagination) EffectiveNumber() int {
	if p == nil || p.Number <= 0 {
		return 1
	}
	return p.Number
}

// EffectiveSize returns the page size (DefaultPageSize by default, and for nil).
func (p *Pagination) EffectiveSize() int {
	if p == nil || p.Size <= 0 {
		return DefaultPageSize
	}
	return p.Size
}

// Offset returns the 0-based index of the page's first item.
func (p *Pagination) Offset() int { return (p.EffectiveNumber() - 1) * p.EffectiveSize() }

// TotalPages returns how many pages TotalItems fills (0 when there are none).
func (p *Pagination) TotalPages() int {
	if p == nil || p.TotalItems <= 0 {
		return 0
	}
	size := p.EffectiveSize()
	return (p.TotalItems + size - 1) / size
}

// HasNext reports whether a page follows this one.
func (p *Pagination) HasNext() bool { return p.EffectiveNumber() < p.TotalPages() }

// HasPrev reports whether a page precedes this one.
func (p *Pagination) HasPrev() bool { return p.EffectiveNumber() > 1 }

// at returns the same pagination turned to page number.
func (p Pagination) at(number int) Pagination {
	p.Number, p.Size = max(number, 1), p.EffectiveSize()
	return p
}

// Next returns the following page (this one when it is the last).
func (p Pagination) Next() Pagination {
	if !p.HasNext() {
		return p.at(p.EffectiveNumber())
	}
	return p.at(p.EffectiveNumber() + 1)
}

// Prev returns the preceding page (page 1 when this is it).
func (p Pagination) Prev() Pagination { return p.at(p.EffectiveNumber() - 1) }

// First returns page 1.
func (p Pagination) First() Pagination { return p.at(1) }

// Last returns the final page (page 1 when there are no items).
func (p Pagination) Last() Pagination { return p.at(p.TotalPages()) }

// GraphReader is the private read-only handle carried by Record & RecordSet.
type GraphReader interface {
	Load(ref Ref) (Record, error)
	Query(spec QuerySpec) (RecordSet, error)
	Related(from Ref, targetKind string) ([]Record, error)
	Schema(kind string) (Schema, bool)
	Rev() int64
}

// RecordWriter is the private mutation handle carried by Record so rec.Set/Relate/Archive work directly.
type RecordWriter interface {
	Patch(ref Ref, fields Map) (SaveResult, error)
	Relate(kind string, from, to Ref) (SaveResult, error)
	Unrelate(kind string, from, to Ref) (SaveResult, error)
	Archive(ref Ref) (SaveResult, error)
	Restore(ref Ref) (SaveResult, error)
}

// SaveResult is returned by Record mutations with the updated aggregate and store revision.
type SaveResult struct {
	record        Record
	rev           int64
	changedFields []string
}

// NewSaveResult constructs a SaveResult value object.
func NewSaveResult(rec Record, rev int64, changed []string) SaveResult {
	return SaveResult{record: rec, rev: rev, changedFields: slices.Clone(changed)}
}

func (sr SaveResult) Record() Record          { return sr.record }
func (sr SaveResult) Rev() int64              { return sr.rev }
func (sr SaveResult) ChangedFields() []string { return slices.Clone(sr.changedFields) }

// Record is the central aggregate of the records subsystem (single noun instance).
type Record struct {
	ref      Ref
	schema   Schema
	raw      Map
	ancestry map[string]Ref
	reader   GraphReader
	writer   RecordWriter
}

// NewRecord constructs an encapsulated Record aggregate.
func NewRecord(ref Ref, schema Schema, raw Map, reader GraphReader, writer RecordWriter) Record {
	copied := make(Map, len(raw))
	maps.Copy(copied, raw)
	return Record{
		ref:    ref,
		schema: schema,
		raw:    copied,
		reader: reader,
		writer: writer,
	}
}

// WithAncestry returns a copy carrying hop ancestry from Related().
func (r Record) WithAncestry(kind string, ancestor Ref) Record {
	next := r
	next.ancestry = make(map[string]Ref, len(r.ancestry)+1)
	maps.Copy(next.ancestry, r.ancestry)
	next.ancestry[kind] = ancestor
	return next
}

// InheritAncestry copies all recorded hop ancestors from prior onto r.
func (r Record) InheritAncestry(prior Record) Record {
	if len(prior.ancestry) == 0 {
		return r
	}
	next := r
	next.ancestry = make(map[string]Ref, len(r.ancestry)+len(prior.ancestry))
	maps.Copy(next.ancestry, prior.ancestry)
	maps.Copy(next.ancestry, r.ancestry)
	return next
}

func (r Record) Ref() Ref       { return r.ref }
func (r Record) Kind() string   { return r.ref.Kind }
func (r Record) Schema() Schema { return r.schema }

// Raw returns a cloned map of every stored property on this record (Law 1).
func (r Record) Raw() Map {
	out := make(Map, len(r.raw))
	maps.Copy(out, r.raw)
	return out
}

// Title returns the human display title of the record.
func (r Record) Title() string {
	for _, key := range []string{"title", r.schema.SummaryField, "name", "slug"} {
		if key == "" {
			continue
		}
		if s, ok := r.raw[key].(string); ok && strings.TrimSpace(s) != "" {
			return s
		}
	}
	return r.ref.String()
}

// Field returns one populated Field (combining schema metadata and live value).
func (r Record) Field(name string) Field {
	def, ok := r.schema.FieldDef(name)
	if !ok {
		def = Field{Name: name, Label: name, Kind: FieldText}
	}
	def.Value = r.raw[name]
	return def
}

// Fields returns EVERY property on this record — zero omitted (Law 1).
func (r Record) Fields() []Field {
	seen := make(map[string]bool, len(r.schema.Fields)+len(r.raw))
	out := make([]Field, 0, len(r.schema.Fields)+len(r.raw))
	for _, def := range r.schema.Fields {
		def.Value = r.raw[def.Name]
		out = append(out, def)
		seen[def.Name] = true
	}
	extra := make([]string, 0)
	for k := range r.raw {
		if !seen[k] {
			extra = append(extra, k)
		}
	}
	sort.Strings(extra)
	for _, k := range extra {
		out = append(out, Field{Name: k, Label: k, Kind: inferFieldKind(r.raw[k]), Value: r.raw[k]})
	}
	return out
}

func inferFieldKind(v any) FieldKind {
	switch v.(type) {
	case bool:
		return FieldBool
	case int, int64, float64:
		return FieldNumber
	case Ref:
		return FieldRef
	case []string, []any:
		return FieldList
	default:
		return FieldText
	}
}

// FlagFields returns workspace status/flag properties present on the record.
func (r Record) FlagFields() []Field {
	names := []string{"starStatus", "pinStatus", "markStatus", "archiveStatus", "snoozedUntil"}
	out := make([]Field, 0, len(names))
	for _, name := range names {
		if _, ok := r.raw[name]; ok {
			out = append(out, r.Field(name))
		}
	}
	return out
}

// Ancestor returns the originating Ref recorded during Related() hops.
func (r Record) Ancestor(kind string) (Ref, bool) {
	ref, ok := r.ancestry[kind]
	return ref, ok
}

// Related traverses one or more relation hops (e.g. pane.Related("decision", "answer")).
func (r Record) Related(hops ...string) RecordSet {
	return NewRecordSet([]Record{r}, r.reader).Related(hops...)
}

// DefaultRoute returns the default Route for this record.
func (r Record) DefaultRoute() Route {
	view := "show"
	if r.ref.Kind == "pane" {
		view = "screen"
	} else if r.ref.Kind == "ui.page" {
		view = "page"
	} else if r.ref.Kind == "noun" {
		// A noun opens the paged index of the records of the kind it names.
		return Route{View: "index", SetSpec: &QuerySpec{Kind: r.NamedKind()}}
	}
	ref := r.ref
	return Route{View: view, Ref: &ref}
}

// NamedKind returns the noun kind this record names: its "kind" property,
// else its own id (a noun record noun:task names "task").
func (r Record) NamedKind() string {
	if s, ok := r.raw["kind"].(string); ok && s != "" {
		return s
	}
	return r.ref.ID
}

// Route returns an explicit Route targeting this record.
func (r Record) Route(view string) Route {
	ref := r.ref
	return Route{View: view, Ref: &ref}
}

// Set updates one field through the record's writer handle.
func (r Record) Set(field string, value any) (SaveResult, error) {
	return r.Patch(Map{field: value})
}

// Patch updates multiple fields through the record's writer handle.
func (r Record) Patch(fields Map) (SaveResult, error) {
	if r.writer == nil {
		return SaveResult{}, fmt.Errorf("record %s is read-only (no writer attached)", r.ref)
	}
	return r.writer.Patch(r.ref, fields)
}

// Relate links this record to another record.
func (r Record) Relate(kind string, to Ref) (SaveResult, error) {
	if r.writer == nil {
		return SaveResult{}, fmt.Errorf("record %s is read-only (no writer attached)", r.ref)
	}
	return r.writer.Relate(kind, r.ref, to)
}

// Unrelate removes a relation from this record to another.
func (r Record) Unrelate(kind string, to Ref) (SaveResult, error) {
	if r.writer == nil {
		return SaveResult{}, fmt.Errorf("record %s is read-only (no writer attached)", r.ref)
	}
	return r.writer.Unrelate(kind, r.ref, to)
}

// Archive archives this record.
func (r Record) Archive() (SaveResult, error) {
	if r.writer == nil {
		return SaveResult{}, fmt.Errorf("record %s is read-only (no writer attached)", r.ref)
	}
	return r.writer.Archive(r.ref)
}

// Restore restores an archived record.
func (r Record) Restore() (SaveResult, error) {
	if r.writer == nil {
		return SaveResult{}, fmt.Errorf("record %s is read-only (no writer attached)", r.ref)
	}
	return r.writer.Restore(r.ref)
}

// NounKind implements Capable for Record.
func (r Record) NounKind() string { return r.ref.Kind }

// LocalMode implements Capable for Record.
func (r Record) LocalMode() string { return "" }

// Capabilities returns live Noun.method actions valid for this Record.
func (r Record) Capabilities() []Capability {
	kind := r.ref.Kind
	caps := []Capability{
		{
			Name:  kind + ".archive",
			Hint:  "archive " + kind,
			Owner: r.ref,
			Apply: func(rs RunState, _ Args) RunState {
				sr, err := r.Archive()
				if err != nil {
					return rs.Fail(err)
				}
				return rs.WithValue("record", sr.Record()).WithScreen(rs.Screen().AtRev(sr.Rev()))
			},
		},
		{
			Name:  "record.set",
			Hint:  "set field",
			Owner: r.ref,
			Apply: func(rs RunState, a Args) RunState {
				sr, err := r.Set(a.String("field", ""), a["value"])
				if err != nil {
					return rs.Fail(err)
				}
				return rs.WithValue("record", sr.Record()).WithScreen(rs.Screen().AtRev(sr.Rev()))
			},
		},
		{
			Name:  "record.archive",
			Hint:  "archive record",
			Owner: r.ref,
			Apply: func(rs RunState, _ Args) RunState {
				sr, err := r.Archive()
				if err != nil {
					return rs.Fail(err)
				}
				return rs.WithValue("record", sr.Record()).WithScreen(rs.Screen().AtRev(sr.Rev()))
			},
		},
		{
			Name:  "record.star",
			Hint:  "toggle star",
			Owner: r.ref,
			Apply: func(rs RunState, _ Args) RunState {
				next := "starred"
				if r.Field("starStatus").DisplayText() == "starred" {
					next = "unstarred"
				}
				sr, err := r.Set("starStatus", next)
				if err != nil {
					return rs.Fail(err)
				}
				return rs.WithValue("record", sr.Record()).WithScreen(rs.Screen().AtRev(sr.Rev()))
			},
		},
	}
	return caps
}

// Group pairs one label with a flat RecordSet.
type Group struct {
	Label string
	Items RecordSet
}

// NewGroup creates a Group value object.
func NewGroup(label string, items RecordSet) Group { return Group{Label: label, Items: items} }

// Rename returns a copy with a new label.
func (g Group) Rename(label string) Group { g.Label = label; return g }

// RecordSet is a flat 1-D collection of Records supporting multi-hop traversal and pure transforms.
type RecordSet struct {
	items  []Record
	reader GraphReader

	// Pagination state (see pagination.go). page is nil on an unpaged set;
	// query is the spec that produced the set, so any page of it can be
	// asked of reader; allItems is the whole collection of a set that was
	// paged in memory.
	page            *Pagination
	defaultPageSize int
	query           *QuerySpec
	allItems        []Record
}

// NewRecordSet constructs an unpaged in-memory RecordSet value object.
func NewRecordSet(items []Record, reader GraphReader) RecordSet {
	return RecordSet{items: slices.Clone(items), reader: reader, defaultPageSize: DefaultPageSize}
}

func (s RecordSet) Len() int        { return len(s.items) }
func (s RecordSet) Empty() bool     { return len(s.items) == 0 }
func (s RecordSet) Items() []Record { return slices.Clone(s.items) }

// At returns the Record at index i when in bounds.
func (s RecordSet) At(i int) (Record, bool) {
	if i < 0 || i >= len(s.items) {
		return Record{}, false
	}
	return s.items[i], true
}

// First returns the first Record in the set.
func (s RecordSet) First() (Record, bool) { return s.At(0) }

// Related traverses one or more relation hops across the entire set, preserving hop ancestry.
func (s RecordSet) Related(hops ...string) RecordSet {
	if s.reader == nil || len(hops) == 0 {
		return NewRecordSet(nil, s.reader)
	}
	cur := s.items
	for _, hop := range hops {
		seen := map[Ref]bool{}
		var next []Record
		for _, item := range cur {
			linked, err := s.reader.Related(item.Ref(), hop)
			if err != nil {
				continue
			}
			for _, rec := range linked {
				if seen[rec.Ref()] {
					continue
				}
				seen[rec.Ref()] = true
				rec = rec.InheritAncestry(item).WithAncestry(item.Kind(), item.Ref())
				next = append(next, rec)
			}
		}
		cur = next
	}
	return NewRecordSet(cur, s.reader)
}

// Filter returns records matching f.
func (s RecordSet) Filter(f Filter) RecordSet {
	q := strings.ToLower(strings.TrimSpace(f.Query))
	if q == "" {
		return s
	}
	out := make([]Record, 0, len(s.items))
	for _, rec := range s.items {
		if recordMatchesFilter(rec, q, f.Field) {
			out = append(out, rec)
		}
	}
	return NewRecordSet(out, s.reader)
}

func recordMatchesFilter(rec Record, lowerQuery, field string) bool {
	if field != "" {
		return strings.Contains(strings.ToLower(rec.Field(field).DisplayText()), lowerQuery)
	}
	if strings.Contains(strings.ToLower(rec.Title()), lowerQuery) {
		return true
	}
	if strings.Contains(strings.ToLower(rec.Ref().String()), lowerQuery) {
		return true
	}
	for _, f := range rec.Fields() {
		if strings.Contains(strings.ToLower(f.DisplayText()), lowerQuery) {
			return true
		}
	}
	return false
}

// Where filters records where field equals value (by DisplayText).
func (s RecordSet) Where(field string, value any) RecordSet {
	want := fmt.Sprint(value)
	out := make([]Record, 0, len(s.items))
	for _, rec := range s.items {
		if rec.Field(field).DisplayText() == want {
			out = append(out, rec)
		}
	}
	return NewRecordSet(out, s.reader)
}

// SortBy returns a new RecordSet sorted by field.
func (s RecordSet) SortBy(field string, desc bool) RecordSet {
	out := slices.Clone(s.items)
	sort.SliceStable(out, func(i, j int) bool {
		a := strings.ToLower(out[i].Field(field).DisplayText())
		b := strings.ToLower(out[j].Field(field).DisplayText())
		if desc {
			return a > b
		}
		return a < b
	})
	return NewRecordSet(out, s.reader)
}

// Limit caps the set to at most n items.
func (s RecordSet) Limit(n int) RecordSet {
	if n <= 0 || n >= len(s.items) {
		return s
	}
	return NewRecordSet(s.items[:n], s.reader)
}

// AllFields returns the union of every Field definition across the set.
func (s RecordSet) AllFields() []Field {
	seen := map[string]bool{}
	var out []Field
	for _, rec := range s.items {
		for _, f := range rec.Fields() {
			if seen[f.Name] {
				continue
			}
			seen[f.Name] = true
			f.Value = nil
			out = append(out, f)
		}
	}
	return out
}

// PossibleValues returns schema choices + observed values with counts for field.
func (s RecordSet) PossibleValues(field string) []ChoiceOption {
	counts := map[string]int{}
	labels := map[string]string{}
	tones := map[string]string{}
	var order []string
	add := func(val, label, tone string) {
		if _, ok := labels[val]; !ok {
			order = append(order, val)
			labels[val] = label
			tones[val] = tone
		}
	}
	for _, rec := range s.items {
		f := rec.Field(field)
		for _, ch := range f.Choices {
			add(ch.Value, ch.Label, ch.Tone)
		}
		val := f.DisplayText()
		if val != "" {
			add(val, val, f.Tone)
			counts[val]++
		}
	}
	out := make([]ChoiceOption, 0, len(order))
	for _, val := range order {
		out = append(out, ChoiceOption{Value: val, Label: labels[val], Tone: tones[val], Count: counts[val]})
	}
	return out
}

// GroupBy partitions the set into labeled Groups by field value.
func (s RecordSet) GroupBy(field string) []Group {
	buckets := map[string][]Record{}
	var order []string
	for _, rec := range s.items {
		label := rec.Field(field).DisplayText()
		if label == "" {
			label = "(none)"
		}
		if _, ok := buckets[label]; !ok {
			order = append(order, label)
		}
		buckets[label] = append(buckets[label], rec)
	}
	out := make([]Group, 0, len(order))
	for _, label := range order {
		out = append(out, NewGroup(label, NewRecordSet(buckets[label], s.reader)))
	}
	return out
}
