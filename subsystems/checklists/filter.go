package checklists

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"ofam.dev/matomeru/subsystems/search"
)

// ChecklistFilter composes pure operations on a snapshot of a checklist's items.
type ChecklistFilter struct {
	items ChecklistItems
	group string
}

// ChecklistGroup is a named group of items.
type ChecklistGroup struct {
	key   string
	items ChecklistItems
}

func (g ChecklistGroup) Key() string           { return g.key }
func (g ChecklistGroup) Items() ChecklistItems { return slices.Clone(g.items) }

func (g ChecklistGroup) append(item ChecklistItem) ChecklistGroup {
	g.items = append(g.items, item)
	return g
}

// NewFilter initializes the decorator from a checklist.
func NewFilter(c Checklist) ChecklistFilter { return ChecklistFilter{items: c.Items()} }

// Search keeps only items with a title or notes matching query.
func (f ChecklistFilter) Search(query string) ChecklistFilter {
	match := itemMatcher(query)
	return f.keep(match)
}

// Highlight marks query matches while preserving the item collection.
func (f ChecklistFilter) Highlight(query string) ChecklistFilter {
	matcher := search.NewMatcher(query)
	f.items = slices.Clone(f.items)
	for index, item := range f.items {
		f.items[index] = item.highlight(!matcher.Empty() && matchesItem(matcher, item))
	}
	return f
}

// GroupBy groups items by assignee or checked state in their traversal order.
func (f ChecklistFilter) GroupBy(by string) ChecklistFilter {
	f.group = by
	return f
}

// SortBy orders items by order, title, checked state or assignee.
func (f ChecklistFilter) SortBy(by string, desc bool) ChecklistFilter {
	compare, ok := itemComparators[by]
	if !ok {
		return f
	}
	f.items = slices.Clone(f.items)
	slices.SortStableFunc(f.items, func(a, b ChecklistItem) int {
		if desc {
			return compare(b, a)
		}
		return compare(a, b)
	})
	return f
}

// OnlyUnchecked keeps open items.
func (f ChecklistFilter) OnlyUnchecked() ChecklistFilter { return f.keep(ChecklistItem.IsUnchecked) }

// OnlyChecked keeps checked items.
func (f ChecklistFilter) OnlyChecked() ChecklistFilter { return f.keep(ChecklistItem.IsChecked) }

// AssignedTo keeps items assigned to who.
func (f ChecklistFilter) AssignedTo(who string) ChecklistFilter {
	return f.keep(func(item ChecklistItem) bool { return item.Assignee() == who })
}

func (f ChecklistFilter) keep(keep func(ChecklistItem) bool) ChecklistFilter {
	filtered := make(ChecklistItems, 0, len(f.items))
	for _, item := range f.items {
		if keep(item) {
			filtered = append(filtered, item)
		}
	}
	f.items = filtered
	return f
}

// Groups returns contiguous groups in the order their key first appears.
func (f ChecklistFilter) Groups() []ChecklistGroup {
	key, ok := itemGroups[f.group]
	if !ok {
		if len(f.items) == 0 {
			return nil
		}
		return []ChecklistGroup{{items: slices.Clone(f.items)}}
	}
	var groups []ChecklistGroup
	index := make(map[string]int)
	for _, item := range f.items {
		name := key(item)
		i, found := index[name]
		if !found {
			i = len(groups)
			index[name] = i
			groups = append(groups, ChecklistGroup{key: name})
		}
		groups[i] = groups[i].append(item)
	}
	return groups
}

// Items returns a copy in its current sort and grouping order.
func (f ChecklistFilter) Items() ChecklistItems {
	if _, grouped := itemGroups[f.group]; !grouped {
		return slices.Clone(f.items)
	}
	items := make(ChecklistItems, 0, len(f.items))
	for _, group := range f.Groups() {
		items = append(items, group.Items()...)
	}
	return items
}

func itemMatcher(query string) func(ChecklistItem) bool {
	matcher := search.NewMatcher(query)
	return func(item ChecklistItem) bool { return matchesItem(matcher, item) }
}

func matchesItem(matcher search.FuzzyMatcher, item ChecklistItem) bool {
	return matcher.Matches(item.Title()) || matcher.Matches(item.Notes())
}

var itemGroups = map[string]func(ChecklistItem) string{
	"assignee": ChecklistItem.Assignee,
	"checked":  func(item ChecklistItem) string { return strconv.FormatBool(item.IsChecked()) },
}

var itemComparators = map[string]func(ChecklistItem, ChecklistItem) int{
	"order": func(a, b ChecklistItem) int { return cmp.Compare(a.Order(), b.Order()) },
	"title": func(a, b ChecklistItem) int {
		return strings.Compare(strings.ToLower(a.Title()), strings.ToLower(b.Title()))
	},
	"checked": func(a, b ChecklistItem) int {
		return cmp.Compare(strconv.FormatBool(a.IsChecked()), strconv.FormatBool(b.IsChecked()))
	},
	"assignee": func(a, b ChecklistItem) int {
		return strings.Compare(strings.ToLower(a.Assignee()), strings.ToLower(b.Assignee()))
	},
}
