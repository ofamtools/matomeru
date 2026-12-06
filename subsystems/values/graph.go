package values

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"
)

// The edge kinds the implicit noun graph writes from a child record.
const (
	// EdgeSource links a record to a value object it was made from.
	EdgeSource = "source"
	// EdgeParent links a child to its immediate parent.
	EdgeParent = "parent"
	// EdgeRef links a record to a 1-to-1 ref its own noun declares.
	EdgeRef = "ref"
	// EdgeBelongsTo links a child straight to a singular ancestor it
	// inherited; its meta holds the depth it was inherited at.
	EdgeBelongsTo = "belongsTo"
)

// HierarchySpec is one noun's place in the graph, declared once on the
// child: its immediate parent kind, the 1-to-1 refs it originates, and any
// named shortcut paths. Reverse relations are derived, never declared.
type HierarchySpec struct {
	Kind   string              `json:"kind"`
	Parent string              `json:"parent,omitempty"`
	Refs   []string            `json:"refs,omitempty"`
	Paths  map[string][]string `json:"paths,omitempty"`
}

// Clone returns a copy sharing no slice or map with h.
func (h HierarchySpec) Clone() HierarchySpec {
	h.Refs = slices.Clone(h.Refs)
	if h.Paths != nil {
		paths := make(map[string][]string, len(h.Paths))
		for name, hops := range h.Paths {
			paths[name] = slices.Clone(hops)
		}
		h.Paths = paths
	}
	return h
}

// WithPath returns a copy whose shortcut name walks hops (no hops removes it).
func (h HierarchySpec) WithPath(name string, hops []string) HierarchySpec {
	next := h.Clone()
	if len(hops) == 0 {
		delete(next.Paths, name)
		return next
	}
	if next.Paths == nil {
		next.Paths = map[string][]string{}
	}
	next.Paths[name] = slices.Clone(hops)
	return next
}

// Scope is the ambient execution scope of a write: the database it runs
// against and the active record of each kind (pane, session, turn, lane,
// task, project, agent, model, prompt, or any other noun). A record created
// inside a scope is linked to the scope's record of each kind its noun
// declares as its parent or as a ref.
type Scope struct {
	db   string
	refs map[string]Ref
}

// NewScope returns an empty scope on the database db names ("" is unnamed).
func NewScope(db string) Scope { return Scope{db: db} }

// InDB returns a copy of the scope on the database db names.
func (s Scope) InDB(db string) Scope {
	s.db = db
	return s
}

// With returns a copy whose active record of kind is ref; a zero ref clears
// the kind.
func (s Scope) With(kind string, ref Ref) Scope {
	next := Scope{db: s.db, refs: make(map[string]Ref, len(s.refs)+1)}
	maps.Copy(next.refs, s.refs)
	if ref.IsZero() {
		delete(next.refs, kind)
	} else {
		next.refs[kind] = ref
	}
	return next
}

// Ref returns the scope's active record of kind.
func (s Scope) Ref(kind string) (Ref, bool) {
	ref, ok := s.refs[kind]
	return ref, ok
}

// DB returns the key of the scope's database ("" when it names none).
func (s Scope) DB() string { return s.db }

// Empty reports whether the scope names no database and no record.
func (s Scope) Empty() bool { return s.db == "" && len(s.refs) == 0 }

// All returns every active record by kind.
func (s Scope) All() map[string]Ref { return maps.Clone(s.refs) }

// Kinds returns, sorted, every kind the scope has an active record of.
func (s Scope) Kinds() []string { return slices.Sorted(maps.Keys(s.refs)) }

// LineageItem is one outgoing reference a record tracks and how far up it
// came from: depth 0 is a reference the record set itself (its parent, a
// declared ref, a Ref-typed field), 1 one its immediate parent set, 2 its
// grandparent, and so on.
type LineageItem struct {
	ref   Ref
	depth int
}

// NewLineageItem returns ref tracked at depth (never below 0).
func NewLineageItem(ref Ref, depth int) LineageItem {
	return LineageItem{ref: ref, depth: max(depth, 0)}
}

// Ref returns the tracked reference.
func (i LineageItem) Ref() Ref { return i.ref }

// Kind returns the kind of the tracked reference.
func (i LineageItem) Kind() string { return i.ref.Kind }

// Depth returns how many generations up the reference was set.
func (i LineageItem) Depth() int { return i.depth }

