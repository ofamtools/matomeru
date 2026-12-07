package reminders

import (
	"cmp"
	"slices"
	"time"
)

// ReminderView projects reminder snapshots without reading from the store.
type ReminderView struct {
	items []Reminder
}

// NewView detaches the view from its caller's slice.
func NewView(list []Reminder) ReminderView { return ReminderView{items: slices.Clone(list)} }

// Pending selects active reminders that still await acknowledgment or dismissal.
func (v ReminderView) Pending() []Reminder { return v.selectItems(Reminder.IsPending) }

// Overdue selects eligible reminders whose deadline is strictly before now.
func (v ReminderView) Overdue(now time.Time) []Reminder {
	return v.selectItems(func(r Reminder) bool { return r.IsDue(now) && r.DueAt().Before(now) })
}

// Snoozed selects pending reminders still waiting for their wake time.
func (v ReminderView) Snoozed(now time.Time) []Reminder {
	return v.selectItems(func(r Reminder) bool { return r.IsSnoozed(now) })
}

// SortByDue returns a sorted copy, placing undated reminders last.
func (v ReminderView) SortByDue() []Reminder {
	items := slices.Clone(v.items)
	slices.SortFunc(items, compareDue)
	return items
}

func (v ReminderView) due(now time.Time) []Reminder {
	items := v.selectItems(func(r Reminder) bool { return r.IsDue(now) })
	slices.SortFunc(items, compareDue)
	return items
}

func (v ReminderView) selectItems(keep func(Reminder) bool) []Reminder {
	selected := []Reminder{}
	for _, item := range v.items {
		if keep(item) {
			selected = append(selected, item)
		}
	}
	return selected
}

func compareDue(a, b Reminder) int {
	first, second := a.DueAt(), b.DueAt()
	switch {
	case first.IsZero() && !second.IsZero():
		return 1
	case !first.IsZero() && second.IsZero():
		return -1
	case !first.Equal(second):
		return first.Compare(second)
	}
	if priority := cmp.Compare(b.Priority(), a.Priority()); priority != 0 {
		return priority
	}
	return cmp.Compare(a.Ref().ID, b.Ref().ID)
}
