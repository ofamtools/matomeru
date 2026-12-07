package values

import "strings"

// queryEdit remembers the committed filter and search while the query is edited.
type queryEdit struct {
	filter    FilterSpec
	search    FilterSpec
	mode      MatchMode
	selection Ref
	page      int
	searching bool
}

// FilterMode is the current match mode shared by the inline filter and search.
func (n Nav) FilterMode() MatchMode { return n.matchMode.resolved() }

// Searching reports whether the inline query is editing a search.
func (n Nav) Searching() bool { return n.queryEdit != nil && n.queryEdit.searching }

func (n Nav) openQuery(search bool) Nav {
	if n.queryEdit != nil {
		return n
	}
	selected, _ := n.Selected()
	n.queryEdit = &queryEdit{
		filter: n.filter, search: n.search, mode: n.matchMode,
		selection: selected.Ref(), page: n.items.PageNumber(), searching: search,
	}
	current := n.filter
	if search {
		current = n.search
	}
	if current.Active() {
		n.matchMode = current.Mode.resolved()
	}
	return n.updateQuery(n.queryText())
}

func (n Nav) queryText() string {
	if n.Searching() {
		return n.SearchQuery()
	}
	return n.filter.Query
}

// CycleFilterMode advances the match mode and immediately re-evaluates the draft.
func (n Nav) CycleFilterMode() Nav {
	n.matchMode = n.matchMode.next()
	return n.updateQuery(n.queryText())
}

// ToggleSearchMode switches how the inline query applies to the collection.
func (n Nav) ToggleSearchMode() Nav {
	if n.queryEdit == nil {
		return n
	}
	query := n.queryText()
	edit := *n.queryEdit
	edit.searching = !edit.searching
	n.queryEdit = &edit
	return n.updateQuery(query)
}

func (n Nav) updateQuery(query string) Nav {
	if n.queryEdit == nil {
		return n
	}
	if n.Searching() {
		if !n.filter.equivalent(n.queryEdit.filter) {
			n = n.WithFilter(n.queryEdit.filter)
		}
		return n.searchFor(query)
	}
	n.search = n.queryEdit.search
	f := n.queryEdit.filter
	f.Query, f.Mode = query, n.FilterMode()
	return n.WithFilter(f)
}

func (n Nav) acceptQuery(query string) Nav {
	if n.Searching() {
		n = n.Search(query)
		n.queryEdit = nil
		return n
	}
	return n.acceptFilter(query)
}

func (n Nav) acceptFilter(query string) Nav {
	f := n.filter
	f.Query, f.Mode = query, n.FilterMode()
	n.queryEdit = nil
	return n.WithFilter(f)
}

func (n Nav) cancelQuery() Nav {
	if n.queryEdit == nil {
		return n
	}
	edit := *n.queryEdit
	n.queryEdit, n.search, n.matchMode = nil, edit.search, edit.mode
	n = n.WithFilter(edit.filter)
	if page := min(edit.page, n.items.TotalPages()); page > 0 && page != n.items.PageNumber() {
		n, _ = n.GoToPage(page)
	}
	return n.restoreSelection(edit.selection)
}

// Search records all matching visible rows and selects the first at or after
// the cursor, wrapping to the start when needed.
func (n Nav) Search(query string) Nav {
	return n.searchFor(strings.TrimSpace(query))
}

func (n Nav) searchFor(query string) Nav {
	n.viewportIntent = nil
	n.search = FilterSpec{Query: query, Mode: n.FilterMode()}
	n = n.updateMatches()
	if n.Matches(n.window.Cursor) {
		return n
	}
	return n.NextMatch()
}

func (n Nav) ClearSearch() Nav {
	n.viewportIntent = nil
	n.search, n.matches = FilterSpec{}, nil
	return n
}

func (n Nav) updateMatches() Nav {
	n.matches = nil
	if n.search.Active() {
		match := n.search.matcher(n.visible.AllFields()...)
		for i, rec := range n.visible.Items() {
			if match(rec) {
				n.matches = append(n.matches, i)
			}
		}
	}
	return n
}
