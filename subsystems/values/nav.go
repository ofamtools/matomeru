package values

import (
	"slices"
	"strings"
)

// GroupRule configures one level of dynamic grouping in NavSpec.
type GroupRule struct {
	Field   string            `json:"field"`
	Label   string            `json:"label,omitempty"`
	Renames map[string]string `json:"renames,omitempty"`
}

// NavSpec is the pure JSON recipe of a Nav configuration.
type NavSpec struct {
	Name    string      `json:"name"`
	Scope   string      `json:"scope,omitempty"`
	Hops    []string    `json:"hops,omitempty"`
	Filter  string      `json:"filter,omitempty"`
	Sort    []string    `json:"sort,omitempty"`
	GroupBy []GroupRule `json:"groupBy,omitempty"`
	View    string      `json:"view,omitempty"`
}

// Nav owns a collection's projection and cursor.
type Nav struct {
	title       string
	items       RecordSet
	groups      []Group
	window      Window
	filter      Filter
	querySource *RecordSet

	searchQuery string
	matches     []int
	groupField  string
	sortField   string
	sortDesc    bool

	visible       RecordSet
	visibleGroups []Group
}

// NewNav creates a flat Nav from items.
func NewNav(title string, items RecordSet) Nav {
	return Nav{title: title, items: items, visible: items, window: Window{Total: items.Len(), Height: 20}}
}

// NewGroupedNav creates a grouped Nav from explicit Groups.
func NewGroupedNav(title string, groups ...Group) Nav {
	items := flattenGroups(groups)
	n := NewNav(title, items)
	n.groups, n.visibleGroups = slices.Clone(groups), slices.Clone(groups)
	return n
}

// WithQueryFilter makes this Nav filter the query behind all its pages.
func (n Nav) WithQueryFilter() Nav {
	source := n.items
	n.querySource = &source
	return n.rebuild()
}

func (n Nav) Title() string       { return n.title }
func (n Nav) Items() RecordSet    { return n.items }
func (n Nav) Window() Window      { return n.window }
func (n Nav) Filter() Filter      { return n.filter }
func (n Nav) SearchQuery() string { return n.searchQuery }
func (n Nav) GroupField() string  { return n.groupField }
func (n Nav) SortField() string   { return n.sortField }
func (n Nav) SortDesc() bool      { return n.sortDesc }

// Groups returns the groups in display order after filtering and sorting.
func (n Nav) Groups() []Group { return slices.Clone(n.visibleGroups) }

// MatchIndices returns match positions in VisibleItems, excluding group headers.
func (n Nav) MatchIndices() []int { return slices.Clone(n.matches) }

// Matches reports whether the visible row at index matches the search query.
func (n Nav) Matches(index int) bool {
	_, found := slices.BinarySearch(n.matches, index)
	return found
}

// VisibleItems returns the displayed records in cursor order.
func (n Nav) VisibleItems() RecordSet { return n.visible }

// ViewportItems returns the window of visible records and the cursor within it.
func (n Nav) ViewportItems() (RecordSet, int) {
	if n.window.Height <= 0 {
		return n.visible, n.window.Cursor
	}
	offset := max(0, min(n.window.Offset, n.visible.Len()))
	return n.visible.window(offset, offset+n.window.Height), n.window.Cursor - offset
}

// HasNextPage reports whether the Nav's items have a page after this one.
func (n Nav) HasNextPage() bool { return len(n.groups) == 0 && n.items.HasNext() }

// HasPrevPage reports whether the Nav's items have a page before this one.
func (n Nav) HasPrevPage() bool { return len(n.groups) == 0 && n.items.HasPrev() }

// NextPage turns the Nav to its items' next page, cursor on the first row.
func (n Nav) NextPage() (Nav, error) { return n.turnPage(n.items.NextPage()) }

// PrevPage turns the Nav to its items' previous page, cursor on the first row.
func (n Nav) PrevPage() (Nav, error) { return n.turnPage(n.items.PrevPage()) }

// GoToPage turns the Nav to page number of its items (size rows to a page
// when given).
func (n Nav) GoToPage(number int, size ...int) (Nav, error) {
	return n.turnPage(n.items.Page(number, size...))
}

func (n Nav) turnPage(set RecordSet, err error) (Nav, error) {
	if err != nil {
		return n, err
	}
	n.items = set
	n.window.Cursor, n.window.Offset = 0, 0
	return n.rebuild(), nil
}

func (n Nav) Selected() (Record, bool) { return n.visible.At(n.window.Cursor) }

// ActiveRoute derives the Route of the currently selected item (with Preview: true).
func (n Nav) ActiveRoute() Route {
	rec, ok := n.Selected()
	if !ok {
		return Route{}
	}
	r := rec.DefaultRoute()
	r.Preview = true
	return r
}

func (n Nav) ApplyMotion(m Motion) (Nav, MotionResult) {
	res := m.Apply(n.window)
	n.window = res.Window
	return n, res
}

// WithFilter applies a new Filter and clamps the cursor.
func (n Nav) WithFilter(f Filter) Nav {
	if n.querySource != nil && f.Query != n.filter.Query {
		if found, err := n.querySource.search(f.Query, n.items.PageSize()); err == nil {
			n.items = found
			n.window.Cursor, n.window.Offset = 0, 0
		}
	}
	n.filter = f
	return n.rebuild()
}

