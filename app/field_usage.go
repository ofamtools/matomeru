package app

import (
	"sync"

	"ofam.dev/matomeru/data"
)

// SetFieldsUsageScan shows the usage of the field noun: on, every field
// record says how many records hold a value in it, and a noun uses each
// field set on one of its records; off, field records carry no usage and
// nouns no uses. The usage is the store's tallies (data/prop_tallies.go),
// kept as records are written: reading it is a lookup, never a scan.
const SetFieldsUsageScan = "fields.usageScan"

// fieldUsageCache is the store's prop tallies (data.FieldUsage), read again
// when the store's revision moves.
type fieldUsageCache struct {
	mu    sync.Mutex
	usage data.FieldUsage
	rev   int64 // the store revision usage was read at
	gen   int64 // moves each time usage is read
}

// fieldUsageStamp reads the tallies when the store moved since the last
// read, and returns the generation of the usage there is: what a definition
// source over field records stamps itself with. -1 when usage is off.
func (a *App) fieldUsageStamp() int64 {
	c := &a.ext.fieldUsage
	if !a.settingBoolOr(SetFieldsUsageScan, true) {
		c.mu.Lock()
		c.usage, c.rev = nil, 0
		c.mu.Unlock()
		return -1
	}
	rev := a.storeRev()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.usage != nil && rev == c.rev {
		return c.gen
	}
	usage, err := a.Store.FieldUsage(nil)
	if err != nil {
		return c.gen // a failed read keeps what there was
	}
	c.usage, c.rev = usage, rev
	c.gen++
	return c.gen
}

// fieldUsageSnapshot is the usage last read; nil when none was or usage is
// off.
func (a *App) fieldUsageSnapshot() data.FieldUsage {
	c := &a.ext.fieldUsage
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.usage
}
