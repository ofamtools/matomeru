package routes

import (
	"fmt"
	"regexp"
	"strings"

	"ofam.dev/matomeru/data"
)

var templateVarRe = regexp.MustCompile(`\{\{\s*([^{}]+?)\s*\}\}`)

// Expand fills a route template from a subject: {{ref}}, {{kind}}, {{id}},
// {{field.<name>}} (a reference field gives its "kind:id"),
// {{field.<name>.id}}, {{project.id}}, {{rel.<relKind>}} (the first active
// record the subject relates to by that relation kind, as "kind:id"),
// {{rel.<relKind>.id}} and {{settings.<key>}}. An unknown variable expands
// to nothing.
func Expand(tpl string, subj Subject) string {
	return templateVarRe.ReplaceAllStringFunc(tpl, func(m string) string {
		name := strings.TrimSpace(templateVarRe.FindStringSubmatch(m)[1])
		return expandVar(name, subj)
	})
}

// ExpandParams expands every value of a route's pageParams.
func ExpandParams(params map[string]string, subj Subject) map[string]string {
	if len(params) == 0 {
		return nil
	}
	out := make(map[string]string, len(params))
	for k, v := range params {
		out[k] = Expand(v, subj)
	}
	return out
}

func expandVar(name string, subj Subject) string {
	rec := subj.Rec
	plain := map[string]string{
		"ref":        data.RefText(rec.Ref()),
		"kind":       rec.Kind,
		"id":         rec.ID,
		"project.id": subj.ProjectID,
	}
	if v, ok := plain[name]; ok {
		return v
	}
	if field, ok := strings.CutPrefix(name, "field."); ok {
		return expandField(field, rec)
	}
	if rel, ok := strings.CutPrefix(name, "rel."); ok {
		return expandRel(rel, subj)
	}
	if key, ok := strings.CutPrefix(name, "settings."); ok && subj.Settings[key] != nil {
		return fmt.Sprint(subj.Settings[key])
	}
	return ""
}

func expandField(field string, rec data.Record) string {
	if name, ok := strings.CutSuffix(field, ".id"); ok {
		if ref, isRef := rec.RefField(name); isRef {
			return ref.ID
		}
	}
	if ref, isRef := rec.RefField(field); isRef {
		return data.RefText(ref)
	}
	return rec.Text(field)
}

func expandRel(rel string, subj Subject) string {
	if relKind, ok := strings.CutSuffix(rel, ".id"); ok {
		if ref, found := subj.firstRelated(relKind); found {
			return ref.ID
		}
	}
	if ref, found := subj.firstRelated(rel); found {
		return data.RefText(ref)
	}
	return ""
}
