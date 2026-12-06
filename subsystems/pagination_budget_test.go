//go:build !race

package subsystems_test

import "time"

// Time budgets of the pagination gate.
const (
	queryBudget = 50 * time.Millisecond // one page out of 10,000 records
	moveBudget  = 10 * time.Millisecond // one cursor move in the explorer
)
