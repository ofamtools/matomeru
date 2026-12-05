package app

import (
	"cmp"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/internal/configsources"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
)

// The tweak layer: every loaded tweak (ui.tweak records, tweaks.json) laid
// over the tree the presenter builds, in load order (loadedAt; a later tweak
// wins on the same path), through ochazuke's override rules
// (ui.Overrides.Apply). View applies it after the memoized build, so the
// presenter's tree stays memoized and a tweak write shows on the next frame
// with no rebuild. The tree before the tweaks is kept: the node writer diffs
// a node edit against it (NodeWriter.Base), so only real changes are
// written.
const (
	// SetTweakEnabled off draws the presenter's tree with no tweak applied.
	SetTweakEnabled = "tweak.enabled"
	// SetTweakRestoreLoaded off applies a loaded tweak's saved rules until
	// its working rules change in this session.
	SetTweakRestoreLoaded = "tweak.restoreLoaded"

	tweakSourcePrefix = "tweak:"
)

// tweakLayer caches the compiled rules (read again when tweaks.json or the
// tweak settings change) and the last frame's result.
type tweakLayer struct {
	coll     *configsources.Collection
	ruleKey  string
	compiled *ui.Overrides
	active   map[string]any // the active tweak's ref, node writes go there
	startup  map[string]string

	mu      sync.Mutex // guards pre: the node writer reads it from the store's write
	pre     ui.ViewNode
	out     ui.ViewNode
	outHash uint64
}

// tweaks returns the ui.tweak collection over the config dir (nil without
// one).
func (a *App) tweaks() *configsources.Collection {
	t := &a.insp.tweaks
	if t.coll == nil && a.opts.ConfigDir != "" {
		for _, c := range configsources.Collections(a.opts.ConfigDir, time.Now) {
			if c.Name == configsources.TweakSourceName {
				t.coll = &c
				break
			}
		}
	}
	return t.coll
}

// tweakRevision moves when tweaks.json changes.
func (a *App) tweakRevision() int64 {
	if c := a.tweaks(); c != nil {
		return c.Revision()
	}
	return 0
}

// tweakOverrides is the compiled rules of every loaded tweak, read again
// when tweaks.json or the tweak settings change.
func (a *App) tweakOverrides() *ui.Overrides {
	t := &a.insp.tweaks
	c := a.tweaks()
	if c == nil {
		return nil
	}
	enabled, restore := a.settingBoolOr(SetTweakEnabled, true), a.settingBoolOr(SetTweakRestoreLoaded, true)
	key := strings.Join([]string{strconv.FormatInt(c.Revision(), 10), boolText(enabled), boolText(restore)}, "|")
	if key == t.ruleKey {
		return t.compiled
	}
	t.ruleKey, t.compiled, t.active = key, nil, nil
	recs, err := c.Records(configsources.TweakSourceName)
	if err != nil {
		a.say("tweaks: %v", err)
		return nil
	}
	loaded := t.loadedTweaks(recs, enabled, restore)
	compiled, err := ui.CompileOverrides(overrideRules(loaded))
	if err != nil {
		a.say("tweaks: %v", err)
	}
	t.compiled = compiled
	return compiled
}

// loadedTweak is one tweak applied to the screen, with the rules it applies.
type loadedTweak struct {
	name, at string
	rules    []any
}

// loadedTweaks notes the active tweak and lists the loaded ones in load
// order (loadedAt, then name). With restore off, a tweak whose working rules
// are still those it started the session with applies its saved rules.
func (t *tweakLayer) loadedTweaks(recs []data.Record, enabled, restore bool) []loadedTweak {
	if t.startup == nil {
		t.startup = map[string]string{}
	}
	var loaded []loadedTweak
	for _, r := range recs {
		f := r.Fields
		if f[configsources.TweakActive] == true {
			t.active = map[string]any{"kind": configsources.TweakSourceName, "id": r.ID}
		}
		rules, _ := f[configsources.TweakRules].([]any)
		text, _ := json.Marshal(rules)
		if _, seen := t.startup[r.ID]; !seen {
			t.startup[r.ID] = string(text)
		}
		if !enabled || f[configsources.TweakLoaded] != true || f["disabled"] == true {
			continue
		}
		if !restore && t.startup[r.ID] == string(text) {
			rules, _ = f[configsources.TweakSavedRules].([]any)
		}
		at, _ := f[configsources.TweakLoadedAt].(string)
		loaded = append(loaded, loadedTweak{name: r.ID, at: at, rules: rules})
	}
	slices.SortStableFunc(loaded, func(x, y loadedTweak) int { return cmp.Or(cmp.Compare(x.at, y.at), cmp.Compare(x.name, y.name)) })
	return loaded
}

