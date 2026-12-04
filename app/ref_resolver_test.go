package app

import (
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/widgets/modal"
)

func TestRefResolverKindsItemsAndTitles(t *testing.T) {
	a, _ := demo(t)
	r := a.refResolver()

	all := r.RefKindChoices(nil)
	if len(all) != len(a.Store.Registry().List()) {
		t.Fatalf("RefKindChoices(nil) = %d kinds, want every registered noun (%d)", len(all), len(a.Store.Registry().List()))
	}
	only := r.RefKindChoices([]string{data.KindTask})
	if len(only) != 1 || only[0].Kind != data.KindTask || only[0].Title == "" || only[0].Count == 0 {
		t.Fatalf("RefKindChoices(task) = %+v, want one titled task kind with a count", only)
	}

	items := r.RefItems(data.KindTask)
	if len(items) != only[0].Count {
		t.Fatalf("RefItems(task) = %d items, want %d", len(items), only[0].Count)
	}
	it := items[0]
	if it.Ref == nil || it.Ref.Kind != data.KindTask || it.Ref.ID != it.ID || it.Title == "" {
		t.Fatalf("RefItems(task)[0] = %+v, want a titled item carrying its task ref", it)
	}
	if got := r.RefTitle(*it.Ref); got != a.refLabel(*it.Ref) || got == "" {
		t.Fatalf("RefTitle = %q, want %q", got, a.refLabel(*it.Ref))
	}

	// The resolver drives ochazuke's ref picker: StartKind opens on the
	// kind's records.
	pm := modal.NewRefPicker(modal.RefPickerOptions{Field: "parent", Kinds: []string{data.KindTask}, StartKind: data.KindTask, Resolver: r})
	if pm.Model().Depth() != 1 || len(pm.Model().Items) != len(items) {
		t.Fatalf("ref picker depth %d with %d items, want depth 1 with %d", pm.Model().Depth(), len(pm.Model().Items), len(items))
	}
}
