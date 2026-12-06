//go:build race

package subsystems_test

import "time"

// Time budgets of the pagination gate under the race detector, which slows
// every memory access several times over: still far below what reading
// 10,000 records costs.
const (
	queryBudget = 250 * time.Millisecond
	moveBudget  = 100 * time.Millisecond
)
