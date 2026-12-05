package configsources

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"ofam.dev/matomeru/internal/config"
)

// ViewSourceName is the record source of the node noun: every element drawn
// on screen, served from the last built view tree.
const ViewSourceName = "registry:view"

// NodeTweakedFields is the node field listing the paths the active tweak
// sets on the node; clearing it resets the node to the presenter's output.
const NodeTweakedFields = "tweakedFields"

// TweakTargetSetting picks what a node write's rule matches: node (this
// element only), scope (every node with its scope) or kind (every node of
// its kind).
const TweakTargetSetting = "tweak.defaultTarget"

// Values of TweakTargetSetting.
const (
	TweakTargetNode  = "node"
	TweakTargetScope = "scope"
	TweakTargetKind  = "kind"
)

// Keys of an override rule (ochazuke ui.OverrideRule as JSON).
const (
	ruleID    = "id"
	ruleWhen  = "when"
	ruleSet   = "set"
	ruleUnset = "unset"
)

// NodeWriter is the record writer of the node noun: a write to a node record
// becomes paths of one override rule in the active tweak (tweaks.json), so
// every edit of a screen element is an ordinary, undoable source write. It
// never writes the store, so it is safe inside the store's own write.
//
// A field set to a value equal to the presenter's (Base) drops that path; an
// object field (props, facts, box) is diffed against the presenter's value,
// so only changed paths are written; a "a.b.c" field writes that one path;
// a field set to null removes it from the node's JSON; unsetting a field (a
// clear) resets it, removing every rule path under it. Setting
// tweakedFields keeps only the paths it lists (clearing it resets the node).
type NodeWriter struct {
	Tweaks Collection
	// Target returns TweakTargetSetting's value; nil reads it from
	// SettingsPath, else from Defaults (TweakTargetNode when neither has it).
	Target func() string
	// SettingsPath is the user's settings.json.
	SettingsPath string
	// Defaults returns a setting's bundled default (the caller's settings
	// catalog, defaults/settings); see Registry.WithSettingDefaults.
	Defaults func(name string) any
	// Base returns the node's fields as the presenter builds them, before
	// any tweak (nil, or not found: no fields, so every value is a change).
	Base func(id string) (map[string]any, bool)
	Now  func() time.Time
}

// NewNodeWriter is the node writer over the config directory dir: the
// tweaks collection there, and the target setting from settings.json.
func NewNodeWriter(dir string, now func() time.Time) NodeWriter {
	return NodeWriter{Tweaks: tweakCollection(dir, now), SettingsPath: config.SettingsPath(dir), Now: now}
}

// target is TweakTargetSetting's value: Target, else settings.json, else
// the bundled default the caller gave.
func (w NodeWriter) target() string {
	if w.Target != nil {
		return w.Target()
	}
	s := map[string]any{}
	if w.SettingsPath != "" && config.ReadJSONC(w.SettingsPath, &s) == nil {
		if v, ok := s[TweakTargetSetting].(string); ok && v != "" {
			return v
		}
	}
	if w.Defaults != nil {
		if v, ok := w.Defaults(TweakTargetSetting).(string); ok && v != "" {
			return v
		}
	}
	return TweakTargetNode
}

// ArchiveField keeps a node's archive on the store's shadow.
func (NodeWriter) ArchiveField(string) string { return "" }

// Current serves id's presenter fields with the active tweak's rule laid
// over them, and owns the rule's paths: each top-level field the rule
// touches (with its effective value), each dotted path as written, and
// tweakedFields. Any id is served: a rule may name a node not drawn yet.
func (w NodeWriter) Current(_, id string) (map[string]any, map[string]any, bool, error) {
	base := w.base(id)
	_, entry, err := w.active()
	if err != nil {
		return nil, nil, false, err
	}
	_, rule := findRule(rulesOf(entry), w.ruleKey(id, base))
	owned := ownedOf(base, rule)
	served := deepClone(base)
	for k, v := range owned {
		if !strings.Contains(k, ".") {
			served[k] = v
		}
	}
	if _, ok := served[NodeTweakedFields]; !ok {
		served[NodeTweakedFields] = []any{}
	}
	return served, owned, true, nil
}

