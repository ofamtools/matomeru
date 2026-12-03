package data

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"ofam.dev/ochazuke/core"
)

// LinkRule declares, on a noun's RelationSpec, how a record's own field
// identifies the record at the other end of that relation. The store keeps
// the relation in step with the field: on create and on every patch of the
// field it relates the record to the matching target (creating the target
// when Create is set and none matches) and unrelates the target an earlier
// value of the field linked. Rules are data in the noun files; the engine
// below knows no noun.
type LinkRule struct {
	// Field is the source record's field holding the identifier.
	Field string `json:"field"`
	// Match is the field of a target kind the value is compared with
	// (path, name, url, id...). "id" compares with the record ID.
	Match string `json:"match"`
	// Mode is how the value compares: "equal" (default) or "within" (the
	// value is the target's path or a path under it; the deepest target wins).
	Mode string `json:"mode,omitempty"`
	// Create makes a record of the relation's first target kind, with Match
	// set to the value, when no target matches.
	Create bool `json:"create,omitempty"`
	// Copy names the created target's fields filled from the source record's
	// fields (target field: source field), on create only.
	Copy map[string]string `json:"copy,omitempty"`
	// Values are fixed fields of a created target.
	Values map[string]any `json:"values,omitempty"`
	// Extract, when set, is a regular expression run over the field's text:
	// each match (the whole match) is one value, so a field that names
	// several things (a note body with three PR URLs) links to each. Named
	// groups fill the same-named fields of a created target.
	Extract string `json:"extract,omitempty"`
	// Scope names a relation kind the record and the target share a record
	// through (outgoing from both): a branch name matches only a branch of
	// the same repo. A record with no such relation matches only targets
	// with none. A created target is related to the record's scope records.
	Scope string `json:"scope,omitempty"`
	// ScopeVia names a relation kind a scope record may lead on through
	// (outgoing) to the record that stands for it: a repo record of a
	// worktree folder leads (worktreeOf) to the main repo, so a lane naming
	// the folder shares the main repo's branches. Scopes compare after it.
	ScopeVia string `json:"scopeVia,omitempty"`
}

// Link rule modes.
const (
	LinkModeEqual  = "equal"
	LinkModeWithin = "within"
)

// LinkMetaKey is the relation meta key a derived relation carries: the rule
// that made it ("<kind>.<field>:<match>"). Only relations with that mark are removed
// when the field changes; a relation a person made by hand stays.
const LinkMetaKey = "derivedBy"

// linkDepthMax bounds how many created targets deep one write follows rules
// (a lane creates a worktree, whose rules link it to its repo).
const linkDepthMax = 4

// SetAutoLink turns the evaluation of link rules on record create and patch
// on (the default) or off. DeriveLinks runs the rules either way.
func (s *Store) SetAutoLink(on bool) { s.autoLinkOff.Store(!on) }

// AutoLink reports whether link rules run on record create and patch.
func (s *Store) AutoLink() bool { return !s.autoLinkOff.Load() }

// LinkTag is the derivedBy mark of kind's rule on field matching match.
func LinkTag(kind, field, match string) string { return kind + "." + field + ":" + match }

// HasLinkRules reports whether schema declares any link rule.
func (s Schema) HasLinkRules() bool {
	for _, spec := range s.Relations {
		if len(spec.LinkFrom) > 0 {
			return true
		}
	}
	return false
}

// boundLinkRule is one link rule with the relation it derives.
type boundLinkRule struct {
	spec RelationSpec
	rule LinkRule
}

// linkRulesFor lists schema's rules on the changed fields (nil: every rule),
// with the rules whose scope relation one of those fields derives.
func linkRulesFor(schema Schema, changed []string) []boundLinkRule {
	var out []boundLinkRule
	for _, spec := range schema.Relations {
		for _, rule := range spec.LinkFrom {
			if rule.Field != "" && (changed == nil || slices.Contains(changed, rule.Field) || scopeChanged(schema, rule.Scope, changed)) {
				out = append(out, boundLinkRule{spec, rule})
			}
		}
	}
	return out
}

