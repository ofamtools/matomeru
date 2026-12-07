package refiner_test

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/subsystems"
	"ofam.dev/matomeru/subsystems/refiner"
	"ofam.dev/matomeru/subsystems/values"
)

func TestRefinementPageShowsStoredProposals(t *testing.T) {
	store, err := data.Open(filepath.Join(t.TempDir(), "refinement.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	proto := subsystems.NewPrototype(store, nil)

	noun, err := proto.Config().Load(values.Ref{Kind: "noun", ID: refiner.Kind})
	if err != nil {
		t.Fatal(err)
	}
	definition, err := json.Marshal(noun.Raw())
	if err != nil {
		t.Fatal(err)
	}
	schema, err := data.DecodeSchema(definition)
	if err != nil {
		t.Fatal(err)
	}
	if problems := data.ValidateSchema(schema); len(problems) != 0 {
		t.Fatalf("refinement noun has invalid fields: %v", problems)
	}

	snapshot, err := proto.Records().Create("document", values.Map{"title": "Snapshot"})
	if err != nil {
		t.Fatal(err)
	}
	proposal, err := proto.Records().Create(refiner.Kind, values.Map{
		"title":            "Review a rewrite",
		"refinementStatus": refiner.StatusPendingReview,
		"snapshot":         snapshot.Ref(),
	})
	if err != nil {
		t.Fatal(err)
	}
	picker, err := proto.UI().Open(values.Route{View: "page_picker"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(picker.Regions()[0].Nav().Items().Items(), func(row values.Record) bool {
		return row.Ref() == (values.Ref{Kind: "page", ID: "refiner"})
	}) {
		t.Fatal("page picker does not include refiner")
	}

	page, err := proto.UI().Open(values.Route{View: "refiner"})
	if err != nil {
		t.Fatal(err)
	}
	regions := page.Regions()
	if len(regions) != 2 || regions[1].Follows() != regions[0].ID() || len(page.Warnings()) != 0 {
		t.Fatalf("refiner page has %d regions and warnings %v", len(regions), page.Warnings())
	}
	if row, ok := regions[0].Nav().Selected(); !ok || row.Ref() != proposal.Ref() {
		t.Fatalf("selected proposal is %v, want %v", row.Ref(), proposal.Ref())
	}
	tree := proto.UI().Project(proto.UI().Mount(page))
	frame, err := proto.Rendering().Paint(tree, values.RenderTarget{
		Surface: values.SurfaceTerminal,
		Size:    values.Size{Width: 180, Height: 50},
	})
	if err != nil {
		t.Fatal(err)
	}
	rendered := strings.Join(frame.Lines(), "\n")
	for _, want := range []string{proposal.Title(), refiner.StatusPendingReview, snapshot.Ref().String()} {
		if !strings.Contains(rendered, want) {
			t.Errorf("rendered refiner page is missing %q", want)
		}
	}
}