// Write turns each changed field into paths of id's rule in the active
// tweak; with no active tweak it creates WorkingTweak, makes it active and
// loads it.
func (w NodeWriter) Write(_, id string, set map[string]any, unset []string) error {
	base := w.base(id)
	name, entry, err := w.active()
	if err != nil {
		return err
	}
	fields := map[string]any{}
	if name == "" {
		name = WorkingTweak
		_, entry, _, err = w.Tweaks.Current(TweakSourceName, name)
		if err != nil {
			return err
		}
		fields[TweakActive] = true
		if entry == nil || entry[TweakLoaded] != true {
			fields[TweakLoaded] = true
			fields[TweakLoadedAt] = now(w.Now).UTC().Format(time.RFC3339Nano)
		}
	}
	rules := rulesOf(entry)
	key := w.ruleKey(id, base)
	i, rule := findRule(rules, key)
	if rule == nil {
		rule = key.rule()
	}
	rule = deepClone(rule)
	for _, k := range slices.Sorted(maps.Keys(set)) {
		if k != NodeTweakedFields && k != "id" {
			writePath(rule, base, k, set[k])
		}
	}
	for _, k := range unset {
		if k == NodeTweakedFields {
			rule[ruleSet], rule[ruleUnset] = nil, nil
			continue
		}
		dropPaths(rule, k)
	}
	if keep, ok := set[NodeTweakedFields]; ok {
		keepPaths(rule, keep)
	}
	empty := len(setOf(rule)) == 0 && len(unsetOf(rule)) == 0
	switch {
	case i >= 0 && empty:
		rules = slices.Delete(rules, i, i+1)
	case i >= 0:
		rules[i] = tidyRule(rule)
	case !empty:
		rules = append(rules, tidyRule(rule))
	}
	out := make([]any, len(rules))
	for j, r := range rules {
		out[j] = r
	}
	fields[TweakRules] = out
	return w.Tweaks.Write(TweakSourceName, name, fields, nil)
}

func (w NodeWriter) base(id string) map[string]any {
	if w.Base != nil {
		if b, ok := w.Base(id); ok && b != nil {
			return b
		}
	}
	return map[string]any{}
}

// active returns the active tweak's name and its entry ("" and nil when no
// tweak is active).
func (w NodeWriter) active() (string, map[string]any, error) {
	file, err := w.Tweaks.readFile()
	if err != nil {
		return "", nil, err
	}
	name := w.Tweaks.defaultID(file)
	if name == "" {
		return "", nil, nil
	}
	return name, entryOf(w.Tweaks.foldedEntries(file), name), nil
}

// ruleKey is what a rule written for node id matches: the node's id, or a
// when over its scope or kind (TweakTargetSetting). An item that shows a
// record is matched by the record it shows, so the rule follows the row
// when the list is sorted or filtered.
type ruleKey struct{ id, when string }

func (k ruleKey) rule() map[string]any {
	r := map[string]any{}
	if k.id != "" {
		r[ruleID] = k.id
	}
	if k.when != "" {
		r[ruleWhen] = k.when
	}
	return r
}

func (w NodeWriter) ruleKey(id string, base map[string]any) ruleKey {
	switch w.target() {
	case TweakTargetScope:
		if s, _ := base["scope"].(string); s != "" {
			return ruleKey{when: fmt.Sprintf("node.scope == %q", s)}
		}
	case TweakTargetKind:
		if k, _ := base["kind"].(string); k != "" {
			return ruleKey{when: fmt.Sprintf("node.kind == %q", k)}
		}
	}
	if ref, _ := base["ref"].(map[string]any); strings.Contains(id, "#") && ref != nil {
		if rk, _ := ref["kind"].(string); rk != "" {
			if rid, _ := ref["id"].(string); rid != "" {
				return ruleKey{when: fmt.Sprintf("node.ref.kind == %q && node.ref.id == %q", rk, rid)}
			}
		}
	}
	return ruleKey{id: id}
}

