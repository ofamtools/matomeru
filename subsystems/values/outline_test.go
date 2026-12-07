package values

import (
	"slices"
	"testing"
)

func outlineRef(id string) Ref { return Ref{Kind: "example", ID: id} }

func outlineRecord(id, parent string, order any) Record {
	fields := Map{"rank": order}
	if parent != "" {
		fields["above"] = outlineRef(parent)
	}
	return NewRecord(outlineRef(id), Schema{}, fields, nil, nil)
}

func outlineIDs(o Outline) []string {
	var ids []string
	for _, rec := range o.Visible().Items() {
		ids = append(ids, rec.Ref().ID)
	}
	return ids
}

func TestOutlinePreservesRecordsWithMissingOrCyclicParents(t *testing.T) {
	set := NewRecordSet([]Record{
		outlineRecord("b", "c", nil),
		outlineRecord("c", "b", nil),
		outlineRecord("orphan", "absent", nil),
		outlineRecord("first", "", int64(2)),
		outlineRecord("second", "", float64(10)),
	}, nil)
	outline := NewOutline(set, "above", "rank")
	want := []string{"first", "second", "b", "c", "orphan"}
	if got := outlineIDs(outline); !slices.Equal(got, want) {
		t.Fatalf("visible order = %v, want %v", got, want)
	}
	if got := outline.Parent(outlineRef("c")); got != outlineRef("b") {
		t.Errorf("projected parent of c = %v, want b", got)
	}
	if changes := outline.Plan(outlineRef("c"), "promote"); len(changes) != 0 {
		t.Errorf("promotion into an existing cycle generated patches: %v", changes)
	}
}

func TestOutlineSnapshotsKeepFoldAndFocusStateAcrossReloads(t *testing.T) {
	set := NewRecordSet([]Record{
		outlineRecord("root", "", 1),
		outlineRecord("child", "root", 1),
		outlineRecord("leaf", "child", 1),
		outlineRecord("other", "", 2),
	}, nil)
	open := NewOutline(set, "above", "rank")
	closed := open.Fold(Ref{}, "closeAll")
	focused := closed.Focus(outlineRef("child"))
	if got := outlineIDs(open); !slices.Equal(got, []string{"root", "child", "leaf", "other"}) {
		t.Errorf("original snapshot changed: %v", got)
	}
	if got := outlineIDs(closed); !slices.Equal(got, []string{"root", "other"}) {
		t.Errorf("closed snapshot changed: %v", got)
	}
	focused = focused.WithRecords(set)
	if got := outlineIDs(focused); !slices.Equal(got, []string{"child", "leaf"}) {
		t.Fatalf("focused reload = %v, want [child leaf]", got)
	}
	if depth := focused.Depth(outlineRef("leaf")); depth != 1 {
		t.Errorf("focused leaf depth = %d, want 1", depth)
	}
	if parent := focused.Parent(outlineRef("child")); !parent.IsZero() {
		t.Errorf("focused root parent = %v, want zero", parent)
	}
	restored := focused.Focus(Ref{}).Fold(outlineRef("root"), "open")
	if got := outlineIDs(restored); !slices.Equal(got, []string{"root", "child", "other"}) {
		t.Errorf("unfocused snapshot lost the earlier child fold: %v", got)
	}
	focused = focused.WithRecords(NewRecordSet(nil, nil))
	if got := focused.Visible().Len(); got != 0 {
		t.Errorf("empty reload has %d rows, want zero", got)
	}
}
