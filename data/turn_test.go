package data

import (
	"testing"

	"ofam.dev/ochazuke/core"
)

func TestLinkToTurnIsIdempotentAndShowsOnBothEnds(t *testing.T) {
	s := openTest(t)
	actor := core.Actor{Kind: "agent", ID: "test"}
	pane := create(t, s, KindPane, map[string]any{"title": "p"})
	if got := NextTurnSequence(s, pane.ID); got != 1 {
		t.Fatalf("first sequence = %d, want 1", got)
	}
	turn := create(t, s, KindTurn, map[string]any{"title": "fix it", "pane": pane.Ref(), "sequence": 1})
	if got := NextTurnSequence(s, pane.ID); got != 2 {
		t.Fatalf("second sequence = %d, want 2", got)
	}
	doc := create(t, s, KindDocument, map[string]any{"title": "notes"})

	for range 2 {
		if err := LinkToTurn(s, doc.Ref(), turn.ID, actor); err != nil {
			t.Fatalf("LinkToTurn: %v", err)
		}
	}
	if err := LinkToTurn(s, turn.Ref(), turn.ID, actor); err != nil {
		t.Fatalf("LinkToTurn turn: %v", err)
	}
	if err := LinkToTurn(s, doc.Ref(), "", actor); err != nil {
		t.Fatalf("LinkToTurn empty: %v", err)
	}
	rels, err := s.Related(turn.Ref(), RelSpawnedBy, Incoming)
	if err != nil || len(rels) != 1 || rels[0].From != doc.Ref() {
		t.Fatalf("incoming spawnedBy = %+v, %v", rels, err)
	}

	docShow, err := s.LoadShowSnapshot(doc.Ref())
	if err != nil {
		t.Fatal(err)
	}
	if !snapshotLinks(docShow, RelSpawnedBy, turn.Ref()) {
		t.Fatalf("document Show has no spawnedBy section to the turn: %+v", docShow.Sections)
	}
	turnShow, err := s.LoadShowSnapshot(turn.Ref())
	if err != nil {
		t.Fatal(err)
	}
	if !snapshotLinks(turnShow, RelSpawnedBy, doc.Ref()) {
		t.Fatalf("turn Show has no spawnedBy section to the document: %+v", turnShow.Sections)
	}
	paneShow, err := s.LoadShowSnapshot(pane.Ref())
	if err != nil {
		t.Fatal(err)
	}
	if !sectionHas(paneShow, turn.Ref()) {
		t.Fatalf("pane Show does not list its turn: %+v", paneShow.Sections)
	}
}

func sectionHas(snap ShowSnapshot, want core.Ref) bool {
	for _, sec := range snap.Sections {
		for _, l := range sec.Links {
			if l.Ref == want {
				return true
			}
		}
	}
	return false
}

func snapshotLinks(snap ShowSnapshot, relKind string, want core.Ref) bool {
	for _, sec := range snap.Sections {
		if sec.RelKind != relKind {
			continue
		}
		for _, l := range sec.Links {
			if l.Ref == want {
				return true
			}
		}
	}
	return false
}
