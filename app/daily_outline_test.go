package app

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ofam.dev/matomeru/data"
)

func newDailyOutlineTestApp(t *testing.T, clock *time.Time) (*App, *Driver) {
	t.Helper()
	store, err := data.Open(filepath.Join(t.TempDir(), "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	// Seed a regular project so Daily is verified separate from other projects.
	if _, _, err := store.Create(data.CreateInput{
		Kind:   data.KindTask,
		Fields: map[string]any{"title": "Alpha Project", "workStatus": "active"},
	}, User); err != nil {
		t.Fatal(err)
	}
	a, err := New(store, Options{
		ConfigDir: t.TempDir(),
		Now:       func() time.Time { return *clock },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	return a, NewDriver(a, 140, 40)
}

func TestDailyOutlineBindingAndWorkflow(t *testing.T) {
	now := time.Date(2026, 12, 2, 10, 30, 0, 0, time.Local)
	a, d := newDailyOutlineTestApp(t, &now)

	// Press g . from normal mode: ensures Daily -> 20261202 and hoists directly onto today.
	d.Keys("g", ".")
	if a.Modal() != "outline" || a.Mode() != ModeOutline {
		t.Fatalf("g . did not open outline modal: modal=%q mode=%q status=%q", a.Modal(), a.Mode(), a.Status())
	}
	root := a.findDailyOutlineRoot("Daily")
	if root == nil {
		t.Fatal("Daily root project was not created")
	}
	day1 := a.findDailyOutlineDateTask(root.ID, "20261202")
	if day1 == nil {
		t.Fatal("20261202 subtask under Daily was not created")
	}
	tm := a.trees.outlineModel()
	if len(tm.HoistStack) != 2 || tm.HoistStack[0] != root.ID || tm.HoistStack[1] != day1.ID {
		t.Fatalf("unexpected hoist stack = %v, want [%s %s]", tm.HoistStack, root.ID, day1.ID)
	}

	// Add an outline item directly inside today's hoisted outline with o.
	d.Keys("o")
	if a.Mode() != ModeOutlineEdit {
		t.Fatalf("o in daily outline did not enter edit mode: mode=%q", a.Mode())
	}
	d.Type("Ship daily outline")
	d.Keys("esc")
	if a.Mode() != ModeOutline {
		t.Fatalf("esc did not commit edit: mode=%q", a.Mode())
	}
	item := a.findDailyOutlineDateTask(day1.ID, "Ship daily outline")
	if item == nil {
		t.Fatal("item added in daily outline was not parented under 20261202")
	}

	// Close and reopen with g .: idempotent (no duplicate Daily/20261202) and selects first child.
	d.Keys("q")
	if a.Modal() != "" {
		t.Fatalf("q did not close outline modal: modal=%q", a.Modal())
	}
	d.Keys("g", ".")
	if a.Modal() != "outline" {
		t.Fatalf("second g . did not open outline modal: modal=%q", a.Modal())
	}
	if tm.SelectedID != item.ID {
		t.Fatalf("reopening daily outline selected %q, want first child %q", tm.SelectedID, item.ID)
	}

	// Verify no duplicate Daily or 20261202 tasks were created.
	allTasks, err := a.Store.Query(data.Query{Kind: data.KindTask})
	if err != nil {
		t.Fatal(err)
	}
	dailyCount, day1Count := 0, 0
	for _, rec := range allTasks.Items {
		switch rec.Text("title") {
		case "Daily":
			dailyCount++
		case "20261202":
			day1Count++
		}
	}
	if dailyCount != 1 || day1Count != 1 {
		t.Fatalf("expected 1 Daily and 1 20261202 task, got daily=%d day1=%d", dailyCount, day1Count)
	}

	// Advance to next day: pressing g . inside outline creates 20261203 under Daily and hoists to it.
	now = now.AddDate(0, 0, 1)
	d.Keys("g", ".")
	day2 := a.findDailyOutlineDateTask(root.ID, "20261203")
	if day2 == nil {
		t.Fatal("20261203 subtask under Daily was not created")
	}
	if tm.HoistID() != day2.ID {
		t.Fatalf("g . in outline did not jump to 20261203: hoist=%q want=%q", tm.HoistID(), day2.ID)
	}
	// Stepping up (-) shows Daily with both date subtasks.
	d.Keys("-")
	if tm.HoistID() != root.ID {
		t.Fatalf("- did not unhoist to Daily root: hoist=%q want=%q", tm.HoistID(), root.ID)
	}
	frame := d.Frame()
	if !strings.Contains(frame, "20261202") || !strings.Contains(frame, "20261203") {
		t.Fatalf("Daily hoist frame missing date subtasks:\n%s", frame)
	}
}

func TestDailyOutlineSettingsAndOptOut(t *testing.T) {
	now := time.Date(2026, 12, 2, 10, 30, 0, 0, time.Local)
	a, d := newDailyOutlineTestApp(t, &now)

	// Opt-out setting disables daily outline without creating tasks.
	a.cfg.userSettings[SetDailyOutlineEnabled] = false
	a.reloadSettings()
	d.Keys("g", ".")
	if a.Modal() != "" {
		t.Fatalf("g . opened modal despite dailyOutline.enabled=false: modal=%q", a.Modal())
	}
	if a.findDailyOutlineRoot("Daily") != nil {
		t.Fatal("Daily project should not be created when dailyOutline.enabled=false")
	}
	if !strings.Contains(a.Status(), "disabled") {
		t.Fatalf("expected disabled status message, got %q", a.Status())
	}

	// Re-enable with custom project title ("Today").
	a.cfg.userSettings[SetDailyOutlineEnabled] = true
	a.cfg.userSettings[SetDailyOutlineProjectTitle] = "Today"
	a.reloadSettings()
	d.Keys("g", ".")
	if a.Modal() != "outline" {
		t.Fatalf("g . did not open outline after re-enabling: modal=%q status=%q", a.Modal(), a.Status())
	}
	if root := a.findDailyOutlineRoot("Today"); root == nil {
		t.Fatal("custom dailyOutline.projectTitle=Today did not create Today project")
	}
}

func TestDailyOutlineLeaderFromTerminal(t *testing.T) {
	a, d := demoLegacy(t)
	d.Keys("1", "enter")
	if a.Mode() != ModeTerminal {
		t.Fatalf("expected ModeTerminal, got %q", a.Mode())
	}
	// Leader mirroring: ctrl+a g . opens today's outline from a live terminal.
	d.Keys("ctrl+a", "g", ".")
	if a.Modal() != "outline" {
		t.Fatalf("ctrl+a g . in ModeTerminal did not open daily outline: modal=%q mode=%q status=%q", a.Modal(), a.Mode(), a.Status())
	}
	today := a.now().Format(DefaultDailyOutlineDateFormat)
	root := a.findDailyOutlineRoot(DefaultDailyOutlineProjectTitle)
	if root == nil || a.findDailyOutlineDateTask(root.ID, today) == nil {
		t.Fatalf("ctrl+a g . did not create Daily -> %s", today)
	}
}
