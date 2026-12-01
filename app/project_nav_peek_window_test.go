package app

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
)

// TestNavPeekKeepsActiveRowWhenUnreadRowsArrive covers the collapsed
// section's abbreviated (peek) list: unread rows that arrive above the row the
// content panel shows never push that row into the "+N more" overflow.
func TestNavPeekKeepsActiveRowWhenUnreadRowsArrive(t *testing.T) {
	store, err := data.Open(filepath.Join(t.TempDir(), "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	mk := func(title string, proj data.Record) {
		t.Helper()
		if _, _, err := store.Create(data.CreateInput{Kind: data.KindPage, Fields: map[string]any{"title": title, "task": proj.Ref(), "pageKind": "markdown"}}, User); err != nil {
			t.Fatal(err)
		}
	}
	proj, _, err := store.Create(data.CreateInput{Kind: data.KindTask, Fields: map[string]any{"title": "Peeked", "repo": "ofam/peeked", "defaultDir": "/tmp/peeked", "workStatus": "active"}}, User)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 10; i++ {
		mk(fmt.Sprintf("Peekpage-%02d", i), *proj)
	}
	a, err := New(store, Options{FS: smokeFS()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	d := NewDriver(a, 165, 50)
	d.Keys("P")
	a.Shell.State = withFocus(a.State(), projectNavPrefix+"pages")
	a.viewMemo.gen++
	d.Keys("k", "j")

	// Walk to the last peeked row (the newest pages come first).
	for range projectNavCompactPeekLimit {
		d.Keys("j")
	}
	focused := a.Focus()
	row := findNode(a, focused)
	if row == nil || !strings.Contains(fmt.Sprint(row.Props["text"]), "Peekpage-07") {
		t.Fatalf("fixture: focus %q is not the 4th peeked page: %+v", focused, row)
	}
	check := func(step string) {
		t.Helper()
		if a.Focus() != focused {
			t.Fatalf("%s: focus moved from %q to %q", step, focused, a.Focus())
		}
		if row := findNode(a, focused); row == nil || row.Facts["active"] != true {
			t.Fatalf("%s: the focused row is not drawn as the active row: %+v", step, row)
		}
		if !strings.Contains(navColumn(d.Frame(), 34), "Peekpage-07") {
			t.Fatalf("%s: Peekpage-07 is not drawn in the nav:\n%s", step, d.Frame())
		}
	}
	check("before")
	for i := range 3 {
		mk(fmt.Sprintf("Arrived-%02d", i), *proj)
		d.Send(resize(165, 50))
		check(fmt.Sprintf("after %d arrived", i+1))
	}
}
