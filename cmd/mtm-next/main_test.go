package main

import (
	"path/filepath"
	"slices"
	"testing"

	tea "ofam.dev/matomeru/ext/bubbletea"
	"ofam.dev/matomeru/subsystems"
	"ofam.dev/matomeru/subsystems/config"
	"ofam.dev/matomeru/subsystems/filesystem"
	"ofam.dev/matomeru/subsystems/records"
	"ofam.dev/matomeru/subsystems/values"
)

func TestSmokeWalksAllPagesAndPalette(t *testing.T) {
	dir := t.TempDir()
	filesystem.Register(filesystem.DefaultKey, filesystem.New(dir))
	t.Cleanup(func() { filesystem.Remove(filesystem.DefaultKey) })

	store, err := records.OpenStore(filepath.Join(dir, "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	cfg, err := config.New("")
	if err != nil {
		t.Fatal(err)
	}
	proto := subsystems.NewConfiguredPrototype(store, nil, cfg)
	seedDemo(proto)

	m, err := newModel(proto, "", "demo")
	if err != nil {
		t.Fatal(err)
	}
	if err := runSmoke(m); err != nil {
		t.Fatalf("runSmoke: %v", err)
	}

	send := func(ch rune) {
		next, _ := m.Update(tea.KeyPressMsg{Code: ch, Text: string(ch)})
		m = next.(model)
	}
	send('?')
	region, _ := m.screen.Top().Page().FocusedRegion()
	if m.screen.ActiveRoute().View != "help" || region.Kind() != values.RegionList || region.ViewKey() != "table" {
		t.Fatalf("? did not open the help collection: %s", m.screen.FormatSummary())
	}
	if want := []string{"scope", "key", "verb", "owner", "hint"}; !slices.Equal(region.Columns(), want) {
		t.Fatalf("help columns %v, want %v", region.Columns(), want)
	}
	send('j')
	region, _ = m.screen.Top().Page().FocusedRegion()
	if region.Nav().Window().Cursor != 1 {
		t.Fatalf("help cursor = %d after j", region.Nav().Window().Cursor)
	}
	send('/')
	for _, ch := range "app.help" {
		send(ch)
	}
	region, _ = m.screen.Top().Page().FocusedRegion()
	if n := region.Nav().VisibleItems().Len(); n != 1 {
		t.Fatalf("help filter returned %d rows, want 1", n)
	}
}
