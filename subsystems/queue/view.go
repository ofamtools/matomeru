package queue

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"ofam.dev/matomeru/subsystems/values"
)

// QueueView provides pure projections over the queue snapshot.
type QueueView struct {
	items []Item
}

// NewView takes a detached snapshot of the queue's items.
func NewView(q WorkQueue) QueueView { return QueueView{items: q.Items()} }

// Pending selects items waiting to be claimed, in dispatch order.
func (v QueueView) Pending() []Item { return v.matching(Item.IsPending) }

// Running selects items in flight, in dispatch order.
func (v QueueView) Running() []Item { return v.matching(Item.IsRunning) }

func (v QueueView) matching(keep func(Item) bool) []Item {
	var out []Item
	for _, item := range v.items {
		if keep(item) {
			out = append(out, item)
		}
	}
	return out
}

// Filter matches text against the same properties as a record collection.
func (v QueueView) Filter(text string) []Item {
	rows := make([]values.Record, 0, len(v.items))
	for _, item := range v.items {
		rows = append(rows, item.Record())
	}
	filtered := values.NewRecordSet(rows, nil).Filter(values.FilterSpec{Query: text})
	return itemsFromRecords(filtered.Items())
}

// SortBy sorts a copy of the items. Equal values keep dispatch order.
func (v QueueView) SortBy(field string, desc bool) []Item {
	items := slices.Clone(v.items)
	slices.SortStableFunc(items, func(a, b Item) int {
		if desc {
			a, b = b, a
		}
		return compareProperty(a, b, field)
	})
	return items
}

func compareProperty(a, b Item, name string) int {
	left, right := a.Record().Field(name), b.Record().Field(name)
	x, xNumeric := sortNumber(left)
	y, yNumeric := sortNumber(right)
	switch {
	case xNumeric && yNumeric:
		return cmp.Compare(x, y)
	case xNumeric:
		return 1
	case yNumeric:
		return -1
	default:
		return cmp.Compare(strings.ToLower(left.DisplayText()), strings.ToLower(right.DisplayText()))
	}
}

func sortNumber(field values.Field) (float64, bool) {
	switch field.Value.(type) {
	case int, int64, float64:
	default:
		if field.Kind != values.FieldNumber {
			return 0, false
		}
	}
	value, err := strconv.ParseFloat(field.DisplayText(), 64)
	return value, err == nil
}

func itemsFromRecords(records []values.Record) []Item {
	items := make([]Item, 0, len(records))
	for _, rec := range records {
		items = append(items, newItem(rec))
	}
	return items
}

func compareDispatch(a, b Item) int {
	return cmp.Or(
		cmp.Compare(b.Priority(), a.Priority()),
		cmp.Compare(a.Order(), b.Order()),
		cmp.Compare(a.Record().Field("createdAt").DisplayText(), b.Record().Field("createdAt").DisplayText()),
		cmp.Compare(a.Ref().ID, b.Ref().ID),
	)
}