// deriveLinks evaluates ref's link rules inside the write. changed names the
// fields just written (nil evaluates every rule).
func (t *txn) deriveLinks(ref core.Ref, changed []string) error {
	if (!t.forceLinks && t.s.autoLinkOff.Load()) || t.linkDepth >= linkDepthMax {
		return nil
	}
	schema, ok := t.s.reg.Get(ref.Kind)
	if !ok {
		return nil
	}
	rules := linkRulesFor(schema, changed)
	if len(rules) == 0 {
		return nil
	}
	rec, err := t.s.loadRecord(t.tx, ref)
	if err != nil {
		return err
	}
	for _, b := range rules {
		if err := t.applyLinkRule(schema, *rec, b.spec, b.rule); err != nil {
			return err
		}
	}
	return nil
}

// applyLinkRule relates rec to the targets its field names and unrelates the
// targets this rule linked before that the field no longer names.
func (t *txn) applyLinkRule(schema Schema, rec Record, spec RelationSpec, rule LinkRule) error {
	scope, err := t.linkScope(rec.Ref(), rule)
	if err != nil {
		return err
	}
	var targets []core.Ref
	for _, v := range linkValues(schema, rule, rec.Text(rule.Field)) {
		want, found, err := t.linkTarget(rec, spec, rule, v.text, scope)
		if err != nil {
			return err
		}
		if !found && rule.Create && len(spec.TargetKinds) > 0 {
			if want, err = t.createLinkTarget(rec, spec, rule, v, scope); err != nil {
				return err
			}
			found = true
		}
		if found && !slices.Contains(targets, want) {
			targets = append(targets, want)
		}
	}
	return t.syncLinkRelation(rec.Ref(), spec, LinkTag(rec.Kind, rule.Field, rule.Match), targets)
}

// syncLinkRelation leaves from related to targets (none: to nothing) through
// spec's relation: it removes the relations tag derived to anything else and
// adds one to each target unless some relation to it is already there.
func (t *txn) syncLinkRelation(from core.Ref, spec RelationSpec, tag string, targets []core.Ref) error {
	incoming := spec.Direction == DirectionIncoming
	dir := Outgoing
	if incoming {
		dir = Incoming
	}
	rels, err := relationsOf(t.tx, from, spec.Kind, dir)
	if err != nil {
		return err
	}
	have := map[core.Ref]bool{}
	for _, rel := range rels {
		other := rel.Other(from)
		if slices.Contains(targets, other) {
			have[other] = true
		} else if Text(rel.Meta[LinkMetaKey]) == tag {
			if err := t.apply(FieldChange{Ref: rel.From, Op: OpUnrelate, Old: rel}); err != nil {
				return err
			}
		}
	}
	for _, target := range targets {
		if have[target] {
			continue
		}
		rel := Relation{From: from, Kind: spec.Kind, To: target, Meta: map[string]any{LinkMetaKey: tag}}
		if incoming {
			rel.From, rel.To = target, from
		}
		if err := t.apply(FieldChange{Ref: rel.From, Op: OpRelate, New: rel}); err != nil {
			return err
		}
	}
	return nil
}

func cleanLinkPath(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			p = filepath.Join(home, strings.TrimPrefix(strings.TrimPrefix(p, "~"), "/"))
		}
	}
	return filepath.Clean(p)
}

// linkTarget finds the record of the spec's target kinds that value names
// (in the record's scope, when the rule has one): an unarchived one first,
// then an archived one. Within mode picks the deepest path.
func (t *txn) linkTarget(rec Record, spec RelationSpec, rule LinkRule, value string, scope map[core.Ref]bool) (core.Ref, bool, error) {
	if value == "" || rule.Match == "" {
		return core.Ref{}, false, nil
	}
	var pick linkPick
	for _, kind := range spec.TargetKinds {
		cands, err := recordsOfKind(t.tx, kind)
		if err != nil {
			return core.Ref{}, false, err
		}
		for _, c := range cands {
			if c.Ref() == rec.Ref() {
				continue
			}
			n := linkMatchLen(rule, c, value)
			if n >= 0 && rule.Scope != "" {
				if ok, err := t.inLinkScope(c.Ref(), rule, scope); err != nil {
					return core.Ref{}, false, err
				} else if !ok {
					continue
				}
			}
			pick.offer(c, n)
		}
	}
	if pick.best == nil {
		return core.Ref{}, false, nil
	}
	return pick.best.Ref(), true, nil
}

