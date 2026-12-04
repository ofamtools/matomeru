package app

import (
	"testing"
	"time"

	"ofam.dev/matomeru/daemon"
	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/widgets/pathpicker"
	"ofam.dev/ochazuke/widgets/table"
)

// budgetFixture is an app with three panes: a Neon pane at step 120 (over its
// default budget), a Claude pane well inside its budget, and a deprecated one.
type budgetFixture struct {
	app                    *App
	over, calm, deprecated data.Record
}

func setupBudgetFixture(t *testing.T) *budgetFixture {
	t.Helper()
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	a, err := New(store, Options{FS: pathpicker.OSFS{}, Now: func() time.Time { return now }, DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	mk := func(fields map[string]any) data.Record {
		t.Helper()
		rec, _, err := store.Create(data.CreateInput{Kind: data.KindPane, Fields: fields}, User)
		if err != nil {
			t.Fatal(err)
		}
		return *rec
	}
	f := &budgetFixture{app: a}
	f.over = mk(map[string]any{"title": "neon: design", "harness": "antigravity", "runStatus": "running"})
	f.calm = mk(map[string]any{"title": "claude: parser", "harness": "claude", "runStatus": "running"})
	f.deprecated = mk(map[string]any{"title": "claude: old", "harness": "claude", "runStatus": "idle", data.FieldPaneState: data.PaneStateDeprecated})
	a.setTelemetry(&daemon.TelemetryResult{Telemetry: map[string]*daemon.PaneTelemetry{
		f.over.ID: {PaneID: f.over.ID, Harness: "antigravity", State: daemon.StateRunning,
			Usage: &data.UsageSnapshot{Model: "neon-3-ultra", PromptCount: 7, TurnCount: 120, ContextTokens: 300000}},
		f.calm.ID: {PaneID: f.calm.ID, Harness: "claude", State: daemon.StateRunning,
			Usage: &data.UsageSnapshot{Model: "claude-opus-4-5", PromptCount: 2, TurnCount: 9, ContextTokens: 20000}},
	}}, false)
	return f
}

func railRow(t *testing.T, a *App, paneID string) table.Row {
	t.Helper()
	for _, row := range a.buildRail().Rows {
		if row.Ref != nil && row.Ref.ID == paneID {
			return row
		}
	}
	t.Fatalf("pane %s has no rail row", paneID)
	return table.Row{}
}

// The same truthful facts reach the pane's rail row, its Project Nav row and
// its container, and the style rules turn them into theme token names.
func TestPaneBudgetFactsOnNavRowsAndContainer(t *testing.T) {
	f := setupBudgetFixture(t)
	a := f.app

	row := railRow(t, a, f.over.ID)
	nav := a.projectNavRecordFacts(a.schema(data.KindPane), f.over)
	site := views.PaneSiteViewWith(f.over, nil, views.ScreenPageID, "", views.SiteOptions{PaneFacts: a.paneAlertFacts(f.over)})
	content, screen := site.Find("site.content"), site.Find("site.screen")
	if content == nil || screen == nil {
		t.Fatal("pane site has no content panel or screen")
	}
	want := map[string]any{
		"budgetState": data.BudgetOver, "overBudget": true, "warnBudget": false,
		"budgetReason": "turns 120 ≥ 100", "model": "neon-3-ultra", "promptCount": 7, "turnCount": 120,
		"contextPctUsed": 30.0, "contextPctLeft": 70.0, "deprecated": false,
	}
	for name, facts := range map[string]map[string]any{"rail row": row.Facts, "project nav row": nav, "container": content.Facts, "screen": screen.Facts} {
		for k, v := range want {
			if facts[k] != v {
				t.Errorf("%s: fact %s = %v, want %v", name, k, facts[k], v)
			}
		}
	}
	if row.Tone != "budget.over.nav" || nav[views.FactRowToken] != "budget.over.nav" {
		t.Errorf("nav rows: rail tone %q, project nav token %v, want budget.over.nav", row.Tone, nav[views.FactRowToken])
	}
	if content.Props["borderToken"] != "budget.over.border" || content.Tone != "budget.over.border" {
		t.Errorf("container: borderToken %v tone %q, want budget.over.border", content.Props["borderToken"], content.Tone)
	}

	if calm := railRow(t, a, f.calm.ID); calm.Facts["budgetState"] != data.BudgetOK || calm.Facts[views.FactRowToken] != nil {
		t.Errorf("a pane inside its budget: state %v token %v", calm.Facts["budgetState"], calm.Facts[views.FactRowToken])
	}
	if dep := railRow(t, a, f.deprecated.ID); dep.Facts["deprecated"] != true || dep.Tone != "pane.deprecated.nav" {
		t.Errorf("a deprecated pane: deprecated %v tone %q", dep.Facts["deprecated"], dep.Tone)
	}

	// The tokens are theme data: the error colour behind the surface colour
	// on the nav row, an error line on the surface for the border.
	th := a.theme()
	red, surface := th.Color("error"), th.Color("surface")
	if n, b := th.Tone("budget.over.nav"), th.Tone("budget.over.border"); n.Bg != red || n.Fg != surface || b.Fg != red || b.Bg != surface {
		t.Errorf("default tokens: nav %+v border %+v", n, b)
	}
	for _, name := range []string{"budget.warn.nav", "budget.warn.border", "pane.deprecated.nav", "pane.deprecated.border"} {
		if th.Tone(name).Fg == "" {
			t.Errorf("theme has no %s token", name)
		}
	}
}

// ui.contextBudgetAlert=false keeps the facts and drops the budget styling;
// the deprecated styling is not a budget alert and stays.
func TestContextBudgetAlertSettingOff(t *testing.T) {
	f := setupBudgetFixture(t)
	a := f.app
	if got := railRow(t, a, f.over.ID).Facts[views.FactRowToken]; got != "budget.over.nav" {
		t.Fatalf("on by default: row token %v", got)
	}
	a.cfg.userSettings[SetContextBudgetAlert] = false
	a.reloadSettings()
	row := railRow(t, a, f.over.ID)
	if row.Facts["overBudget"] != true || row.Facts["budgetState"] != data.BudgetOver {
		t.Errorf("off: the facts went too: %v", row.Facts)
	}
	if row.Facts[views.FactRowToken] != nil || row.Facts[views.FactBorderToken] != nil || row.Tone == "budget.over.nav" {
		t.Errorf("off: the pane is still styled: token %v border %v tone %q", row.Facts[views.FactRowToken], row.Facts[views.FactBorderToken], row.Tone)
	}
	if dep := railRow(t, a, f.deprecated.ID); dep.Tone != "pane.deprecated.nav" {
		t.Errorf("off: a deprecated pane lost its styling: tone %q", dep.Tone)
	}
}
