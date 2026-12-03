package app

import (
	"sync"
	"time"

	"ofam.dev/matomeru/data"
)

// SetVerbsUsageScan shows the usage of the verb noun: on, every verb record
// says how often it ran (runs the dispatch counted) and how many change sets
// it wrote; off, verb records carry no usage. The usage is the store's
// action tallies (data/prop_tallies.go), kept as verbs run and change sets
// are written: reading it is a lookup, never a scan.
const SetVerbsUsageScan = "verbs.usageScan"

// verbUse is how much one verb is used: its runs and the change sets that
// name it as their action.
type verbUse struct {
	runs       int
	lastRun    time.Time
	changeSets int
	lastChange time.Time
}

// verbUsageCache holds the verbs' usage, read again when the store's
// revision or the action log's moves.
type verbUsageCache struct {
	mu       sync.Mutex
	usage    map[string]verbUse
	storeRev int64
	logRev   int64
	gen      int64
}

// verbUsageStamp reads the action tallies when the store or the action log
// moved since the last read, and returns the generation of the usage there
// is: what the verb source stamps itself with. -1 when usage is off.
func (a *App) verbUsageStamp() int64 {
	c := &a.ext.verbUsage
	if !a.settingBoolOr(SetVerbsUsageScan, true) {
		c.mu.Lock()
		c.usage, c.storeRev, c.logRev = nil, 0, 0
		c.mu.Unlock()
		return -1
	}
	storeRev, logRev := a.storeRev(), a.actionLogRev()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.usage != nil && storeRev == c.storeRev && logRev == c.logRev {
		return c.gen
	}
	tallies, err := a.Store.ActionTallies()
	if err != nil {
		return c.gen
	}
	usage := make(map[string]verbUse, len(tallies))
	for action, t := range tallies {
		usage[action] = verbUse{runs: t.Runs, lastRun: t.LastRun, changeSets: t.ChangeSets, lastChange: t.LastChange}
	}
	c.usage, c.storeRev, c.logRev = usage, storeRev, logRev
	c.gen++
	return c.gen
}

func (a *App) actionLogRev() int64 {
	if a.actionLog == nil {
		return 0
	}
	return a.actionLog.Revision()
}

// seededActionLog opens the action log and seeds the verb run tallies from
// it (seedVerbRuns).
func (a *App) seededActionLog() *data.ActionLogStore {
	a.actionLog = a.newActionLog()
	a.seedVerbRuns()
	return a.actionLog
}

// seedVerbRuns gives the store's action tallies the runs of the retained
// action log, once per store (the log was the count before the tallies).
func (a *App) seedVerbRuns() {
	if a.Store == nil || a.actionLog == nil {
		return
	}
	runs := map[string]data.ActionTally{}
	for _, e := range a.actionLog.List(0) {
		t := runs[e.Command]
		t.Runs++
		t.LastRun = later(t.LastRun, e.At)
		runs[e.Command] = t
	}
	if _, err := a.Store.SeedActionRuns(runs); err != nil {
		a.warn("seed verb runs: %v", err)
	}
}

func later(x, y time.Time) time.Time {
	if y.After(x) {
		return y
	}
	return x
}

// verbUsageSnapshot is the usage last read; nil when none was or the scan
// is off.
func (a *App) verbUsageSnapshot() map[string]verbUse {
	c := &a.ext.verbUsage
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.usage
}

// addTo adds the verb's usage to its record's fields.
func (u verbUse) addTo(fields map[string]any) {
	fields["runCount"], fields["changeSetCount"] = u.runs, u.changeSets
	if !u.lastRun.IsZero() {
		fields["lastRunAt"] = u.lastRun.UTC().Format(time.RFC3339)
	}
	if !u.lastChange.IsZero() {
		fields["lastChangeAt"] = u.lastChange.UTC().Format(time.RFC3339)
	}
}
