package data

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"ofam.dev/ochazuke/core"
)

// linkValue is one identifier a record's field names, with the named groups
// of the rule's Extract expression that matched it.
type linkValue struct {
	text     string
	captures map[string]string
}

// linkValues are the identifiers the field's text names: the cleaned text
// itself, or every match of the rule's Extract expression.
func linkValues(schema Schema, rule LinkRule, raw string) []linkValue {
	v := strings.TrimSpace(raw)
	if v == "" {
		return nil
	}
	if rule.Extract == "" {
		if f, ok := schema.Field(rule.Field); (ok && f.Type == core.ParamPath) || rule.Mode == LinkModeWithin {
			v = cleanLinkPath(v)
		}
		return []linkValue{{text: v}}
	}
	re := linkExtractRe(rule.Extract)
	if re == nil {
		return nil
	}
	var out []linkValue
	seen := map[string]bool{}
	for _, m := range re.FindAllStringSubmatch(v, -1) {
		if seen[m[0]] {
			continue
		}
		seen[m[0]] = true
		lv := linkValue{text: m[0], captures: map[string]string{}}
		for i, name := range re.SubexpNames() {
			if name != "" && i < len(m) {
				lv.captures[name] = m[i]
			}
		}
		out = append(out, lv)
	}
	return out
}

// linkExtractRes caches compiled Extract expressions (nil: does not compile).
var linkExtractRes sync.Map

func linkExtractRe(expr string) *regexp.Regexp {
	if re, ok := linkExtractRes.Load(expr); ok {
		return re.(*regexp.Regexp)
	}
	re, err := regexp.Compile(expr)
	if err != nil {
		re = nil
	}
	linkExtractRes.Store(expr, re)
	return re
}

// captureValue is a captured text as the target field's type holds it.
func captureValue(f FieldSpec, text string) any {
	switch f.Type {
	case core.ParamInt:
		if n, err := strconv.Atoi(text); err == nil {
			return n
		}
	case core.ParamBool:
		if b, err := strconv.ParseBool(text); err == nil {
			return b
		}
	}
	return text
}

// scopeChanged reports whether one of the changed fields derives the scope
// relation kind (so a rule scoped by it runs again).
func scopeChanged(schema Schema, scope string, changed []string) bool {
	if scope == "" {
		return false
	}
	for _, spec := range schema.Relations {
		if spec.Kind != scope {
			continue
		}
		for _, rule := range spec.LinkFrom {
			if slices.Contains(changed, rule.Field) {
				return true
			}
		}
	}
	return false
}

// linkScope is the set of records ref relates to through the rule's scope
// relation kind (outgoing), each led on through ScopeVia to the record that
// stands for it; nil when the rule has no scope.
func (t *txn) linkScope(ref core.Ref, rule LinkRule) (map[core.Ref]bool, error) {
	if rule.Scope == "" {
		return nil, nil
	}
	direct, err := t.relatedSet(ref, rule.Scope)
	if err != nil || rule.ScopeVia == "" {
		return direct, err
	}
	out := map[core.Ref]bool{}
	for target := range direct {
		via, err := t.relatedSet(target, rule.ScopeVia)
		if err != nil {
			return nil, err
		}
		if len(via) == 0 {
			via = map[core.Ref]bool{target: true}
		}
		for r := range via {
			out[r] = true
		}
	}
	return out, nil
}

// relatedSet is the set of records ref relates to through kind (outgoing).
func (t *txn) relatedSet(ref core.Ref, kind string) (map[core.Ref]bool, error) {
	rels, err := relationsOf(t.tx, ref, kind, Outgoing)
	if err != nil {
		return nil, err
	}
	out := map[core.Ref]bool{}
	for _, rel := range rels {
		out[rel.To] = true
	}
	return out, nil
}

// inLinkScope reports whether candidate shares the scope: it relates to one
// of the scope's records, or both relate to none.
func (t *txn) inLinkScope(candidate core.Ref, rule LinkRule, want map[core.Ref]bool) (bool, error) {
	have, err := t.linkScope(candidate, rule)
	if err != nil {
		return false, err
	}
	if len(want) == 0 {
		return len(have) == 0, nil
	}
	for ref := range have {
		if want[ref] {
			return true, nil
		}
	}
	return false, nil
}

// joinLinkScope relates a created target to the scope records it does not
// relate to yet, marked with the rule that created it.
func (t *txn) joinLinkScope(ref core.Ref, scope string, want map[core.Ref]bool, tag string) error {
	if scope == "" || len(want) == 0 {
		return nil
	}
	have, err := t.relatedSet(ref, scope)
	if err != nil {
		return err
	}
	for _, target := range sortedRefs(want) {
		if have[target] {
			continue
		}
		rel := Relation{From: ref, Kind: scope, To: target, Meta: map[string]any{LinkMetaKey: tag}}
		if err := t.apply(FieldChange{Ref: ref, Op: OpRelate, New: rel}); err != nil {
			return err
		}
	}
	return nil
}

// sortedRefs lists a set of refs in a stable order.
func sortedRefs(set map[core.Ref]bool) []core.Ref {
	out := make([]core.Ref, 0, len(set))
	for ref := range set {
		out = append(out, ref)
	}
	slices.SortFunc(out, func(a, b core.Ref) int { return strings.Compare(a.Kind+"/"+a.ID, b.Kind+"/"+b.ID) })
	return out
}
