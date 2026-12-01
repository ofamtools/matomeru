package routes

import (
	"fmt"
	"regexp"
	"strings"

	"ofam.dev/matomeru/data"
)

var templateVarRe = regexp.MustCompile(`\{\{\s*([^{}]+?)\s*\}\}`)

// Expand fills a route template from a record: {{ref}}, {{kind}}, {{id}},
// {{field.<name>}} (a reference field gives its "kind:id"),
// {{field.<name>.id}}, {{project.id}} and {{settings.<key>}}. An unknown
// variable expands to nothing.
func Expand(tpl string, rec data.Record, projectID string, settings map[string]any) string {
	return templateVarRe.ReplaceAllStringFunc(tpl, func(m string) string {
		name := strings.TrimSpace(templateVarRe.FindStringSubmatch(m)[1])
		return expandVar(name, rec, projectID, settings)
	})
}

// ExpandParams expands every value of a route's pageParams.
func ExpandParams(params map[string]string, rec data.Record, projectID string, settings map[string]any) map[string]string {
	if len(params) == 0 {
		return nil
	}
	out := make(map[string]string, len(params))
	for k, v := range params {
		out[k] = Expand(v, rec, projectID, settings)
	}
	return out
}

func expandVar(name string, rec data.Record, projectID string, settings map[string]any) string {
	plain := map[string]string{
		"ref":        data.RefText(rec.Ref()),
		"kind":       rec.Kind,
		"id":         rec.ID,
		"project.id": projectID,
	}
	if v, ok := plain[name]; ok {
		return v
	}
	if field, ok := strings.CutPrefix(name, "field."); ok {
		return expandField(field, rec)
	}
	if key, ok := strings.CutPrefix(name, "settings."); ok && settings[key] != nil {
		return fmt.Sprint(settings[key])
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
