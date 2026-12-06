package values

import (
	"fmt"
	"slices"
)

// DefaultPageSize is used when a caller passes pageSize <= 0 to PageForKind.
const DefaultPageSize = 50

// Instance is any domain or runtime noun instance tracked by the Registry.
// Record, Page, Region, TextInput, and Screen all implement Instance.
type Instance interface {
	Ref() Ref
	NounKind() string
	Title() string
}

// KindCount summarizes how many live instances exist for one registered noun kind.
type KindCount struct {
	Kind  string `json:"kind"`
	Count int    `json:"count"`
}

// PageFetch loads one slice of instances starting at offset (0-based) with at
// most limit items, returning the slice and the total matching item count.
type PageFetch func(offset, limit int) (items []Instance, total int, err error)

// PagedSet is a strictly encapsulated paginated result set carrying its own
// private fetch handle so callers navigate pages without tracking offsets.
type PagedSet struct {
	kind       string
	items      []Instance
	pageNumber int
	pageSize   int
	totalItems int
	fetch      PageFetch
}

// NewPagedSet constructs page 1 (or any 1-based page) of a PagedSet.
func NewPagedSet(kind string, pageSize int, fetch PageFetch) (PagedSet, error) {
	if pageSize <= 0 {
		pageSize = DefaultPageSize
	}
	p := PagedSet{
		kind:       kind,
		pageNumber: 1,
		pageSize:   pageSize,
		fetch:      fetch,
	}
	return p.GoToPage(1)
}

func (p PagedSet) Kind() string      { return p.kind }
func (p PagedSet) Items() []Instance { return slices.Clone(p.items) }
func (p PagedSet) PageNumber() int   { return p.pageNumber }
func (p PagedSet) PageSize() int     { return p.pageSize }
func (p PagedSet) TotalItems() int   { return p.totalItems }
func (p PagedSet) Empty() bool       { return len(p.items) == 0 }

// IsPaged reports that a PagedSet always holds one page.
func (p PagedSet) IsPaged() bool { return true }

// DefaultPageSize returns the page size used when none is given.
func (p PagedSet) DefaultPageSize() int { return DefaultPageSize }

// Page fetches the 1-based page n. A size > 0 becomes the set's page size
// first, so page n is counted in pages of that size.
func (p PagedSet) Page(n int, size ...int) (PagedSet, error) {
	if len(size) > 0 && size[0] > 0 {
		p.pageSize = size[0]
	}
	return p.GoToPage(n)
}

// TotalPages returns the total number of pages (0 when TotalItems == 0).
func (p PagedSet) TotalPages() int {
	if p.totalItems <= 0 || p.pageSize <= 0 {
		return 0
	}
	return (p.totalItems + p.pageSize - 1) / p.pageSize
}

// HasNext reports whether a subsequent page exists.
func (p PagedSet) HasNext() bool { return p.pageNumber < p.TotalPages() }

// HasPrev reports whether a previous page exists.
func (p PagedSet) HasPrev() bool { return p.pageNumber > 1 && p.TotalPages() > 0 }

// NextPage fetches the next page (error when already on the last page).
func (p PagedSet) NextPage() (PagedSet, error) {
	if !p.HasNext() {
		return p, fmt.Errorf("paged set %q: no next page after %d", p.kind, p.pageNumber)
	}
	return p.GoToPage(p.pageNumber + 1)
}

// PrevPage fetches the previous page (error when already on page 1).
func (p PagedSet) PrevPage() (PagedSet, error) {
	if !p.HasPrev() {
		return p, fmt.Errorf("paged set %q: no previous page before %d", p.kind, p.pageNumber)
	}
	return p.GoToPage(p.pageNumber - 1)
}

// FirstPage fetches page 1.
func (p PagedSet) FirstPage() (PagedSet, error) { return p.GoToPage(1) }

// LastPage fetches the final page (or page 1 when empty).
func (p PagedSet) LastPage() (PagedSet, error) {
	last := p.TotalPages()
	if last < 1 {
		last = 1
	}
	return p.GoToPage(last)
}

// GoToPage fetches the 1-based page number n using the private fetch handle.
func (p PagedSet) GoToPage(n int) (PagedSet, error) {
	if n < 1 {
		return p, fmt.Errorf("paged set %q: page %d must be >= 1", p.kind, n)
	}
	if p.fetch == nil {
		return PagedSet{kind: p.kind, pageNumber: n, pageSize: p.pageSize}, nil
	}
	offset := (n - 1) * p.pageSize
	items, total, err := p.fetch(offset, p.pageSize)
	if err != nil {
		return p, err
	}
	next := p
	next.items = slices.Clone(items)
	next.pageNumber = n
	next.totalItems = total
	return next, nil
}
