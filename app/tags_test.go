package app

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
)

func tagsOf(t *testing.T, a *App, ref core.Ref) []string {
	t.Helper()
	tags, err := a.Store.Tags(ref)
	if err != nil {
		t.Fatal(err)
	}
	return tags
}

func runOn(d *Driver, id string, ref core.Ref, args map[string]any) {
	d.Send(core.CommandEvent{Command: core.Command{ID: id, Target: &ref, Args: args, Actor: User}})
}

func TestTagVerbsAddAndRemoveOnAnyNoun(t *testing.T) {
	a, d := demo(t)
	note := mkRec(t, a, data.KindNote, map[string]any{"title": "Tag me"})
	doc := mkRec(t, a, data.KindDocument, map[string]any{"title": "Tag me too"})

	runOn(d, CmdRecordTag, note.Ref(), map[string]any{"tag": "UX, #p0"})
	// The ref argument names the record without a focus.
	d.Send(core.CommandEvent{Command: core.Command{ID: CmdRecordTag, Actor: User,
		Args: map[string]any{"tag": "ux", "ref": map[string]any{"kind": doc.Kind, "id": doc.ID}}}})
	if got := tagsOf(t, a, note.Ref()); !reflect.DeepEqual(got, []string{"ux", "p0"}) {
		t.Fatalf("note tags = %v", got)
	}
	if got := tagsOf(t, a, doc.Ref()); !reflect.DeepEqual(got, []string{"ux"}) {
		t.Fatalf("document tags = %v", got)
	}
	// Every tag is a record of the tag noun.
	if _, err := a.Store.Get(core.Ref{Kind: data.KindTag, ID: "p0"}); err != nil {
		t.Fatalf("tag record p0: %v", err)
	}
	runOn(d, CmdRecordUntag, note.Ref(), map[string]any{"tag": "p0"})
	if got := tagsOf(t, a, note.Ref()); !reflect.DeepEqual(got, []string{"ux"}) {
		t.Fatalf("note tags after untag = %v", got)
	}
}

func TestTagToggleRemovesCarriedAndAddsMissing(t *testing.T) {
	a, d := demo(t)
	note := mkRec(t, a, data.KindNote, map[string]any{"title": "Toggle me"})
	if _, err := a.Store.Tag(note.Ref(), "ux", User); err != nil {
		t.Fatal(err)
	}
	// Each tag is decided on its own: ux is carried and comes off, p0 goes on.
	runOn(d, CmdRecordTagToggle, note.Ref(), map[string]any{"tag": "ux, p0"})
	if got := tagsOf(t, a, note.Ref()); !reflect.DeepEqual(got, []string{"p0"}) {
		t.Fatalf("tags after toggling ux, p0 = %v", got)
	}
	runOn(d, CmdRecordTagToggle, note.Ref(), map[string]any{"tag": "p0"})
	if got := tagsOf(t, a, note.Ref()); len(got) != 0 {
		t.Fatalf("tags after toggling p0 off = %v", got)
	}
}

func TestTagToggleOverASelection(t *testing.T) {
	a, d, tasks := newSelectionTestApp(t)
	if _, err := a.Store.Tag(tasks[0].Ref(), "batch", User); err != nil {
		t.Fatal(err)
	}
	toggle := core.CommandEvent{Command: core.Command{ID: CmdRecordTagToggle, Args: map[string]any{"tag": "batch"}, Actor: User}}
	// Only part of the range carries it: it goes onto every row.
	d.Keys("g", "g", "v", "j")
	d.Send(toggle)
	for i := range 2 {
		if got := tagsOf(t, a, tasks[i].Ref()); !slices.Equal(got, []string{"batch"}) {
			t.Fatalf("task %d tags after toggling on = %v", i, got)
		}
	}
	// Now the whole range carries it: it comes off every row.
	d.Keys("g", "g", "v", "j")
	d.Send(toggle)
	for i := range 2 {
		if got := tagsOf(t, a, tasks[i].Ref()); len(got) != 0 {
			t.Fatalf("task %d tags after toggling off = %v", i, got)
		}
	}
}

func TestTagPickerAddsTogglesAndCreates(t *testing.T) {
	a, d := demo(t)
	note := mkRec(t, a, data.KindNote, map[string]any{"title": "Pick tags"})
	other := mkRec(t, a, data.KindNote, map[string]any{"title": "Other"})
	for ref, tag := range map[core.Ref]string{note.Ref(): "ux", other.Ref(): "infra"} {
		if _, err := a.Store.Tag(ref, tag, User); err != nil {
			t.Fatal(err)
		}
	}

	// The picker lists every tag, the record's own first and marked.
	runOn(d, CmdRecordTagPick, note.Ref(), nil)
	pm := a.activePicker(tagPickerModalID)
	if pm == nil {
		t.Fatalf("record.tag.pick did not open the tag picker (modal %q)", a.Modal())
	}
	if ids := pickerIDs(a, tagPickerModalID); !slices.Equal(ids, []string{"ux", "infra"}) {
		t.Fatalf("picker lists %v", ids)
	}
	var badges []string
	for _, b := range pm.Model().Items[0].Badges {
		badges = append(badges, b.Text)
	}
	if !slices.Equal(badges, []string{"1", "✓ tagged"}) {
		t.Fatalf("badges of the record's tag = %v", badges)
	}
	if a.Mode() != ModePickerFilter {
		t.Fatalf("tag picker opened in mode %q, want typing", a.Mode())
	}

	// Typing narrows to a tag the record lacks: enter adds it.
	d.Type("infra")
	d.Keys("enter")
	if a.Modal() != "" {
		t.Fatalf("confirming left modal %q open", a.Modal())
	}
	if got := tagsOf(t, a, note.Ref()); !slices.Equal(got, []string{"ux", "infra"}) {
		t.Fatalf("tags after adding = %v", got)
	}

	// Confirming a tag the record carries removes it.
	runOn(d, CmdRecordTagPick, note.Ref(), nil)
	d.Type("ux")
	d.Keys("enter")
	if got := tagsOf(t, a, note.Ref()); !slices.Equal(got, []string{"infra"}) {
		t.Fatalf("tags after toggling ux off = %v", got)
	}

	// Typing new names, comma-separated, creates and adds each.
	runOn(d, CmdRecordTagPick, note.Ref(), nil)
	d.Type("Needs Review, p0")
	d.Keys("enter")
	if got := tagsOf(t, a, note.Ref()); !slices.Equal(got, []string{"infra", "needs-review", "p0"}) {
		t.Fatalf("tags after creating = %v", got)
	}
	if _, err := a.Store.Get(core.Ref{Kind: data.KindTag, ID: "needs-review"}); err != nil {
		t.Fatalf("created tag has no record: %v", err)
	}
}

