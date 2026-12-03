package app

import (
	"fmt"
	"strings"
	"testing"

	"ofam.dev/matomeru/internal/dbsource"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
)

// firstDrawnRow is the first row the focused node drew in the last frame.
func firstDrawnRow(a *App) int {
	set := a.State().Layout.Items[a.Focus()]
	if len(set.Items) == 0 {
		return -1
	}
	return set.Items[0].Index
}

// In the Settings modal ctrl+e scrolls the form by one row from where it is
// drawn (no jump on the first press: the form is given its drawn height and
// margin before the motion), and } goes to the next group header.
func TestSettingsScrollAndBlockMotions(t *testing.T) {
	a, d, fm := settingsForm(t, nil, 120, 30)
	for range 12 {
		d.Keys("j")
	}
	before, active := firstDrawnRow(a), fm.ActiveIdx
	d.Keys("ctrl+e")
	t.Logf("Settings after ctrl+e:\n%s", d.Frame())
	if got := firstDrawnRow(a); got != before+1 {
		t.Fatalf("ctrl+e: first drawn row %d -> %d, want %d", before, got, before+1)
	}
	if fm.ActiveIdx != active {
		t.Fatalf("ctrl+e moved the active row %d -> %d inside the margin", active, fm.ActiveIdx)
	}
	d.Keys("ctrl+y")
	if got := firstDrawnRow(a); got != before {
		t.Fatalf("ctrl+y: first drawn row %d, want %d", got, before)
	}
	d.Keys("}")
	t.Logf("Settings after }:\n%s", d.Frame())
	if formFact(fm, "onGroup") != true || fm.ActiveIdx <= active {
		t.Fatalf("} did not land on the next group header (active %d -> %d, onGroup %v)", active, fm.ActiveIdx, formFact(fm, "onGroup"))
	}
	header := fm.ActiveIdx
	d.Keys("{")
	if fm.ActiveIdx >= header {
		t.Fatalf("{ did not go back to an earlier header (%d -> %d)", header, fm.ActiveIdx)
	}
}

// On a record page } and { move between the page's regions
// (show.region.next / .prev); they no longer mean half a page.
func TestRecordPageBraceKeysMoveRegions(t *testing.T) {
	a, d, _, tid := explorerFixture(t, 40)
	ref := core.Ref{Kind: dbsource.KindTable, ID: tid}
	if err := a.ensureShadow(ref); err != nil {
		t.Fatal(err)
	}
	a.Shell.State = a.openRecordPage(a.State(), ref, "")
	start := a.Focus()
	km := a.Engine.Keymap
	chain := ui.ContextChain(a.View(a.State()), start, nil)
	if c := resolveKeys(km, ModeRecordPage, chain, "}"); c == nil || c.ID != "show.region.next" {
		t.Fatalf("} on a record page resolves to %v, want show.region.next", c)
	}
	d.Keys("}")
	if a.Focus() == start {
		t.Fatalf("} did not move to the next region (focus %q)", a.Focus())
	}
}

// nav.kindDefaultTraits: on, a focusable table that declares no traits gets
// its kind's nav and scroll traits (the frames the shared motion rows bind
// to); off, only declared traits count.
func TestKindDefaultTraitsSetting(t *testing.T) {
	defer func() { ui.KindDefaultTraits = true }()
	for _, on := range []bool{true, false} {
		t.Run(fmt.Sprintf("kindDefaultTraits=%v", on), func(t *testing.T) {
			a, _ := demo(t)
			setSettingForTest(t, a, SetKindDefaultTraits, on)
			a.applySettings()
			n := ui.ViewNode{ID: "t", Kind: ui.KindTable, Focusable: true}
			got := strings.Join(n.EffectiveTraits(), ",")
			if want := map[bool]string{true: "nav,scroll", false: ""}[on]; got != want {
				t.Fatalf("kindDefaultTraits=%v: an undeclared table has traits %q, want %q", on, got, want)
			}
		})
	}
}