// Deeper returns the item one generation further away: what it is to a
// child of the record that tracks it.
func (i LineageItem) Deeper() LineageItem { return LineageItem{ref: i.ref, depth: i.depth + 1} }

// LineageReader is a GraphReader that also knows the outgoing edges a
// stored record holds; Record.TrackedLineage asks it for them.
type LineageReader interface {
	// Outgoing returns the end of every relation that starts at ref, with
	// the depth it was stamped at.
	Outgoing(ref Ref) ([]LineageItem, error)
}

// WithLineage returns a copy that also tracks refs as its own outgoing
// references (depth 0): how a noun that lives only in memory carries them.
func (r Record) WithLineage(refs ...Ref) Record {
	items := make([]LineageItem, len(refs))
	for i, ref := range refs {
		items[i] = NewLineageItem(ref, 0)
	}
	return r.WithTrackedLineage(items...)
}

// WithTrackedLineage returns a copy that also tracks items, each at its own
// depth: how an in-memory noun carries what MergeLineage gave it.
func (r Record) WithTrackedLineage(items ...LineageItem) Record {
	next := r
	next.lineage = append(slices.Clone(r.lineage), items...)
	return next
}

// TrackedLineage returns, flat, every outgoing reference the record
// directly tracks, each once at its closest depth: the ones it carries
// (WithLineage), its own Ref-typed fields in field-name order (depth 0),
// and the ends of its outgoing relations (its parent and declared refs at
// depth 0, the ancestors stamped on it at theirs). It never holds a
// reference that points at the record from elsewhere, and never the record
// itself.
func (r Record) TrackedLineage() []LineageItem {
	items := slices.Clone(r.lineage)
	for _, name := range slices.Sorted(maps.Keys(r.raw)) {
		if ref, ok := r.raw[name].(Ref); ok {
			items = append(items, NewLineageItem(ref, 0))
		}
	}
	if edges, ok := r.reader.(LineageReader); ok {
		outgoing, _ := edges.Outgoing(r.ref)
		items = append(items, outgoing...)
	}
	at := map[Ref]int{}
	out := make([]LineageItem, 0, len(items))
	for _, item := range items {
		if item.ref.IsZero() || item.ref == r.ref {
			continue
		}
		if i, seen := at[item.ref]; seen {
			out[i].depth = min(out[i].depth, item.depth)
			continue
		}
		at[item.ref] = len(out)
		out = append(out, item)
	}
	return out
}

// Lineage returns the references of TrackedLineage: a flat, deduplicated
// slice of every outgoing Ref the record directly tracks, never an
// incoming one.
func (r Record) Lineage() []Ref {
	items := r.TrackedLineage()
	out := make([]Ref, len(items))
	for i, item := range items {
		out[i] = item.ref
	}
	return out
}

// MergeLineage composes the lineage of a new record of childKind by one
// rule, closest depth wins. direct are the references the child sets itself
// (depth 0); each inherited slice is the TrackedLineage of one value object
// the child is made from, and every item in it moves one generation deeper
// on its way down. Per kind, only the references at the smallest depth
// count: exactly one of them wins (a direct model beats the parent's, the
// parent's beats the grandparent's), and several distinct ones at that same
// depth are a true tie, so the kind is left out rather than guessed.
// childKind itself is never inherited. The result is sorted by kind.
func MergeLineage(childKind string, direct []Ref, inherited ...[]LineageItem) []LineageItem {
	closest := map[string][]LineageItem{}
	consider := func(item LineageItem) {
		if item.ref.IsZero() || item.ref.Kind == childKind {
			return
		}
		closest[item.ref.Kind] = closerLineage(closest[item.ref.Kind], item)
	}
	for _, ref := range direct {
		consider(NewLineageItem(ref, 0))
	}
	for _, source := range inherited {
		for _, item := range source {
			consider(item.Deeper())
		}
	}
	var out []LineageItem
	for _, kind := range slices.Sorted(maps.Keys(closest)) {
		if len(closest[kind]) == 1 {
			out = append(out, closest[kind][0])
		}
	}
	return out
}

// closerLineage keeps, of held (the distinct references of one kind at
// their smallest depth so far) and item, the ones at the smaller depth.
func closerLineage(held []LineageItem, item LineageItem) []LineageItem {
	if len(held) == 0 || item.depth < held[0].depth {
		return []LineageItem{item}
	}
	if item.depth > held[0].depth {
		return held
	}
	if slices.ContainsFunc(held, func(h LineageItem) bool { return h.ref == item.ref }) {
		return held
	}
	return append(held, item)
}

