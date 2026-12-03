package data

import (
	"testing"

	"ofam.dev/ochazuke/core"
)

// A usage scan counts the keys that hold a value (not null, "", [] or {};
// false is a value) and the record columns by their rule: starred records
// for starStatus, pins for pinned, every record for createdAt.
func TestFieldUsage(t *testing.T) {
	s := openTest(t)
	actor := core.Actor{Kind: "agent", ID: "test"}
	one, _, err := s.Create(CreateInput{Kind: "task", Fields: map[string]any{"title": "one", "zzFlag": false, "zzEmpty": "", "zzList": []any{}}}, actor)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Create(CreateInput{Kind: "task", Fields: map[string]any{"title": "two"}}, actor); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Star(one.Ref(), actor); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Pin(one.Ref(), actor); err != nil {
		t.Fatal(err)
	}
	usage, err := s.FieldUsage([]string{"task"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{"title": 2, "zzFlag": 1, "zzEmpty": 0, "zzList": 0, "starStatus": 1, "pinStatus": 1, "createdAt": 2, "archivedAt": 0}
	for name, n := range want {
		if got := usage["task"][name].Count; got != n {
			t.Errorf("task.%s used by %d records, want %d", name, got, n)
		}
	}
}
