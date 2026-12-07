package checklists

import (
	"fmt"
	"math"
)

// ProgressView calculates progress from the checklist's active items.
type ProgressView struct {
	done  int
	total int
}

// NewProgress initializes a progress snapshot.
func NewProgress(c Checklist) ProgressView {
	items := c.Items()
	p := ProgressView{total: len(items)}
	for _, item := range items {
		if item.IsChecked() {
			p.done++
		}
	}
	return p
}

func (p ProgressView) DoneCount() int      { return p.done }
func (p ProgressView) TotalCount() int     { return p.total }
func (p ProgressView) RemainingCount() int { return p.total - p.done }
func (p ProgressView) IsEmpty() bool       { return p.total == 0 }
func (p ProgressView) IsComplete() bool    { return !p.IsEmpty() && p.done == p.total }

func (p ProgressView) Ratio() float64 {
	if p.IsEmpty() {
		return 0
	}
	return float64(p.done) / float64(p.total)
}

func (p ProgressView) Tone() string {
	switch {
	case p.IsComplete():
		return "success"
	case p.IsEmpty():
		return "muted"
	default:
		return "info"
	}
}

func (p ProgressView) Label() string {
	return fmt.Sprintf("%d/%d (%d%%)", p.done, p.total, int(math.Round(100*p.Ratio())))
}