// Singular returns the one record of kind directly linked to r: a singular
// parent, ref or inherited ancestor, one hop away. It answers false when
// there is none and when there are several (it never picks one of many; ask
// Related for the set). A shortcut path the record's noun names kind is
// walked instead of the direct hop.
func (r Record) Singular(kind string) (Record, bool) {
	hops := []string{kind}
	if path := r.schema.Paths[kind]; len(path) > 0 {
		hops = path
	}
	set := r.Related(hops...)
	if set.Len() != 1 {
		return Record{}, false
	}
	return set.First()
}

// QueryResult is the provenance aggregate of one query: the rows together
// with everything that produced them: the database, the exact spec, the
// store revision, and when and how long it ran.
type QueryResult struct {
	dbKey      string
	query      QuerySpec
	records    RecordSet
	rev        int64
	duration   time.Duration
	executedAt time.Time
	reader     GraphReader
}

// ExecuteQuery runs spec through reader and returns its result with the
// provenance of the run; dbKey names the database reader reads.
func ExecuteQuery(reader GraphReader, dbKey string, spec QuerySpec) (QueryResult, error) {
	if reader == nil {
		return QueryResult{}, errors.New("query result: no reader to run the query")
	}
	started := time.Now()
	set, err := reader.Query(spec)
	if err != nil {
		return QueryResult{}, err
	}
	return QueryResult{
		dbKey: dbKey, query: spec, records: set, rev: reader.Rev(),
		duration: time.Since(started), executedAt: started, reader: reader,
	}, nil
}

// DB returns the key of the database the query ran against.
func (q QueryResult) DB() string { return q.dbKey }

// Query returns the exact spec that ran.
func (q QueryResult) Query() QuerySpec { return q.query }

// Records returns the rows as a live RecordSet.
func (q QueryResult) Records() RecordSet { return q.records }

// Rev returns the store revision read right after the query ran.
func (q QueryResult) Rev() int64 { return q.rev }

// Duration returns how long the query took.
func (q QueryResult) Duration() time.Duration { return q.duration }

// ExecutedAt returns when the query started.
func (q QueryResult) ExecutedAt() time.Time { return q.executedAt }

// Pagination returns the pager of the page the result holds; false when the
// query was unpaged.
func (q QueryResult) Pagination() (Pagination, bool) { return q.records.Pagination() }

// IsPaged reports whether the result holds one page of a larger result.
func (q QueryResult) IsPaged() bool { return q.records.IsPaged() }

// Items returns the rows.
func (q QueryResult) Items() []Record { return q.records.Items() }

// Len returns how many rows the result holds.
func (q QueryResult) Len() int { return q.records.Len() }

// Empty reports whether the result holds no row.
func (q QueryResult) Empty() bool { return q.records.Empty() }

// First returns the first row.
func (q QueryResult) First() (Record, bool) { return q.records.First() }

// Page runs the same query for page n (1-based), size rows to a page: the
// given size, else the result's own page size, else the default.
func (q QueryResult) Page(n int, size ...int) (QueryResult, error) {
	if n < 1 {
		return q, fmt.Errorf("query result: page %d must be >= 1", n)
	}
	resolved := q.records.PageSize()
	if len(size) > 0 && size[0] > 0 {
		resolved = size[0]
	}
	next := q.query
	next.Page = NewPagination(n, resolved)
	return ExecuteQuery(q.reader, q.dbKey, next)
}

// NextPage runs the query for the page after this one (an error on the last
// page and on an unpaged result, which already holds every row).
func (q QueryResult) NextPage() (QueryResult, error) {
	if !q.records.HasNext() {
		return q, fmt.Errorf("query result: no next page after %d", q.records.PageNumber())
	}
	return q.Page(q.records.PageNumber() + 1)
}

// PrevPage runs the query for the page before this one (an error on page 1).
func (q QueryResult) PrevPage() (QueryResult, error) {
	if !q.records.HasPrev() {
		return q, fmt.Errorf("query result: no previous page before %d", q.records.PageNumber())
	}
	return q.Page(q.records.PageNumber() - 1)
}

// Requery runs the same spec again on the same database.
func (q QueryResult) Requery() (QueryResult, error) {
	return ExecuteQuery(q.reader, q.dbKey, q.query)
}
