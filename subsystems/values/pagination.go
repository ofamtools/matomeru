package values

import (
	"encoding/json"
	"fmt"
	"slices"
)

// DataPage is one concrete page of a paged sequence: which page it is, how
// many items a page holds at most, and the records on it. (Page is the UI
// page aggregate, hence the name.)
type DataPage struct {
	number  int
	maxSize int
	records *RecordSet // the one backing set; never copied, never serialized
}

// Number returns the 1-based page number (1 by default).
func (d DataPage) Number() int { return max(d.number, 1) }

// MaxSize returns the most items the page can hold (DefaultPageSize by
// default). The last page usually holds fewer: see ItemCount.
func (d DataPage) MaxSize() int {
	if d.maxSize <= 0 {
		return DefaultPageSize
	}
	return d.maxSize
}

// ItemCount returns how many items the page actually holds.
func (d DataPage) ItemCount() int {
	if d.records == nil {
		return 0
	}
	return d.records.Len()
}

// Records returns the RecordSet holding the page's items (nil on a request
// and on a page of instances that are not records).
func (d DataPage) Records() *RecordSet { return d.records }

// Pagination is the one universal pager: the whole paged sequence and the
// DataPage it is turned to. As a request (QuerySpec.Page) it names a page;
// on a result it also carries the total. The zero value is page 1 at the
// default size.
type Pagination struct {
	current     DataPage
	totalItems  int
	defaultSize int
}

// NewPagination names page number, maxSize items to a page (0 defaults to
// page 1 and DefaultPageSize).
func NewPagination(number, maxSize int) *Pagination {
	return &Pagination{current: DataPage{number: number, maxSize: maxSize}}
}

// DefaultSize returns the page size used when none is named.
func (p Pagination) DefaultSize() int {
	if p.defaultSize <= 0 {
		return DefaultPageSize
	}
	return p.defaultSize
}

// Page returns the current DataPage, its number and size resolved.
func (p Pagination) Page() DataPage {
	return DataPage{number: p.PageNumber(), maxSize: p.MaxSize(), records: p.current.records}
}

// PageNumber returns the current page's 1-based number.
func (p Pagination) PageNumber() int { return p.current.Number() }

// MaxSize returns the most items a page holds.
func (p Pagination) MaxSize() int {
	if p.current.maxSize <= 0 {
		return p.DefaultSize()
	}
	return p.current.maxSize
}

// ItemCount returns how many items the current page holds.
func (p Pagination) ItemCount() int { return p.current.ItemCount() }

// Records returns the RecordSet holding the current page's items.
func (p Pagination) Records() *RecordSet { return p.current.records }

// TotalItems returns how many items the whole sequence has.
func (p Pagination) TotalItems() int { return p.totalItems }

// TotalPages returns how many pages TotalItems fills (0 when there are none).
func (p Pagination) TotalPages() int {
	if p.totalItems <= 0 {
		return 0
	}
	return (p.totalItems + p.MaxSize() - 1) / p.MaxSize()
}

// HasNext reports whether a page follows the current one.
func (p Pagination) HasNext() bool { return p.PageNumber() < p.TotalPages() }

// HasPrev reports whether a page precedes the current one.
func (p Pagination) HasPrev() bool { return p.PageNumber() > 1 }

// Offset returns the 0-based index of the current page's first item.
func (p Pagination) Offset() int { return (p.PageNumber() - 1) * p.MaxSize() }

// withTotal returns the pager turned to its resolved page of total items.
func (p Pagination) withTotal(total int) Pagination {
	return Pagination{current: DataPage{number: p.PageNumber(), maxSize: p.MaxSize()}, totalItems: total, defaultSize: p.defaultSize}
}

// paginationJSON is the wire form of a Pagination (never its records).
type paginationJSON struct {
	Number     int `json:"number,omitempty"`
	MaxSize    int `json:"maxSize,omitempty"`
	TotalItems int `json:"totalItems,omitempty"`
}

// MarshalJSON writes the page number, size and total.
func (p Pagination) MarshalJSON() ([]byte, error) {
	return json.Marshal(paginationJSON{Number: p.current.number, MaxSize: p.current.maxSize, TotalItems: p.totalItems})
}

// UnmarshalJSON reads the page number, size and total.
func (p *Pagination) UnmarshalJSON(b []byte) error {
	var w paginationJSON
	if err := json.Unmarshal(b, &w); err != nil {
		return err
	}
	*p = Pagination{current: DataPage{number: w.Number, maxSize: w.MaxSize}, totalItems: w.TotalItems}
	return nil
}

// NewQueriedRecordSet constructs an unpaged RecordSet holding every row
// query selects. It keeps query and reader, so Page can still ask the
// reader for one page of the same result.
func NewQueriedRecordSet(items []Record, reader GraphReader, query QuerySpec) RecordSet {
	s := NewRecordSet(items, reader)
	s.query = &query
	return s
}

// NewPagedRecordSet constructs the page of query's result that page names,
// out of total matching rows, read through reader.
func NewPagedRecordSet(items []Record, reader GraphReader, query QuerySpec, page Pagination, total int) RecordSet {
	s := NewQueriedRecordSet(items, reader, query)
	page = page.withTotal(total)
	s.page = &page
	return s
}

// Pagination returns the pager of the page the set holds, its Records
// pointing at this set (the same rows, not a copy of them); false when the
// set is unpaged.
func (s RecordSet) Pagination() (Pagination, bool) {
	if s.page == nil {
		return Pagination{}, false
	}
	page := *s.page
	page.current.records = &s
	return page, true
}

