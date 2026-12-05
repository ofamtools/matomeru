package app

import (
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/ui"
)

// Group mode builds several levels by hint key: each field chip adds a
// numbered level, "<" moves the focused one earlier (both drawn as hints),
// and esc applies every level to the table's query.
func TestZeroFieldGroupLevels(t *testing.T) {
	a, d := demoLegacy(t)
	d.Keys("1")
	d.Keys("g", "z", "g")
	m, ok := a.activeZeroFieldModal()
	if !ok {
		t.Fatalf("g z opened %q", a.Modal())
	}
	d.Keys("x", "g") // the page's own grouping
	d.Keys(zfKeys(t, a, zfVerbField, data.ColArchiveStatus)...)
	d.Keys(zfKeys(t, a, zfVerbField, data.ColStarStatus)...)
	if got := m.draft.Query.GroupText(); got != data.ColArchiveStatus+" › "+data.ColStarStatus {
		t.Fatalf("levels = %q", got)
	}
	hints := zfRenderedHints(m)
	if !hints["<"] || hints[">"] {
		t.Fatalf("the last level offers < only: %v", hints)
	}
	var text strings.Builder
	view := m.View(140, 50)
	for _, r := range view.Find(views.ZeroFieldID).Props["runs"].([]ui.InlineRun) {
		text.WriteString(r.Text + r.Label)
	}
	if s := text.String(); !strings.Contains(s, "LEVEL") || !strings.Contains(s, "① "+data.ColArchiveStatus) || !strings.Contains(s, "▸② "+data.ColStarStatus) {
		t.Fatalf("overlay does not number the levels:\n%s", s)
	}
	// query.zeroFieldFieldInfo: each field chip names its type, or not.
	for _, on := range []bool{true, false} {
		a.cfg.userSettings[SetZeroFieldFieldInfo] = on
		a.reloadSettings()
		label := ""
		for _, r := range m.actions() {
			if r.Row == zfRowField && r.Cmd.Arg == data.ColArchiveStatus {
				label = r.Label
			}
		}
		if strings.Contains(label, "  enum") != on {
			t.Fatalf("%s=%v: chip %q", SetZeroFieldFieldInfo, on, label)
		}
	}
	d.Keys("<")
	d.Keys("esc")
	q := a.zeroFieldSpecs[m.tableID]
	if got := q.GroupText(); got != data.ColStarStatus+" › "+data.ColArchiveStatus {
		t.Fatalf("applied levels = %q", got)
	}
}