// linkPick keeps the best matching candidate: unarchived before archived,
// then the longest match.
type linkPick struct {
	best *Record
	n    int
}

func (p *linkPick) offer(c Record, n int) {
	if n < 0 {
		return
	}
	if p.best == nil || (p.best.IsArchived() && !c.IsArchived()) || (p.best.IsArchived() == c.IsArchived() && n > p.n) {
		p.best, p.n = &c, n
	}
}

// linkMatchLen is how specifically candidate c matches value: -1 for no
// match, else the length of the matched target value.
func linkMatchLen(rule LinkRule, c Record, value string) int {
	target := c.ID
	if rule.Match != "id" {
		if list, ok := c.Value(rule.Match); ok {
			if items, isList := list.([]any); isList {
				return linkListMatchLen(rule, items, value)
			}
		}
		target = strings.TrimSpace(c.Text(rule.Match))
	}
	if target == "" {
		return -1
	}
	if rule.Mode == LinkModeWithin {
		target = cleanLinkPath(target)
		if value == target || strings.HasPrefix(value, strings.TrimSuffix(target, string(filepath.Separator))+string(filepath.Separator)) {
			return len(target)
		}
		return -1
	}
	if target == value || (filepath.IsAbs(target) && cleanLinkPath(target) == value) {
		return len(target)
	}
	return -1
}

// linkListMatchLen matches value against each item of a list field (a
// model's aliases): the longest matching item wins.
func linkListMatchLen(rule LinkRule, items []any, value string) int {
	best := -1
	for _, item := range items {
		single := Record{Fields: map[string]any{rule.Match: item}}
		if n := linkMatchLen(rule, single, value); n > best {
			best = n
		}
	}
	return best
}

// createLinkTarget makes the record the rule names when none exists yet. Its
// own link rules run as part of its create; it then joins the record's scope.
func (t *txn) createLinkTarget(rec Record, spec RelationSpec, rule LinkRule, v linkValue, scope map[core.Ref]bool) (core.Ref, error) {
	kind := spec.TargetKinds[0]
	fields := map[string]any{}
	for k, val := range rule.Values {
		fields[k] = val
	}
	if target, ok := t.s.reg.Get(kind); ok {
		for name, text := range v.captures {
			if f, ok := target.Field(name); ok && text != "" {
				fields[name] = captureValue(f, text)
			}
		}
	}
	for to, from := range rule.Copy {
		if val, ok := rec.Value(from); ok && val != nil && Text(val) != "" {
			fields[to] = val
		}
	}
	ref := core.Ref{Kind: kind, ID: newID()}
	if rule.Match == "id" {
		ref.ID = v.text
	} else {
		fields[rule.Match] = v.text
	}
	t.linkDepth++
	defer func() { t.linkDepth-- }()
	if err := t.createRecord(ref, CreateInput{Kind: kind, ID: ref.ID, Fields: fields}, t.actor); err != nil {
		return ref, err
	}
	return ref, t.joinLinkScope(ref, rule.Scope, scope, LinkTag(rec.Kind, rule.Field, rule.Match))
}

// recordsOfKind reads every stored record of kind inside q, archived too.
func recordsOfKind(q querier, kind string) ([]Record, error) {
	rows, err := q.Query("SELECT "+recordCols+" FROM records WHERE kind = ? ORDER BY created_at, seq", kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Record
	for rows.Next() {
		rec, err := scanRecord(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}
