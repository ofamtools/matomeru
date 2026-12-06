package values

import (
	"fmt"
	"slices"
)

// NewQueriedRecordSet constructs an unpaged RecordSet holding every row
// query selects. It keeps query and reader, so Page can still ask the
// reader for one page of the same result.
func NewQueriedRecordSet(items []Record, reader GraphReader, query QuerySpec) RecordSet {
	s := NewRecordSet(items, reader)
	s.query = &query
	return s
}

// NewPagedRecordSet constructs the page of query's result that page names
// (its TotalItems being the whole result's count), read through reader.
func NewPagedRecordSet(items []Record, reader GraphReader, query QuerySpec, page Pagination) RecordSet {
	s := NewQueriedRecordSet(items, reader, query)
	page = page.at(page.EffectiveNumber())
	s.page = &page
	return s
}

// Pagination returns the page the set holds; false when it is unpaged.
func (s RecordSet) Pagination() (Pagination, bool) {
	if s.page == nil {
		return Pagination{}, false
	}
	return *s.page, true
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
func (s RecordSet) PageNumber() int { return s.page.EffectiveNumber() }

// PageSize returns the rows to a page (0 when the set is unpaged).
func (s RecordSet) PageSize() int {
	if s.page == nil {
		return 0
	}
	return s.page.EffectiveSize()
}

// TotalItems returns how many rows the whole result has, across all pages.
func (s RecordSet) TotalItems() int {
	if s.page == nil {
		return len(s.items)
	}
	return s.page.TotalItems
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
		resolved = s.page.EffectiveSize()
	}
	if s.reader != nil && s.query != nil {
		next := *s.query
		next.Page = &Pagination{Number: n, Size: resolved}
		return s.reader.Query(next)
	}
	base := s.allItems
	if base == nil {
		base = s.items
	}
	start := min((n-1)*resolved, len(base))
	end := min(start+resolved, len(base))
	return RecordSet{
		items: slices.Clone(base[start:end]), reader: s.reader, allItems: base,
		defaultPageSize: s.DefaultPageSize(),
		page:            &Pagination{Number: n, Size: resolved, TotalItems: len(base)},
	}, nil
}

// NextPage returns the page after this one (an error on the last page, and
// on an unpaged set, which already holds every row).
func (s RecordSet) NextPage() (RecordSet, error) {
	if !s.HasNext() {
		return s, fmt.Errorf("record set: no next page after %d", s.PageNumber())
	}
	return s.Page(s.page.Next().Number)
}

// PrevPage returns the page before this one (an error on page 1).
func (s RecordSet) PrevPage() (RecordSet, error) {
	if !s.HasPrev() {
		return s, fmt.Errorf("record set: no previous page before %d", s.PageNumber())
	}
	return s.Page(s.page.Prev().Number)
}

// FirstPage returns page 1.
func (s RecordSet) FirstPage() (RecordSet, error) { return s.Page(1) }

// LastPage returns the final page (page 1 when the result is empty).
func (s RecordSet) LastPage() (RecordSet, error) {
	page := Pagination{Size: s.DefaultPageSize(), TotalItems: s.TotalItems()}
	if s.page != nil {
		page = *s.page
	}
	return s.Page(page.Last().Number)
}

// window returns rows [start, end) of the set as a plain RecordSet.
func (s RecordSet) window(start, end int) RecordSet {
	start = max(0, min(start, len(s.items)))
	end = max(start, min(end, len(s.items)))
	return NewRecordSet(s.items[start:end], s.reader)
}
