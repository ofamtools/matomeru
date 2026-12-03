package app

import (
	"maps"
	"slices"
	"sync"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// SetFieldsUsageScan turns the usage scan of the field noun on or off: on,
// every field record says how many records hold a value in it, and a noun
// uses each field set on one of its records; off, field records carry no
// usage and nouns no uses.
const SetFieldsUsageScan = "fields.usageScan"

// SetFieldsUsageScanSeconds is the least time between two usage scans of
// the live app: a store change within it keeps the usage there is until the
// time is up, so
// a stream of writes (context sightings, pane telemetry) does not rescan on
// every change. 0 scans again on every change.
const SetFieldsUsageScanSeconds = "fields.usageScanSeconds"

const defaultFieldsUsageScanSeconds = 30

// fieldUsageCache is the store's prop usage (data.FieldUsage), read again
// when the store's revision moves: only the kinds the change sets since the
// last read touched, and the pin and mark columns when one related. In a
// live app the read runs off the UI goroutine; elsewhere (the CLI, MCP,
// tests) it runs where it is asked for.
type fieldUsageCache struct {
	mu      sync.Mutex
	usage   data.FieldUsage
	rev     int64 // the store revision usage was read at
	gen     int64 // moves each time usage changes
	running bool
	at      time.Time // when the last scan started
	due     bool      // a re-ask is scheduled for when the scan gap ends
}

// fieldUsageStamp starts a read of the usage when the store moved since the
// last one, and returns the generation of the usage there is: what a
// definition source over field records stamps itself with. -1 when the scan
// is off.
func (a *App) fieldUsageStamp() int64 {
	c := &a.ext.fieldUsage
	if !a.settingBoolOr(SetFieldsUsageScan, true) {
		c.mu.Lock()
		c.usage, c.rev = nil, 0
		c.mu.Unlock()
		return -1
	}
	rev := a.storeRev()
	minGap := time.Duration(a.cfg.Settings.Int(SetFieldsUsageScanSeconds, defaultFieldsUsageScanSeconds)) * time.Second
	c.mu.Lock()
	if c.running || (c.usage != nil && rev == c.rev) {
		gen := c.gen
		c.mu.Unlock()
		return gen
	}
	if wait := minGap - a.now().Sub(c.at); a.opts.Live && c.usage != nil && wait > 0 {
		// Too soon: ask again when the time is up, so the change is read
		// even when nothing else draws. Outside the live app (CLI, MCP) a
		// read is exact: it scans when it is asked.
		if !c.due {
			c.due = true
			time.AfterFunc(wait, func() {
				a.post(func(s core.State) core.State {
					c.mu.Lock()
					c.due = false
					c.mu.Unlock()
					a.viewMemo.gen++
					return s
				})
			})
		}
		gen := c.gen
		c.mu.Unlock()
		return gen
	}
	c.running = true
	c.at = a.now()
	since, prior := c.rev, c.usage
	c.mu.Unlock()
	if a.opts.Live {
		go func() {
			a.readFieldUsage(rev, since, prior)
			a.post(func(s core.State) core.State { a.viewMemo.gen++; return s })
		}()
		c.mu.Lock()
		defer c.mu.Unlock()
		return c.gen
	}
	a.readFieldUsage(rev, since, prior)
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.gen
}

// readFieldUsage reads the usage at rev, from prior (read at since) when it
// can, and keeps it. A failed read keeps prior.
func (a *App) readFieldUsage(rev, since int64, prior data.FieldUsage) {
	usage, err := a.scanFieldUsage(since, prior)
	c := &a.ext.fieldUsage
	c.mu.Lock()
	defer c.mu.Unlock()
	c.running = false
	if err != nil {
		return
	}
	c.usage, c.rev = usage, rev
	c.gen++
}

// scanFieldUsage reads every kind when there is no prior usage or the
// change sets since cannot be told apart, else only what they changed.
func (a *App) scanFieldUsage(since int64, prior data.FieldUsage) (data.FieldUsage, error) {
	if prior == nil {
		return a.Store.FieldUsage(nil)
	}
	delta, err := a.Store.ChangedKindsSince(since)
	if err != nil || delta.FullRebuild {
		return a.Store.FieldUsage(nil)
	}
	out := make(data.FieldUsage, len(prior))
	maps.Copy(out, prior)
	if err := a.rescanKinds(out, delta.Kinds); err != nil {
		return nil, err
	}
	if delta.HasRelation {
		if err := a.rescanRelationColumns(out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// rescanKinds reads the usage of kinds again into out.
func (a *App) rescanKinds(out data.FieldUsage, changed map[string]bool) error {
	if len(changed) == 0 {
		return nil
	}
	kinds := slices.Sorted(maps.Keys(changed))
	fresh, err := a.Store.FieldUsage(kinds)
	if err != nil {
		return err
	}
	for _, kind := range kinds {
		if fresh[kind] == nil {
			delete(out, kind)
			continue
		}
		out[kind] = fresh[kind]
	}
	return nil
}

// rescanRelationColumns reads the pin and mark columns of every kind again
// into out: a relation write changes them without touching a record.
func (a *App) rescanRelationColumns(out data.FieldUsage) error {
	fresh, err := a.Store.WorkspaceRelationUsage()
	if err != nil {
		return err
	}
	for kind, uses := range out {
		kept := maps.Clone(uses)
		maps.DeleteFunc(kept, func(name string, _ data.FieldUse) bool { return data.IsWorkspaceStatusField(name) })
		out[kind] = kept
	}
	for kind, uses := range fresh {
		if out[kind] == nil {
			out[kind] = map[string]data.FieldUse{}
		}
		maps.Copy(out[kind], uses)
	}
	return nil
}

// fieldUsageSnapshot is the usage last read; nil when none was or the scan
// is off.
func (a *App) fieldUsageSnapshot() data.FieldUsage {
	c := &a.ext.fieldUsage
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.usage
}