// Search records all matching visible rows and selects the first at or after
// the cursor, wrapping to the start when needed.
func (n Nav) Search(query string) Nav {
	n.searchQuery = strings.TrimSpace(query)
	n = n.updateMatches()
	if n.Matches(n.window.Cursor) {
		return n
	}
	return n.NextMatch()
}

func (n Nav) ClearSearch() Nav {
	n.searchQuery, n.matches = "", nil
	return n
}

func (n Nav) NextMatch() Nav { return n.moveToMatch(1) }
func (n Nav) PrevMatch() Nav { return n.moveToMatch(-1) }

func (n Nav) moveToMatch(direction int) Nav {
	if len(n.matches) == 0 {
		return n
	}
	index, found := slices.BinarySearch(n.matches, n.window.Cursor)
	if direction < 0 {
		index--
	} else if found {
		index++
	}
	n.window.Cursor = n.matches[(index+len(n.matches))%len(n.matches)]
	return n.normalizeWindow()
}

func (n Nav) updateMatches() Nav {
	n.matches = nil
	if n.searchQuery != "" {
		query := strings.ToLower(n.searchQuery)
		for i, rec := range n.visible.Items() {
			if recordMatchesFilter(rec, query, "") {
				n.matches = append(n.matches, i)
			}
		}
	}
	return n
}

// GroupBy partitions the visible rows by field while keeping the selected record.
func (n Nav) GroupBy(field string) Nav {
	selected, _ := n.Selected()
	n.groupField = strings.TrimSpace(field)
	return n.rebuild().restoreSelection(selected.Ref())
}

// ClearGroup restores the source's grouping.
func (n Nav) ClearGroup() Nav { return n.GroupBy("") }

func (n Nav) cycleGroup() Nav {
	var names []string
	for _, field := range n.items.AllFields() {
		names = append(names, field.Name)
	}
	slices.Sort(names)
	for _, name := range names {
		if name > n.groupField {
			return n.GroupBy(name)
		}
	}
	return n.ClearGroup()
}

// SortBy changes the stable row order, preserving the selected record.
func (n Nav) SortBy(field string, desc bool) Nav {
	selected, _ := n.Selected()
	n.sortField = strings.TrimSpace(field)
	n.sortDesc = n.sortField != "" && desc
	return n.rebuild().restoreSelection(selected.Ref())
}

func (n Nav) ReverseSort() Nav { return n.SortBy(n.sortField, !n.sortDesc) }

func (n Nav) projectItems(set RecordSet) RecordSet {
	if n.querySource == nil {
		set = set.Filter(n.filter)
	}
	if n.sortField != "" {
		set = set.SortBy(n.sortField, n.sortDesc)
	}
	return set
}

func (n Nav) rebuild() Nav {
	n.visibleGroups = nil
	switch {
	case n.groupField != "":
		n.visibleGroups = n.projectItems(n.items).GroupBy(n.groupField)
	case len(n.groups) > 0:
		for _, group := range n.groups {
			items := n.projectItems(group.Items)
			n.visibleGroups = append(n.visibleGroups, NewGroup(group.Label, items))
		}
	default:
		n.visible = n.projectItems(n.items)
		return n.updateMatches().normalizeWindow()
	}
	n.visible = flattenGroups(n.visibleGroups)
	return n.updateMatches().normalizeWindow()
}

func flattenGroups(groups []Group) RecordSet {
	var items []Record
	for _, group := range groups {
		items = append(items, group.Items.Items()...)
	}
	return NewRecordSet(items, nil)
}

func (n Nav) normalizeWindow() Nav {
	n.window.Total = n.visible.Len()
	n.window = AxisFromWindow(n.window).EnsureVisible().Window()
	return n
}

func (n Nav) restoreSelection(ref Ref) Nav {
	if !ref.IsZero() {
		for i, rec := range n.visible.Items() {
			if rec.Ref() == ref {
				n.window.Cursor = i
				break
			}
		}
	}
	return n.normalizeWindow()
}

func (n Nav) refreshRecord(prior Ref, fresh Record) Nav {
	selected, _ := n.Selected()
	n.items = n.items.refreshRecord(prior, fresh)
	n.groups = slices.Clone(n.groups)
	for i, group := range n.groups {
		n.groups[i] = NewGroup(group.Label, group.Items.refreshRecord(prior, fresh))
	}
	ref := selected.Ref()
	if ref == prior {
		ref = fresh.Ref()
	}
	return n.rebuild().restoreSelection(ref)
}

// refresh applies live collection controls to the records read again.
func (n Nav) refresh(fresh Nav) Nav {
	fresh = fresh.WithFilter(n.filter)
	if page := min(n.items.PageNumber(), fresh.items.TotalPages()); page > 1 {
		fresh, _ = fresh.GoToPage(page, n.items.PageSize())
	}
	fresh.window = n.window
	fresh.searchQuery, fresh.groupField = n.searchQuery, n.groupField
	fresh.sortField, fresh.sortDesc = n.sortField, n.sortDesc
	selected, _ := n.Selected()
	return fresh.rebuild().restoreSelection(selected.Ref())
}
