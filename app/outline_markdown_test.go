package app

import (
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

func TestOutlineMarkdownSettingValues(t *testing.T) {
	cases := []struct {
		value               string
		firstRaw, secondRaw bool
	}{
		{OutlineMarkdownRendered, false, false},
		{OutlineMarkdownRawOnCursor, true, false},
		{OutlineMarkdownOff, true, true},
	}
	for _, tc := range cases {
		t.Run(tc.value, func(t *testing.T) {
			store, err := data.Open(":memory:")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { store.Close() })
			seed := core.Actor{Kind: "system", ID: "seed"}
			store.Create(data.CreateInput{Kind: data.KindTask, Fields: map[string]any{"title": "Alpha **bolded** end", "workStatus": "todo", "order": int64(1)}}, seed)
			store.Create(data.CreateInput{Kind: data.KindTask, Fields: map[string]any{"title": "Beta `coded` end", "workStatus": "todo", "order": int64(2)}}, seed)
			a, err := New(store, Options{})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { a.Close() })
			enableLegacyPagesForTest(a, SpacePanes)
			a.cfg.userSettings[SetOutlineMarkdown] = tc.value
			a.reloadSettings()
			a.applySettings()
			d := NewDriver(a, 120, 32)
			d.Keys("2")
			frame := d.Frame()
			if !strings.Contains(frame, "bolded") || !strings.Contains(frame, "coded") {
				t.Fatalf("rows missing:\n%s", frame)
			}
			if got := strings.Contains(frame, "**bolded**"); got != tc.firstRaw {
				t.Fatalf("%s: first (cursor) row raw = %v, want %v:\n%s", tc.value, got, tc.firstRaw, frame)
			}
			if got := strings.Contains(frame, "`coded`"); got != tc.secondRaw {
				t.Fatalf("%s: second row raw = %v, want %v:\n%s", tc.value, got, tc.secondRaw, frame)
			}
		})
	}
}
