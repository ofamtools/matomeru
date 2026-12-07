package values

import (
	"maps"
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
	title          string
	items          RecordSet
	outline        *Outline
	groups         []Group
	groupSources   []Group
	collapsed      map[string]bool
	window         Window
	filter         FilterSpec
	querySource    *RecordSet
	lastFind       *FindChar
	viewportIntent *viewportIntent

	search     FilterSpec
	matchMode  MatchMode
	queryEdit  *queryEdit
	matches    []int
	groupField string
	sortField  string
	sortDesc   bool

	visible       RecordSet
	visibleGroups []Group
}

// NewNav creates a flat Nav from items.
func NewNav(title string, items RecordSet) Nav {
	n := Nav{title: title, items: items, visible: items, window: Window{Total: items.Len(), Height: 20}}
	if items.IsPaged() {
		source := items
		n.querySource = &source
	}
	return n
}

// NewGroupedNav creates a grouped Nav from explicit Groups.
func NewGroupedNav(title string, groups ...Group) Nav {
	items := flattenGroups(groups)
	n := NewNav(title, items)
	n.groups, n.visibleGroups, n.groupSources = slices.Clone(groups), slices.Clone(groups), slices.Clone(groups)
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
func (n Nav) Filter() FilterSpec  { return n.filter }
func (n Nav) SearchQuery() string { return n.search.Query }
func (n Nav) GroupField() string  { return n.groupField }
func (n Nav) SortField() string   { return n.sortField }
func (n Nav) SortDesc() bool      { return n.sortDesc }

// Groups returns the groups in display order after filtering and sorting.
func (n Nav) Groups() []Group { return slices.Clone(n.visibleGroups) }

// GroupExpanded reports whether this group's items participate in navigation.
func (n Nav) GroupExpanded(label string) bool { return !n.collapsed[label] }

// CanCollapseGroup reports whether the cursor is on a grouped record.
func (n Nav) CanCollapseGroup() bool {
	_, ok := n.selectedGroup()
	return ok
}

// HasCollapsedGroups reports whether the current grouping has a closed branch.
func (n Nav) HasCollapsedGroups() bool {
	return slices.ContainsFunc(n.visibleGroups, func(group Group) bool {
		return !n.GroupExpanded(group.Label)
	})
}

// CollapseGroup closes the group containing the current record.
func (n Nav) CollapseGroup() Nav {
	label, ok := n.selectedGroup()
	if !ok {
		return n
	}
	if n.collapsed == nil {
		n.collapsed = make(map[string]bool)
	} else {
		n.collapsed = maps.Clone(n.collapsed)
	}
	n.collapsed[label] = true
	return n.rebuild()
}

// ExpandGroups reopens the groups and keeps the current record selected.
func (n Nav) ExpandGroups() Nav {
	selected, _ := n.Selected()
	n.collapsed = nil
	return n.rebuild().restoreSelection(selected.Ref())
}

func (n Nav) selectedGroup() (string, bool) {
	cursor := n.window.Cursor
	for _, group := range n.visibleGroups {
		if !n.GroupExpanded(group.Label) {
			continue
		}
		if cursor < group.Items.Len() {
			return group.Label, true
		}
		cursor -= group.Items.Len()
	}
	return "", false
}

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
	n.viewportIntent = nil
	if err != nil {
		return n, err
	}
	if n.querySource == nil {
		source := n.items
		if n.filter.Active() {
			filtered, filterErr := source.filterPage(n.filter, set.PageSize())
			if filterErr != nil {
				return n, filterErr
			}
			set, err = filtered.Page(set.PageNumber(), set.PageSize())
			if err != nil {
				return n, err
			}
		}
		n.querySource = &source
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
	n.viewportIntent = nil
	res := m.Apply(n.window)
	n.window = res.Window
	return n, res
}

// WithFilter applies a new Filter and clamps the cursor.
func (n Nav) WithFilter(f FilterSpec) Nav {
	n.viewportIntent = nil
	selected, _ := n.Selected()
	if len(n.groupSources) > 0 && !f.equivalent(n.filter) {
		groups := slices.Clone(n.groupSources)
		if f.Active() {
			// Query results retain the complete candidate vocabulary, even when
			// a group's initial interpretation produces no matches.
			for i, group := range groups {
				if all, err := group.Items.FilterAll(f); err == nil {
					groups[i] = NewGroup(group.Label, all)
				}
			}
			fields := flattenGroups(groups).AllFields()
			resolved := f.resolved(fields)
			for i, group := range n.groupSources {
				if all, err := group.Items.WithFields(fields).FilterAll(resolved); err == nil {
					groups[i] = NewGroup(group.Label, all.WithFields(fields))
				}
			}
		}
		n.groups, n.items = groups, flattenGroups(groups)
	}
	if n.querySource != nil && !f.equivalent(n.filter) {
		if found, err := n.querySource.filterPage(f, n.items.PageSize()); err == nil {
			n.items = found
			n.window.Cursor, n.window.Offset = 0, 0
		}
	}
	n.filter = f
	return n.rebuild().restoreSelection(selected.Ref())
}

func (n Nav) NextMatch() Nav { return n.moveToMatch(1) }
func (n Nav) PrevMatch() Nav { return n.moveToMatch(-1) }

func (n Nav) moveToMatch(direction int) Nav {
	n.viewportIntent = nil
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

// GroupBy partitions the visible rows by field while keeping the selected record.
func (n Nav) GroupBy(field string) Nav {
	n.viewportIntent = nil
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
	n.viewportIntent = nil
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
	case n.outline != nil:
		outline, _ := n.Outline()
		n.visible = outline.Visible()
		if n.groupField != "" {
			n.visibleGroups = n.visible.GroupBy(n.groupField)
			n.visible = n.openGroupItems()
		}
		return n.updateMatches().normalizeWindow()
	case n.groupField != "":
		n.visibleGroups = n.projectItems(n.items).GroupBy(n.groupField)
	case len(n.groups) > 0:
		for _, group := range n.groups {
			items := n.projectItems(group.Items.WithFields(n.items.AllFields()))
			n.visibleGroups = append(n.visibleGroups, NewGroup(group.Label, items))
		}
	default:
		n.visible = n.projectItems(n.items)
		return n.updateMatches().normalizeWindow()
	}
	n.visible = n.openGroupItems()
	return n.updateMatches().normalizeWindow()
}

func (n Nav) openGroupItems() RecordSet {
	if len(n.collapsed) == 0 {
		return flattenGroups(n.visibleGroups)
	}
	groups := make([]Group, 0, len(n.visibleGroups))
	for _, group := range n.visibleGroups {
		if n.GroupExpanded(group.Label) {
			groups = append(groups, group)
		}
	}
	return flattenGroups(groups)
}

func flattenGroups(groups []Group) RecordSet {
	var items []Record
	var fields []Field
	for _, group := range groups {
		items = append(items, group.Items.Items()...)
		fields = append(fields, group.Items.AllFields()...)
	}
	return NewRecordSet(items, nil).WithFields(fields)
}

func (n Nav) normalizeWindow() Nav {
	n.window.Total = n.visible.Len()
	n.window = AxisFromWindow(n.window).EnsureVisible().Window()
	return n.reapplyViewportIntent()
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
	if n.querySource != nil {
		source := n.querySource.refreshRecord(prior, fresh)
		n.querySource = &source
	}
	n.groupSources = slices.Clone(n.groupSources)
	for i, group := range n.groupSources {
		n.groupSources[i] = NewGroup(group.Label, group.Items.refreshRecord(prior, fresh))
	}
	if n.outline != nil {
		outline := n.outline.WithRecords(n.items)
		n.outline = &outline
	}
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
	fresh.lastFind = n.lastFind
	fresh.viewportIntent = n.viewportIntent
	fresh.search, fresh.groupField = n.search, n.groupField
	fresh.collapsed = n.collapsed
	fresh.matchMode, fresh.queryEdit = n.matchMode, n.queryEdit
	fresh.sortField, fresh.sortDesc = n.sortField, n.sortDesc
	if n.outline != nil && fresh.outline != nil {
		outline := *n.outline
		outline.parentField, outline.orderField = fresh.outline.parentField, fresh.outline.orderField
		outline = outline.WithRecords(fresh.items)
		fresh.outline = &outline
	}
	selected, _ := n.Selected()
	return fresh.rebuild().restoreSelection(selected.Ref())
}
