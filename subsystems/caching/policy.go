package caching

import "time"

// Policy controls capacity and lifetime. A nonpositive limit is disabled.
type Policy struct {
	MaxEntries int
	TTL        time.Duration
}

func (p Policy) expiresAt(now time.Time) time.Time {
	if !p.hasTTL() {
		return time.Time{}
	}
	return now.Add(p.TTL)
}

func (p Policy) hasTTL() bool { return p.TTL > 0 }

func (p Policy) overCapacity(count int) bool {
	return p.MaxEntries > 0 && count > p.MaxEntries
}
