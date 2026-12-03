package app

import (
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// SetTablesSlowRefreshSeconds is the least time between two rebuilds of a
// slow record table (one whose last build took longer than
// slowTableBuild) for changes written outside the commands the user ran:
// other processes, background harvests, pane telemetry. A command the user
// ran that wrote rebuilds at once. 0 rebuilds on every change.
const SetTablesSlowRefreshSeconds = "tables.slowRefreshSeconds"

const defaultTablesSlowRefreshSeconds = 10

// slowTableBuild is the build time above which a table counts as slow: more
// than a few frames, so rebuilding it on every write elsewhere stalls keys.
const slowTableBuild = 100 * time.Millisecond

// tableDeps is what a built record table read: the store revision it was
// built at and the record kinds its rows show (its own kind, the kinds its
// reference cells name, and tasks when project scope picks its rows). A
// later revision whose change sets touched none of those kinds, no relation
// and no undo leaves the table as it is, so a stream of writes to one noun
// (context sightings, pane telemetry) does not rebuild the tables of every
// other noun.
type tableDeps struct {
	rev   int64
	kinds map[string]bool
	slowRefresh
}

// slowRefresh is what decides whether a slow build can wait: when it was
// built, how long that took, and the count of writing commands it had seen.
type slowRefresh struct {
	built         time.Time
	cost          time.Duration
	commandWrites uint64
	due           bool // a re-ask is scheduled for when the refresh gap ends
}

// startSlowRefresh starts timing a build.
func (a *App) startSlowRefresh() slowRefresh {
	return slowRefresh{built: a.now(), commandWrites: a.nav.commandWrites}
}

// holdSlowRefresh reports whether a rebuild of what r timed can wait: its
// build was slow, no command the user ran wrote since, and the refresh gap
// is not over. While it holds in the live app, onDue runs once on the UI
// goroutine when the gap ends, so the rebuild happens even when nothing
// else draws.
func (a *App) holdSlowRefresh(r *slowRefresh, onDue func()) bool {
	if r.cost < slowTableBuild || r.commandWrites != a.nav.commandWrites {
		return false
	}
	gap := time.Duration(a.cfg.Settings.Int(SetTablesSlowRefreshSeconds, defaultTablesSlowRefreshSeconds)) * time.Second
	wait := gap - a.now().Sub(r.built)
	if wait <= 0 {
		return false
	}
	if a.opts.Live && !r.due {
		r.due = true
		time.AfterFunc(wait, func() {
			a.post(func(s core.State) core.State {
				if onDue != nil {
					onDue()
				}
				a.viewMemo.gen++
				return s
			})
		})
	}
	return true
}

// tableDepsOf is the deps of a table of kind built at rev from items.
func tableDepsOf(kind string, rev int64, items []data.Record, schema data.Schema) tableDeps {
	kinds := map[string]bool{kind: true}
	if data.SchemaHasProjectScope(schema) {
		kinds[data.KindTask] = true // a record's project is its root task
	}
	for _, f := range schema.Fields {
		if f.Type != core.ParamRef {
			continue
		}
		for _, rec := range items {
			if ref, ok := rec.RefField(f.Name); ok && ref.Kind != "" {
				kinds[ref.Kind] = true
			}
		}
	}
	return tableDeps{rev: rev, kinds: kinds}
}

// tableCached reports whether table id can be drawn as it is: built under
// the same key and still current at rev.
func (a *App) tableCached(id, key string, rev int64) bool {
	return a.nav.recCacheKeys != nil && a.nav.recCacheKeys[id] == key && a.nav.tables[id] != nil && a.tableStillCurrent(id, rev)
}

// noteTableBuild keeps what a build of table id read and how long it took.
func (a *App) noteTableBuild(id string, deps tableDeps, timing slowRefresh, cost time.Duration) {
	deps.slowRefresh = timing
	deps.cost = cost
	if a.nav.tableDeps == nil {
		a.nav.tableDeps = map[string]tableDeps{}
	}
	a.nav.tableDeps[id] = deps
}

// tableStillCurrent reports whether table id, built with deps, can stay as
// it is at rev: nothing it reads changed, or it is slow and what changed
// came from outside the user's commands within the refresh gap. It moves
// the deps to rev when nothing it reads changed.
func (a *App) tableStillCurrent(id string, rev int64) bool {
	deps, ok := a.nav.tableDeps[id]
	if !ok {
		return false
	}
	if deps.rev == rev {
		return true
	}
	if rev < deps.rev {
		return false
	}
	delta, err := a.Store.ChangedKindsSince(deps.rev)
	if err == nil && !delta.FullRebuild && !delta.HasRelation && !touchesAny(delta.Kinds, deps.kinds) {
		deps.rev = rev
		a.nav.tableDeps[id] = deps
		return true
	}
	held := a.holdSlowRefresh(&deps.slowRefresh, nil)
	a.nav.tableDeps[id] = deps
	return held
}

func touchesAny(changed, read map[string]bool) bool {
	for kind := range changed {
		if read[kind] {
			return true
		}
	}
	return false
}

// localWrites counts this process's committed store writes.
func (a *App) localWrites() uint64 {
	if a.Store == nil {
		return 0
	}
	return a.Store.LocalWriteSeq()
}

// executeCounted runs a command and counts it as one that changed what views
// read when it wrote to the store or moved the context index, so slow views
// show its change at once (holdSlowRefresh).
func (a *App) executeCounted(s core.State, c core.Command, fn func(core.State, core.Command) core.StepResult, d actionDispatch) (core.StepResult, *data.ActionLogEntry) {
	writes, ctxGen := a.localWrites(), a.contextIndexGen()
	out, entry := a.executeAction(s, c, fn, d)
	if a.localWrites() != writes || a.contextIndexGen() != ctxGen {
		a.nav.commandWrites++
	}
	return out, entry
}