// IsPaged reports whether the set holds one page of a larger result.
func (s RecordSet) IsPaged() bool { return s.page != nil }

// DefaultPageSize returns the page size Page uses when none is given.
func (s RecordSet) DefaultPageSize() int {
	if s.defaultPageSize <= 0 {
		return DefaultPageSize
	}
	return s.defaultPageSize
}

// PageNumber returns the 1-based page the set holds (1 when unpaged).
func (s RecordSet) PageNumber() int {
	if s.page == nil {
		return 1
	}
	return s.page.PageNumber()
}

// PageSize returns the most rows a page holds (0 when the set is unpaged).
func (s RecordSet) PageSize() int {
	if s.page == nil {
		return 0
	}
	return s.page.MaxSize()
}

// TotalItems returns how many rows the whole result has, across all pages.
func (s RecordSet) TotalItems() int {
	if s.page == nil {
		return len(s.items)
	}
	return s.page.TotalItems()
}

// TotalPages returns the number of pages (0 when empty, 1 when unpaged).
func (s RecordSet) TotalPages() int {
	if s.page == nil {
		return min(len(s.items), 1)
	}
	return s.page.TotalPages()
}

// HasNext reports whether a page follows this one.
func (s RecordSet) HasNext() bool { return s.page != nil && s.page.HasNext() }

// HasPrev reports whether a page precedes this one.
func (s RecordSet) HasPrev() bool { return s.page != nil && s.page.HasPrev() }

// Page returns page n (1-based) of the set's whole result, size rows to a
// page: the given size, else the set's own page size, else its default. It
// works on paged and unpaged sets alike and always answers a paged set. A
// set a query produced asks its reader for just that page; any other set
// is cut in memory.
func (s RecordSet) Page(n int, size ...int) (RecordSet, error) {
	if n < 1 {
		return s, fmt.Errorf("record set: page %d must be >= 1", n)
	}
	resolved := s.DefaultPageSize()
	if len(size) > 0 && size[0] > 0 {
		resolved = size[0]
	} else if s.page != nil {
		resolved = s.page.MaxSize()
	}
	if s.reader != nil && s.query != nil {
		next := *s.query
		next.Page = NewPagination(n, resolved)
		return s.reader.Query(next)
	}
	base := s.allItems
	if base == nil {
		base = s.items
	}
	start := min((n-1)*resolved, len(base))
	end := min(start+resolved, len(base))
	page := NewPagination(n, resolved).withTotal(len(base))
	return RecordSet{
		items: slices.Clone(base[start:end]), reader: s.reader, allItems: base,
		defaultPageSize: s.DefaultPageSize(), page: &page, fields: s.AllFields(),
	}, nil
}

// NextPage returns the page after this one (an error on the last page, and
// on an unpaged set, which already holds every row).
func (s RecordSet) NextPage() (RecordSet, error) {
	if !s.HasNext() {
		return s, fmt.Errorf("record set: no next page after %d", s.PageNumber())
	}
	return s.Page(s.PageNumber() + 1)
}

// PrevPage returns the page before this one (an error on page 1).
func (s RecordSet) PrevPage() (RecordSet, error) {
	if !s.HasPrev() {
		return s, fmt.Errorf("record set: no previous page before %d", s.PageNumber())
	}
	return s.Page(s.PageNumber() - 1)
}

// FirstPage returns page 1.
func (s RecordSet) FirstPage() (RecordSet, error) { return s.Page(1) }

// LastPage returns the final page (page 1 when the result is empty).
func (s RecordSet) LastPage() (RecordSet, error) {
	size := s.PageSize()
	if size <= 0 {
		size = s.DefaultPageSize()
	}
	return s.Page(max(1, (s.TotalItems()+size-1)/size))
}

// window returns rows [start, end) of the set as a plain RecordSet.
func (s RecordSet) window(start, end int) RecordSet {
	start = max(0, min(start, len(s.items)))
	end = max(start, min(end, len(s.items)))
	return NewRecordSet(s.items[start:end], s.reader)
}

// filterPage applies a view filter alongside the original query and reads its first page.
func (s RecordSet) filterPage(filter FilterSpec, size int) (RecordSet, error) {
	if s.query == nil || s.reader == nil {
		rows := s
		if s.allItems != nil {
			rows = NewRecordSet(s.allItems, s.reader)
		}
		return rows.Filter(filter).Page(1, size)
	}
	spec := *s.query
	if filter.Active() {
		if spec.Filter != nil {
			filter = filter.And(*spec.Filter)
		}
		spec.Filter = &filter
	}
	spec.Page = NewPagination(1, size)
	return s.reader.Query(spec)
}

// All reads the complete source result, independent of its current page.
func (s RecordSet) All() (RecordSet, error) {
	if s.reader != nil && s.query != nil {
		spec := *s.query
		spec.Page = nil
		return s.reader.Query(spec)
	}
	if s.allItems != nil {
		return NewRecordSet(s.allItems, s.reader).WithFields(s.AllFields()), nil
	}
	return s, nil
}

// FilterAll applies a filter to the original query before any pagination.
func (s RecordSet) FilterAll(filter FilterSpec) (RecordSet, error) {
	if s.reader != nil && s.query != nil {
		spec := *s.query
		spec.Page = nil
		if filter.Active() {
			if spec.Filter != nil {
				filter = filter.And(*spec.Filter)
			}
			spec.Filter = &filter
		}
		return s.reader.Query(spec)
	}
	all, err := s.All()
	return all.Filter(filter), err
}
