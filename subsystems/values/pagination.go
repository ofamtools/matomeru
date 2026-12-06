package values

import (
	"fmt"
	"slices"
)

// PageRequest is the plain input DTO naming one page of a query's result.
type PageRequest struct {
	Number  int  `json:"number,omitempty"`  // 1-based; <= 0 defaults to 1
	Size    int  `json:"size,omitempty"`    // <= 0 defaults to DefaultPageSize
	Unpaged bool `json:"unpaged,omitempty"` // opt-in override to fetch all rows
}

// Unpaged returns the request for every row of a result.
func Unpaged() *PageRequest { return &PageRequest{Unpaged: true} }

// EffectiveNumber returns the 1-based page number asked for (1 by default).
func (p *PageRequest) EffectiveNumber() int {
	if p == nil || p.Number <= 0 {
		return 1
	}
	return p.Number
}

// EffectiveSize returns the page size asked for (DefaultPageSize by default).
func (p *PageRequest) EffectiveSize() int {
	if p == nil || p.Size <= 0 {
		return DefaultPageSize
	}
	return p.Size
}

// Offset returns the 0-based index of the page's first row.
func (p *PageRequest) Offset() int { return (p.EffectiveNumber() - 1) * p.EffectiveSize() }

// IsPaged reports whether the request asks for one page (the default).
func (p *PageRequest) IsPaged() bool { return p == nil || !p.Unpaged }

// NewQueriedRecordSet constructs an unpaged RecordSet holding every row
// query selects. It keeps query and reader, so Page can still ask the
// reader for one page of the same result.
func NewQueriedRecordSet(items []Record, reader GraphReader, query QuerySpec) RecordSet {
	s := NewRecordSet(items, reader)
	s.query = &query
	return s
}

// NewPagedRecordSet constructs page number (size rows to a page) of the
// total rows query selects through reader.
func NewPagedRecordSet(items []Record, reader GraphReader, query QuerySpec, number, size, total int) RecordSet {
	s := NewQueriedRecordSet(items, reader, query)
	s.paged = true
	s.pageNumber = max(number, 1)
	s.pageSize = size
	s.totalItems = total
	return s
}

// IsPaged reports whether the set holds one page of a larger result.
func (s RecordSet) IsPaged() bool { return s.paged }

// DefaultPageSize returns the page size Page uses when none is given.
func (s RecordSet) DefaultPageSize() int {
	if s.defaultPageSize <= 0 {
		return DefaultPageSize
	}
	return s.defaultPageSize
}

// PageNumber returns the 1-based page the set holds (1 when unpaged).
func (s RecordSet) PageNumber() int {
	if !s.paged {
		return 1
	}
	return s.pageNumber
}

// PageSize returns the rows to a page (0 when the set is unpaged).
func (s RecordSet) PageSize() int { return s.pageSize }

// TotalItems returns how many rows the whole result has, across all pages.
func (s RecordSet) TotalItems() int { return s.totalItems }

// TotalPages returns the number of pages (0 when empty, 1 when unpaged).
func (s RecordSet) TotalPages() int {
	if s.totalItems <= 0 {
		return 0
	}
	if !s.paged || s.pageSize <= 0 {
		return 1
	}
	return (s.totalItems + s.pageSize - 1) / s.pageSize
}

// HasNext reports whether a page follows this one.
func (s RecordSet) HasNext() bool { return s.paged && s.pageNumber < s.TotalPages() }

// HasPrev reports whether a page precedes this one.
func (s RecordSet) HasPrev() bool { return s.paged && s.pageNumber > 1 }

// Page returns page n (1-based) of the set's whole result, size rows to a
// page: the given size, else the set's own page size, else its default. A
// set a query produced asks its reader for just that page; any other set
// is cut in memory.
func (s RecordSet) Page(n int, size ...int) (RecordSet, error) {
	if n < 1 {
		return s, fmt.Errorf("record set: page %d must be >= 1", n)
	}
	resolved := s.DefaultPageSize()
	if len(size) > 0 && size[0] > 0 {
		resolved = size[0]
	} else if s.pageSize > 0 {
		resolved = s.pageSize
	}
	if s.reader != nil && s.query != nil {
		next := *s.query
		next.Page = &PageRequest{Number: n, Size: resolved}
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
		paged: true, defaultPageSize: s.DefaultPageSize(),
		pageNumber: n, pageSize: resolved, totalItems: len(base),
	}, nil
}

// NextPage returns the page after this one (an error on the last page).
func (s RecordSet) NextPage() (RecordSet, error) {
	if !s.HasNext() {
		return s, fmt.Errorf("record set: no next page after %d", s.PageNumber())
	}
	return s.Page(s.pageNumber + 1)
}

// PrevPage returns the page before this one (an error on page 1).
func (s RecordSet) PrevPage() (RecordSet, error) {
	if !s.HasPrev() {
		return s, fmt.Errorf("record set: no previous page before %d", s.PageNumber())
	}
	return s.Page(s.pageNumber - 1)
}

// FirstPage returns page 1.
func (s RecordSet) FirstPage() (RecordSet, error) { return s.Page(1) }

// LastPage returns the final page (page 1 when the result is empty).
func (s RecordSet) LastPage() (RecordSet, error) {
	size := s.pageSize
	if size <= 0 {
		size = s.DefaultPageSize()
	}
	return s.Page(max(1, (s.totalItems+size-1)/size))
}

// window returns rows [start, end) of the set as a plain RecordSet.
func (s RecordSet) window(start, end int) RecordSet {
	start = max(0, min(start, len(s.items)))
	end = max(start, min(end, len(s.items)))
	return NewRecordSet(s.items[start:end], s.reader)
}
