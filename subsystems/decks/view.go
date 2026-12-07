package decks

import (
	"cmp"
	"slices"
	"strings"

	"ofam.dev/matomeru/subsystems/search"
)

// DeckView projects a deck without changing the snapshot or invoking I/O.
type DeckView struct {
	deck      Deck
	filter    search.FuzzyMatcher
	highlight search.FuzzyMatcher
	group     string
	hasGroup  bool
	sortField string
	desc      bool
	decision  string
	ownerOnly bool
}

func NewView(deck Deck) DeckView { return DeckView{deck: deck} }

func Search(deck Deck, query string) DeckView    { return NewView(deck).Search(query) }
func Highlight(deck Deck, query string) DeckView { return NewView(deck).Highlight(query) }
func InGroup(deck Deck, key string) DeckView     { return NewView(deck).InGroup(key) }
func SortBy(deck Deck, field string, desc bool) DeckView {
	return NewView(deck).SortBy(field, desc)
}
func OnlyUndecided(deck Deck) DeckView  { return NewView(deck).OnlyUndecided() }
func OnlyDecided(deck Deck) DeckView    { return NewView(deck).OnlyDecided() }
func OnlyOwnerAdded(deck Deck) DeckView { return NewView(deck).OnlyOwnerAdded() }

func (v DeckView) Search(q string) DeckView {
	v.filter = search.NewMatcher(q)
	return v
}

func (v DeckView) Highlight(q string) DeckView {
	v.highlight = search.NewMatcher(q)
	return v
}

func (v DeckView) InGroup(key string) DeckView {
	v.group, v.hasGroup = key, true
	return v
}

func (v DeckView) SortBy(field string, desc bool) DeckView {
	v.sortField, v.desc = field, desc
	return v
}

func (v DeckView) OnlyUndecided() DeckView {
	v.decision = "undecided"
	return v
}

func (v DeckView) OnlyDecided() DeckView {
	v.decision = "decided"
	return v
}

func (v DeckView) OnlyOwnerAdded() DeckView {
	v.ownerOnly = true
	return v
}

func (v DeckView) Entries() DeckEntries {
	entries := slices.DeleteFunc(v.deck.Entries(), func(entry DeckEntry) bool {
		return (v.hasGroup && entry.GroupKey() != v.group) ||
			(v.ownerOnly && !entry.IsOwnerAdded()) ||
			(v.decision == "decided" && !entry.IsDecided()) ||
			(v.decision == "undecided" && !entry.IsUndecided()) ||
			(!v.filter.Empty() && !v.matches(v.filter, entry))
	})
	if v.sortField != "" {
		slices.SortStableFunc(entries, v.compare)
	}
	return entries
}

func (v DeckView) Groups() []DeckGroup {
	groups := groupEntries(v.deck.groups, v.Entries())
	groups = slices.DeleteFunc(groups, func(group DeckGroup) bool {
		return (v.hasGroup && group.Key() != v.group) ||
			((!v.filter.Empty() || v.decision != "" || v.ownerOnly) && group.TotalCount() == 0)
	})
	if v.sortField == "group" || v.sortField == "groupKey" {
		slices.SortStableFunc(groups, func(a, b DeckGroup) int {
			return v.direction(cmp.Compare(strings.ToLower(a.Key()), strings.ToLower(b.Key())))
		})
	}
	return groups
}

func (v DeckView) Highlighted() DeckEntries {
	if v.highlight.Empty() {
		return nil
	}
	return slices.DeleteFunc(v.Entries(), func(entry DeckEntry) bool { return !v.matches(v.highlight, entry) })
}

func (v DeckView) IsHighlighted(entryID string) bool {
	entry, found := v.deck.Entry(entryID)
	return found && !v.highlight.Empty() && v.matches(v.highlight, entry)
}

func (v DeckView) matches(matcher search.FuzzyMatcher, entry DeckEntry) bool {
	var groupLabel string
	for _, group := range v.deck.groups {
		if group.Key == entry.GroupKey() {
			groupLabel = group.Label
			break
		}
	}
	for _, field := range []string{
		entry.Title(), entry.Subtitle(), entry.Description(), entry.GroupKey(), groupLabel,
		entry.record.Field("meta").DisplayText(), entry.Notes(),
	} {
		if matcher.Matches(field) {
			return true
		}
	}
	return false
}

func (v DeckView) compare(a, b DeckEntry) int {
	switch v.sortField {
	case "position":
		return v.direction(cmp.Compare(a.position(), b.position()))
	case "group":
		return v.direction(cmp.Compare(strings.ToLower(a.GroupKey()), strings.ToLower(b.GroupKey())))
	default:
		left := strings.ToLower(a.record.Field(v.sortField).DisplayText())
		right := strings.ToLower(b.record.Field(v.sortField).DisplayText())
		return v.direction(cmp.Compare(left, right))
	}
}

func (v DeckView) direction(order int) int {
	if v.desc {
		return -order
	}
	return order
}
