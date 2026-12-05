package routes

import (
	"testing"
	"time"

	"ofam.dev/ochazuke/core"
)

// A step arg reads any property of the subject ("$subject.<property>"), of
// the record a ref-valued arg names ("$args.<name>.<property>"), and the
// time ("$now"); a step's target names the record it acts on.
func TestStepArgsSubjectProperty(t *testing.T) {
	Now = func() time.Time { return time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC) }
	defer func() { Now = time.Now }()
	records := map[core.Ref]map[string]any{
		{Kind: "ui.tweak", ID: "mine"}:  {"rules": []any{"r1"}, "savedRules": []any{}},
		{Kind: "ui.tweak", ID: "other"}: {"rules": []any{"r2"}},
	}
	props := func(ref core.Ref, prop string) (any, bool) {
		v, ok := records[ref][prop]
		return v, ok
	}
	subject := &core.Ref{Kind: "ui.tweak", ID: "mine"}
	step := VerbStep{Verb: "record.prop.set", Target: "$args.tweak", Args: map[string]any{
		"value": "$subject.rules", "other": "$args.tweak.rules", "at": "$now", "missing": "$subject.nope",
	}}
	call := map[string]any{"tweak": "ui.tweak:other"}
	got := StepArgsWith(step, nil, call, subject, props)
	if v, _ := got["value"].([]any); len(v) != 1 || v[0] != "r1" {
		t.Errorf("$subject.rules = %v", got["value"])
	}
	if v, _ := got["other"].([]any); len(v) != 1 || v[0] != "r2" {
		t.Errorf("$args.tweak.rules = %v", got["other"])
	}
	if got["at"] != "2026-12-05T09:00:00Z" || got["missing"] != "" {
		t.Errorf("$now = %v, $subject.nope = %v", got["at"], got["missing"])
	}
	if ref, ok := StepTarget(step, nil, call, subject, props); !ok || ref != (core.Ref{Kind: "ui.tweak", ID: "other"}) {
		t.Errorf("step target = %v %v", ref, ok)
	}
	// A declared param's default reads the same names.
	params := []core.ParamSpec{{Name: "tweak", Default: "$subject"}}
	if d := WithDefaultsWith(params, nil, nil, subject, props); d["tweak"].(map[string]any)["id"] != "mine" {
		t.Errorf("default tweak = %v", d["tweak"])
	}
}
