package app

import (
	"os"
	"path/filepath"
	"sync"
	"time"

	"ofam.dev/matomeru/contextitems"
	"ofam.dev/matomeru/mcpui"
)

// contextRulesCache is the compiled extraction rules: the bundled
// rules.json under the user's context_rules.json, compiled again when that
// file or the registered nouns change. err is what the user's file did not
// load (the rest still runs).
type contextRulesCache struct {
	mu   sync.Mutex
	rs   *contextitems.Ruleset
	err  error
	mod  time.Time
	size int64
	rev  int64
}

// contextRules is the extraction rules every harvest, hint and
// context.extract uses. Loading them gives context's contextKind the
// rules' kinds (enumFrom contextKinds).
func (a *App) contextRules() *contextitems.Ruleset {
	rs, _ := a.contextRulesLoaded()
	return rs
}

// contextRulesLoaded is contextRules with what did not load.
func (a *App) contextRulesLoaded() (*contextitems.Ruleset, error) {
	c := &a.ensureContextIndex().rules
	c.mu.Lock()
	defer c.mu.Unlock()
	var mod time.Time
	var size int64
	if dir := a.opts.ConfigDir; dir != "" {
		if fi, err := os.Stat(filepath.Join(dir, mcpui.ContextRulesFile)); err == nil {
			mod, size = fi.ModTime(), fi.Size()
		}
	}
	var rev int64
	if a.Store != nil {
		rev = a.Store.Registry().Revision()
	}
	if c.rs != nil && c.mod.Equal(mod) && c.size == size && c.rev == rev {
		return c.rs, c.err
	}
	if a.Store == nil {
		c.rs, c.err = mcpui.LoadContextRules(a.opts.ConfigDir, nil)
	} else {
		c.rs, c.err = mcpui.LoadContextRules(a.opts.ConfigDir, a.Store.Registry())
		rev = a.Store.Registry().Revision() // the kinds' enum source may have moved it
	}
	c.mod, c.size, c.rev = mod, size, rev
	return c.rs, c.err
}

// current is the rules last loaded (the bundled ones before any load).
func (c *contextRulesCache) current() *contextitems.Ruleset {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.rs != nil {
		return c.rs
	}
	return contextitems.Default()
}

// contextCanonKey is value's canonical key as the extraction rules key it
// (one record per value).
func (a *App) contextCanonKey(kind, value string) string {
	return a.contextRules().CanonKey(kind, value)
}