func rulesOf(entry map[string]any) []map[string]any {
	list, _ := entry[TweakRules].([]any)
	out := make([]map[string]any, 0, len(list))
	for _, v := range list {
		if m, ok := v.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func findRule(rules []map[string]any, key ruleKey) (int, map[string]any) {
	for i, r := range rules {
		id, _ := r[ruleID].(string)
		when, _ := r[ruleWhen].(string)
		if id == key.id && when == key.when {
			return i, r
		}
	}
	return -1, nil
}

func setOf(rule map[string]any) map[string]any {
	m, _ := rule[ruleSet].(map[string]any)
	return m
}

func unsetOf(rule map[string]any) []string {
	var out []string
	switch x := rule[ruleUnset].(type) {
	case []any:
		for _, v := range x {
			if s, ok := v.(string); ok {
				out = append(out, s)
			}
		}
	case []string:
		out = append(out, x...)
	}
	return out
}

// tidyRule drops an empty set or unset.
func tidyRule(rule map[string]any) map[string]any {
	if len(setOf(rule)) == 0 {
		delete(rule, ruleSet)
	}
	if u := unsetOf(rule); len(u) == 0 {
		delete(rule, ruleUnset)
	} else {
		list := make([]any, len(u))
		for i, s := range u {
			list[i] = s
		}
		rule[ruleUnset] = list
	}
	return rule
}

// under reports whether path is field or a path inside it.
func under(path, field string) bool {
	return path == field || strings.HasPrefix(path, field+".")
}

// dropPaths removes every set and unset path of rule at or under field.
func dropPaths(rule map[string]any, field string) {
	set := maps.Clone(setOf(rule))
	for p := range set {
		if under(p, field) {
			delete(set, p)
		}
	}
	rule[ruleSet] = set
	rule[ruleUnset] = stringsAny(slices.DeleteFunc(unsetOf(rule), func(p string) bool { return under(p, field) }))
}

// keepPaths keeps only the rule paths listed in keep.
func keepPaths(rule map[string]any, keep any) {
	listed := map[string]bool{}
	if list, ok := keep.([]any); ok {
		for _, v := range list {
			if s, ok := v.(string); ok {
				listed[s] = true
			}
		}
	}
	for _, p := range rulePaths(rule) {
		if !listed[p] {
			dropPaths(rule, p)
		}
	}
}

// writePath writes field k with value v into rule, against base: paths
// equal to the presenter's are dropped, an object is diffed key by key.
func writePath(rule, base map[string]any, k string, v any) {
	dropPaths(rule, k)
	set := maps.Clone(setOf(rule))
	if set == nil {
		set = map[string]any{}
	}
	unset := unsetOf(rule)
	bv, inBase := getPath(base, k)
	var diff func(prefix string, b, n any, hadB bool)
	diff = func(prefix string, b, n any, hadB bool) {
		nm, nIsMap := n.(map[string]any)
		bm, bIsMap := b.(map[string]any)
		switch {
		case n == nil:
			if hadB {
				unset = append(unset, prefix)
			}
		case nIsMap && (bIsMap || !hadB):
			for _, key := range slices.Sorted(maps.Keys(nm)) {
				sub, had := bm[key]
				diff(prefix+"."+key, sub, nm[key], had)
			}
			for _, key := range slices.Sorted(maps.Keys(bm)) {
				if _, kept := nm[key]; !kept {
					unset = append(unset, prefix+"."+key)
				}
			}
			if len(nm) == 0 && !hadB {
				set[prefix] = map[string]any{}
			}
		case hadB && equalJSON(b, n):
		default:
			set[prefix] = n
		}
	}
	diff(k, bv, v, inBase)
	rule[ruleSet] = set
	rule[ruleUnset] = stringsAny(unset)
}

// rulePaths lists every path rule sets or unsets, sorted.
func rulePaths(rule map[string]any) []string {
	paths := slices.Collect(maps.Keys(setOf(rule)))
	paths = append(paths, unsetOf(rule)...)
	slices.Sort(paths)
	return slices.Compact(paths)
}

// ownedOf is what rule holds for a node: each set path as written, each
// top-level field it touches with its effective value (base with the
// rule's paths applied), and tweakedFields.
func ownedOf(base, rule map[string]any) map[string]any {
	owned := map[string]any{}
	paths := rulePaths(rule)
	if len(paths) == 0 {
		return owned
	}
	effective := deepClone(base)
	set := setOf(rule)
	for _, p := range slices.Sorted(maps.Keys(set)) {
		v := set[p]
		if m, ok := v.(map[string]any); ok {
			v = deepClone(m)
		}
		setPath(effective, p, v)
		if strings.Contains(p, ".") {
			owned[p] = set[p]
		}
	}
	for _, p := range unsetOf(rule) {
		deletePath(effective, p)
	}
	for _, p := range paths {
		top, _, _ := strings.Cut(p, ".")
		v, ok := effective[top]
		if !ok {
			v = nil // removed from the node's JSON
		}
		owned[top] = v
	}
	owned[NodeTweakedFields] = stringsAny(paths)
	return owned
}

func getPath(m map[string]any, path string) (any, bool) {
	var cur any = m
	for _, seg := range strings.Split(path, ".") {
		cm, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		if cur, ok = cm[seg]; !ok {
			return nil, false
		}
	}
	return cur, true
}

func setPath(m map[string]any, path string, v any) {
	segs := strings.Split(path, ".")
	cur := m
	for _, seg := range segs[:len(segs)-1] {
		next, ok := cur[seg].(map[string]any)
		if !ok {
			next = map[string]any{}
			cur[seg] = next
		}
		cur = next
	}
	cur[segs[len(segs)-1]] = v
}

func deletePath(m map[string]any, path string) {
	segs := strings.Split(path, ".")
	cur := m
	for _, seg := range segs[:len(segs)-1] {
		next, ok := cur[seg].(map[string]any)
		if !ok {
			return
		}
		cur = next
	}
	delete(cur, segs[len(segs)-1])
}

// deepClone copies m and every map inside it.
func deepClone(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		if sub, ok := v.(map[string]any); ok {
			v = deepClone(sub)
		}
		out[k] = v
	}
	return out
}

func stringsAny(ss []string) []any {
	out := make([]any, len(ss))
	for i, s := range ss {
		out[i] = s
	}
	return out
}
