package app

import (
	"maps"
	"sync"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// SetVerbsUsageScan turns the usage scan of the verb noun on or off: on,
// every verb record says how often it ran (the action log) and how many
// change sets it wrote (the store); off, verb records carry no usage.
const SetVerbsUsageScan = "verbs.usageScan"

// verbUse is how much one verb is used: its runs in the retained action log
// and the change sets that name it as their action.
type verbUse struct {
	runs       int
	lastRun    time.Time
	changeSets int
	lastChange time.Time
}

// verbUsageCache holds the verbs' usage, read again when the store's
// revision or the action log's moves: the change sets written since the last
// read are added to what it holds (one grouped query), and the retained
// action log is counted again. In a live app the read runs off the UI
// goroutine; elsewhere it runs where it is asked for.
type verbUsageCache struct {
	mu       sync.Mutex
	actions  map[string]data.ActionUse // change sets by action, through csAfter
	csAfter  int64                     // the newest change set number read
	usage    map[string]verbUse
	storeRev int64
	logRev   int64
	gen      int64
	running  bool
}

// verbUsageStamp starts a read of the verbs' usage when the store or the
// action log moved since the last one, and returns the generation of the
// usage there is: what the verb source stamps itself with. -1 when the scan
// is off.
func (a *App) verbUsageStamp() int64 {
	c := &a.ext.verbUsage
	if !a.settingBoolOr(SetVerbsUsageScan, true) {
		c.mu.Lock()
		c.actions, c.csAfter, c.usage, c.storeRev, c.logRev = nil, 0, nil, 0, 0
		c.mu.Unlock()
		return -1
	}
	storeRev, logRev := a.storeRev(), a.actionLogRev()
	c.mu.Lock()
	if c.running || (c.usage != nil && storeRev == c.storeRev && logRev == c.logRev) {
		gen := c.gen
		c.mu.Unlock()
		return gen
	}
	c.running = true
	prior, after := c.actions, c.csAfter
	c.mu.Unlock()
	if a.opts.Live {
		go func() {
			a.readVerbUsage(storeRev, logRev, prior, after)
			a.post(func(s core.State) core.State { a.viewMemo.gen++; return s })
		}()
	} else {
		a.readVerbUsage(storeRev, logRev, prior, after)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.gen
}

func (a *App) actionLogRev() int64 {
	if a.actionLog == nil {
		return 0
	}
	return a.actionLog.Revision()
}

// readVerbUsage adds the change sets after after to prior, counts the
// action log, and keeps the result. A failed read keeps what there was.
func (a *App) readVerbUsage(storeRev, logRev int64, prior map[string]data.ActionUse, after int64) {
	fresh, newest, err := a.Store.ChangeSetActions(after)
	c := &a.ext.verbUsage
	c.mu.Lock()
	defer c.mu.Unlock()
	c.running = false
	if err != nil {
		return
	}
	merged := make(map[string]data.ActionUse, len(prior)+len(fresh))
	maps.Copy(merged, prior)
	for action, use := range fresh {
		old := merged[action]
		merged[action] = data.ActionUse{Count: old.Count + use.Count, Last: later(old.Last, use.Last)}
	}
	usage := map[string]verbUse{}
	for action, use := range merged {
		usage[action] = verbUse{changeSets: use.Count, lastChange: use.Last}
	}
	if a.actionLog != nil {
		for _, e := range a.actionLog.List(0) {
			u := usage[e.Command]
			u.runs++
			u.lastRun = later(u.lastRun, e.At)
			usage[e.Command] = u
		}
	}
	c.actions, c.csAfter, c.usage, c.storeRev, c.logRev = merged, newest, usage, storeRev, logRev
	c.gen++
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
