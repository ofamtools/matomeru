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

// linkRulesFor lists schema's rules on the changed fields (nil: every rule).
func linkRulesFor(schema Schema, changed []string) []boundLinkRule {
	var out []boundLinkRule
	for _, spec := range schema.Relations {
		for _, rule := range spec.LinkFrom {
			if rule.Field != "" && (changed == nil || slices.Contains(changed, rule.Field)) {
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

// applyLinkRule relates rec to the target its field names and unrelates the
// targets this rule linked before that the field no longer names.
func (t *txn) applyLinkRule(schema Schema, rec Record, spec RelationSpec, rule LinkRule) error {
	value := linkValue(schema, rule, rec.Text(rule.Field))
	want, found, err := t.linkTarget(rec, spec, rule, value)
	if err != nil {
		return err
	}
	if !found && rule.Create && value != "" && len(spec.TargetKinds) > 0 {
		if want, err = t.createLinkTarget(rec, spec, rule, value); err != nil {
			return err
		}
		found = true
	}
	var target *core.Ref
	if found {
		target = &want
	}
	return t.syncLinkRelation(rec.Ref(), spec, LinkTag(rec.Kind, rule.Field, rule.Match), target)
}

// syncLinkRelation leaves from related to target (nil: to nothing) through
// spec's relation: it removes the relations tag derived to anything else and
// adds the one to target unless some relation to it is already there.
func (t *txn) syncLinkRelation(from core.Ref, spec RelationSpec, tag string, target *core.Ref) error {
	incoming := spec.Direction == DirectionIncoming
	dir := Outgoing
	if incoming {
		dir = Incoming
	}
	rels, err := relationsOf(t.tx, from, spec.Kind, dir)
	if err != nil {
		return err
	}
	have := false
	for _, rel := range rels {
		if target != nil && rel.Other(from) == *target {
			have = true
		} else if Text(rel.Meta[LinkMetaKey]) == tag {
			if err := t.apply(FieldChange{Ref: rel.From, Op: OpUnrelate, Old: rel}); err != nil {
				return err
			}
		}
	}
	if target == nil || have {
		return nil
	}
	rel := Relation{From: from, Kind: spec.Kind, To: *target, Meta: map[string]any{LinkMetaKey: tag}}
	if incoming {
		rel.From, rel.To = *target, from
	}
	return t.apply(FieldChange{Ref: rel.From, Op: OpRelate, New: rel})
}

// linkValue is the field's text, cleaned as a path when the field is a path
// or the rule compares paths.
func linkValue(schema Schema, rule LinkRule, raw string) string {
	v := strings.TrimSpace(raw)
	if v == "" {
		return ""
	}
	if f, ok := schema.Field(rule.Field); (ok && f.Type == core.ParamPath) || rule.Mode == LinkModeWithin {
		return cleanLinkPath(v)
	}
	return v
}

func cleanLinkPath(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			p = filepath.Join(home, strings.TrimPrefix(strings.TrimPrefix(p, "~"), "/"))
		}
	}
	return filepath.Clean(p)
}

// linkTarget finds the record of the spec's target kinds that value names:
// an unarchived one first, then an archived one. Within mode picks the
// deepest path.
func (t *txn) linkTarget(rec Record, spec RelationSpec, rule LinkRule, value string) (core.Ref, bool, error) {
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
			if c.Ref() != rec.Ref() {
				pick.offer(c, linkMatchLen(rule, c, value))
			}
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
// own link rules run as part of its create.
func (t *txn) createLinkTarget(rec Record, spec RelationSpec, rule LinkRule, value string) (core.Ref, error) {
	kind := spec.TargetKinds[0]
	fields := map[string]any{}
	for k, v := range rule.Values {
		fields[k] = v
	}
	for to, from := range rule.Copy {
		if v, ok := rec.Value(from); ok && v != nil && Text(v) != "" {
			fields[to] = v
		}
	}
	ref := core.Ref{Kind: kind, ID: newID()}
	if rule.Match == "id" {
		ref.ID = value
	} else {
		fields[rule.Match] = value
	}
	t.linkDepth++
	defer func() { t.linkDepth-- }()
	return ref, t.createRecord(ref, CreateInput{Kind: kind, ID: ref.ID, Fields: fields}, t.actor)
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