func TestTagPickerKeyTagsTheSelection(t *testing.T) {
	a, d, tasks := newSelectionTestApp(t)

	// # on a visual range tags every row in it and ends the range.
	d.Keys("g", "g", "v", "j", "#")
	if a.activePicker(tagPickerModalID) == nil {
		t.Fatalf("# did not open the tag picker (modal %q, status %q)", a.Modal(), a.Status())
	}
	d.Type("batch, p0")
	d.Keys("enter")
	for i, want := range [][]string{{"batch", "p0"}, {"batch", "p0"}, nil} {
		if got := tagsOf(t, a, tasks[i].Ref()); !slices.Equal(got, want) {
			t.Fatalf("task %d tags = %v, want %v", i, got, want)
		}
	}
	if a.trees.workModel(data.KindTask).VisualActive {
		t.Fatal("visual range still active after tagging it")
	}

	// # on one row whose tag only part of a later selection carries: it adds.
	d.Keys("g", "g", "v", "j", "j", "#")
	d.Type("batch")
	d.Keys("enter")
	if got := tagsOf(t, a, tasks[2].Ref()); !slices.Equal(got, []string{"batch"}) {
		t.Fatalf("partly tagged selection: task 2 tags = %v", got)
	}
}

func TestTagBrowseOpensTheTag(t *testing.T) {
	a, d := demo(t)
	note := mkRec(t, a, data.KindNote, map[string]any{"title": "Browsed"})
	if _, err := a.Store.Tag(note.Ref(), "zebra-tag", User); err != nil {
		t.Fatal(err)
	}
	d.Keys("g", "#")
	if a.activePicker(tagBrowseModalID) == nil {
		t.Fatalf("g # did not open the tag browser (modal %q)", a.Modal())
	}
	d.Type("zebra")
	d.Keys("enter")
	if a.Modal() != "" {
		t.Fatalf("picking a tag left modal %q open", a.Modal())
	}
	if frame := d.Frame(); !strings.Contains(frame, "zebra-tag") || !strings.Contains(frame, "Browsed") {
		t.Fatalf("the tag's Show page does not list its tagged record:\n%s", frame)
	}
}

func TestTagCellOnEveryNounTable(t *testing.T) {
	a, _ := demo(t)
	note := mkRec(t, a, data.KindNote, map[string]any{"title": "Celled note"})
	doc := mkRec(t, a, data.KindDocument, map[string]any{"title": "Celled doc"})
	mkRec(t, a, data.KindDocument, map[string]any{"title": "Bare doc"})
	for _, ref := range []core.Ref{note.Ref(), doc.Ref()} {
		for _, tag := range []string{"ux", "p0"} {
			if _, err := a.Store.Tag(ref, tag, User); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, rec := range []data.Record{note, doc} {
		id := "test." + rec.Kind
		tbl := a.records(id, rec.Kind)
		found := false
		for _, row := range tbl.Rows {
			tags, any := data.Text(row.Cells[tagsCell]), data.Text(row.Cells[views.AnyField])
			switch {
			case row.Ref != nil && *row.Ref == rec.Ref():
				found = true
				if tags != "#ux #p0" || !strings.Contains(any, "#ux #p0") {
					t.Errorf("%s row: tags cell %q, any-field %q", rec.Kind, tags, any)
				}
			case tags != "":
				t.Errorf("%s row %v has tags %q, want none", rec.Kind, row.Ref, tags)
			}
		}
		if !found {
			t.Errorf("%s table has no row for %v", rec.Kind, rec.Ref())
		}
		if keys := a.tableKeys(id, tbl); !slices.Contains(keys, tagsCell) {
			t.Errorf("%s table keys %v lack %q", rec.Kind, keys, tagsCell)
		}
	}
}

func TestTagBindingsAreDataAndCheckClean(t *testing.T) {
	rows := dataBindings()
	for keys, cmd := range map[string]string{"#": CmdRecordTagPick, "g #": CmdTagBrowse} {
		if !slices.ContainsFunc(rows, func(b core.Binding) bool {
			return b.Mode == ModeNormal && strings.Join(b.Keys, " ") == keys && b.Command == cmd
		}) {
			t.Errorf("bindings/tags.json has no normal-mode row %q -> %s", keys, cmd)
		}
	}
	rep, err := CheckBindings("")
	if err != nil || len(rep.Errors) != 0 {
		t.Fatalf("CheckBindings: %+v, %v", rep.Errors, err)
	}
}
