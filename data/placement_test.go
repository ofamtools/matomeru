package data

import (
	"slices"
	"testing"

	"ofam.dev/ochazuke/core"
)

// outlineIDs returns the titles of the children of parent in outline order.
func outlineTitles(t *testing.T, s *Store, parent core.Ref) []string {
	t.Helper()
	roots, err := s.TaskTree(true)
	if err != nil {
		t.Fatal(err)
	}
	nodes := roots
	if parent != (core.Ref{}) {
		var find func([]TreeNode) bool
		find = func(list []TreeNode) bool {
			for _, n := range list {
				if n.Record.Ref() == parent {
					nodes = n.Children
					return true
				}
				if find(n.Children) {
					return true
				}
			}
			return false
		}
		find(roots)
	}
	var titles []string
	for _, n := range nodes {
		titles = append(titles, n.Record.Text("title"))
	}
	return titles
}

func TestLineagePlacement(t *testing.T) {
	setup := func(t *testing.T) (*Store, *Record, map[string]*Record) {
		s := openTest(t)
		p1 := create(t, s, KindTask, map[string]any{"title": "P1"})
		p2 := create(t, s, KindTask, map[string]any{"title": "P2"})
		recs := map[string]*Record{}
		for _, name := range []string{"a", "b", "c"} {
			recs[name] = create(t, s, KindTask, map[string]any{"title": name, "parent": p1.Ref(), "readiness": ReadinessRaw})
		}
		recs["x"] = create(t, s, KindTask, map[string]any{"title": "x", "parent": p2.Ref(), "readiness": ReadinessRaw})
		return s, p1, recs
	}
	t.Run("rewrite and split go before the source, one change set", func(t *testing.T) {
		s, p1, r := setup(t)
		b2, err := s.RewriteTask(r["b"].ID, "b2", "", owner)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.SplitTask(r["c"].ID, []TaskSplitPart{{Title: "c1"}, {Title: "c2"}}, owner); err != nil {
			t.Fatal(err)
		}
		if got, want := outlineTitles(t, s, p1.Ref()), []string{"a", "b2", "b", "c1", "c2", "c"}; !slices.Equal(got, want) {
			t.Fatalf("outline = %v, want %v", got, want)
		}
		if src, _ := s.Get(r["b"].Ref()); src.ChangeSetNumber != b2.ChangeSetNumber {
			t.Fatalf("source archived in change set %d, rewrite in %d", src.ChangeSetNumber, b2.ChangeSetNumber)
		}
		for _, name := range []string{"b", "c"} { // raw sources folded (RP2)
			if rec, _ := s.Get(r[name].Ref()); rec.ArchiveStatus != ArchiveArchived {
				t.Fatalf("raw source %s not archived", name)
			}
		}
	})
	t.Run("join first and shared", func(t *testing.T) {
		s, p1, r := setup(t)
		joined, err := s.JoinTasks([]string{r["x"].ID, r["b"].ID}, "xb", "", owner)
		if err != nil {
			t.Fatal(err)
		}
		if parent, _ := joined.RefField("parent"); parent != p1.Ref() {
			t.Fatalf("first: parent = %v, want %v", parent, p1.Ref())
		}
		if got, want := outlineTitles(t, s, p1.Ref()), []string{"a", "xb", "b", "c"}; !slices.Equal(got, want) {
			t.Fatalf("outline = %v, want %v", got, want)
		}
		s, _, r = setup(t)
		opts := DefaultLineageOptions()
		opts.JoinPlacement = JoinPlacementShared
		joined, err = s.JoinTasks([]string{r["x"].ID, r["b"].ID}, "xb", "", owner, opts)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := joined.RefField("parent"); ok {
			t.Fatalf("shared: sources under different parents gave a parent")
		}
	})
	t.Run("options off", func(t *testing.T) {
		s, p1, r := setup(t)
		if _, err := s.RewriteTask(r["a"].ID, "a2", "", owner, LineageOptions{JoinPlacement: JoinPlacementFirst}); err != nil {
			t.Fatal(err)
		}
		if got, want := outlineTitles(t, s, p1.Ref()), []string{"a", "b", "c", "a2"}; !slices.Equal(got, want) {
			t.Fatalf("outline = %v, want %v", got, want)
		}
		if rec, _ := s.Get(r["a"].Ref()); rec.ArchiveStatus != ArchiveActive {
			t.Fatal("source archived with Fold off")
		}
	})
	t.Run("authoring pane", func(t *testing.T) {
		s, _, r := setup(t)
		pane := create(t, s, KindPane, map[string]any{"title": "pane"})
		rec, err := s.RewriteTask(r["a"].ID, "a2", "", owner, LineageOptions{Pane: pane.ID})
		if err != nil {
			t.Fatal(err)
		}
		links, err := s.Related(rec.Ref(), RelCreated, Incoming)
		if err != nil || len(links) != 1 || links[0].From != pane.Ref() {
			t.Fatalf("created links = %v, err %v", links, err)
		}
		rec, err = s.RewriteTask(r["b"].ID, "b2", "", owner, LineageOptions{Pane: "nope"})
		if err != nil {
			t.Fatalf("unknown pane blocked the write: %v", err)
		}
		if links, _ := s.Related(rec.Ref(), RelCreated, Incoming); len(links) != 0 {
			t.Fatalf("unknown pane related: %v", links)
		}
	})
}