// overrideRules decodes the tweaks' rules in order, each labelled with its
// tweak ("tweak:<name>") unless it names its own source.
func overrideRules(loaded []loadedTweak) []ui.OverrideRule {
	var rules []ui.OverrideRule
	for _, lt := range loaded {
		for _, raw := range lt.rules {
			var rule ui.OverrideRule
			if b, err := json.Marshal(raw); err != nil || json.Unmarshal(b, &rule) != nil {
				continue
			}
			rule.Source = cmp.Or(rule.Source, tweakSourcePrefix+lt.name)
			rules = append(rules, rule)
		}
	}
	return rules
}

// applyTweaks lays the loaded tweaks over pre, the presenter's tree, and
// keeps pre for the node writer. A frame whose tree and rules are those of
// the last frame reuses its result.
func (a *App) applyTweaks(s core.State, pre ui.ViewNode) ui.ViewNode {
	t := &a.insp.tweaks
	t.mu.Lock()
	same := sameTree(t.pre, pre)
	t.pre = pre
	t.mu.Unlock()
	o := a.tweakOverrides()
	if o.Len() == 0 {
		return pre
	}
	if same && t.outHash == o.Hash() {
		return t.out
	}
	topModal := ""
	if n := len(s.Modals); n > 0 {
		topModal = s.Modals[n-1].ID
	}
	env := map[string]any{"page": s.ActivePage, "modal": map[string]any{"open": topModal != "", "id": topModal}}
	t.out, _ = o.Apply(pre, env)
	t.outHash = o.Hash()
	return t.out
}

// sameTree reports whether two trees are the same build (the memoized tree
// shares its children; a new build makes new ones).
func sameTree(x, y ui.ViewNode) bool {
	return len(x.Children) > 0 && len(x.Children) == len(y.Children) && &x.Children[0] == &y.Children[0]
}

// activeTweakRef is the tweak node writes go to: the active tweak, else the
// one the first node write creates (configsources.WorkingTweak). Node
// records serve it as their tweak property, so the draft keys on a node's
// page ($subject.tweak) act on it.
func (a *App) activeTweakRef() map[string]any {
	a.tweakOverrides()
	if ref := a.insp.tweaks.active; ref != nil {
		return ref
	}
	return map[string]any{"kind": configsources.TweakSourceName, "id": configsources.WorkingTweak}
}

// installNodeBase gives the node writer the presenter's tree, so a node
// edit is diffed against the node as built before any tweak.
func (a *App) installNodeBase(r *configsources.Registry) {
	w, ok := r.Lookup(configsources.ViewSourceName).(configsources.NodeWriter)
	if !ok {
		return
	}
	w.Base = a.nodeBase
	r.Register(configsources.ViewSourceName, w)
}

// nodeBase is node id's fields in the presenter's tree (before any tweak):
// a node's as the node noun serves them, an item's ("<node>#<i>") its row's.
func (a *App) nodeBase(id string) (map[string]any, bool) {
	t := &a.insp.tweaks
	t.mu.Lock()
	pre := t.pre
	t.mu.Unlock()
	if len(pre.Children) == 0 {
		return nil, false
	}
	nodeID, item, isItem := strings.Cut(id, "#")
	solved := a.solvedLayout()
	for _, d := range walkDrawn(&pre, a.drawn.focus) {
		if d.id != nodeID {
			continue
		}
		if !isItem {
			_, traitNames := nodeTraits(d)
			return a.nodeFields(d, solved, traitNames), true
		}
		for _, def := range a.itemDefinitions(d, solved) {
			if def.ID == nodeID+"#"+item {
				return def.Fields, true
			}
		}
		return nil, false
	}
	return nil, false
}

func boolText(b bool) string {
	if b {
		return "1"
	}
	return "0"
}
