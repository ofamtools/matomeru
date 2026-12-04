package app

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"ofam.dev/matomeru/data"
)

// fireReminderAlerts creates n persistent MTM reminders and fires each one a
// minute apart, so the alerts list newest first: "Alert n" on top.
func fireReminderAlerts(t *testing.T, f *testRemindersFixture, n int) {
	t.Helper()
	for i := 1; i <= n; i++ {
		sched, _, err := f.store.Create(data.CreateInput{
			Kind: data.KindSchedule,
			Fields: map[string]any{
				"title":             fmt.Sprintf("Alert %02d", i),
				"scheduleKind":      data.ScheduleKindRemind,
				"cron":              "0 16 * * 5",
				"notifyChannel":     data.NotifyChannelMTM,
				"notifyPersistence": data.NotifyPersistencePersistent,
				"reminderMessage":   fmt.Sprintf("message %02d", i),
			},
		}, User)
		if err != nil {
			t.Fatal(err)
		}
		f.app.fireReminderNow(*sched)
		f.now = f.now.Add(time.Minute)
	}
	f.app.Shell.Update(wakeMsg())
}

// openReminderAlerts fires n alerts and opens the popup with g N in a
// w x h window.
func openReminderAlerts(t *testing.T, n, w, h int) (*testRemindersFixture, *Driver) {
	t.Helper()
	f := newRemindersFixture(t)
	fireReminderAlerts(t, f, n)
	d := NewDriver(f.app, w, h)
	d.Keys("g", "N")
	if f.app.Modal() != reminderAlertsModalID || f.app.Mode() != ModeReminderAlerts {
		t.Fatalf("g N did not open the popup: modal=%q mode=%q status=%q", f.app.Modal(), f.app.Mode(), f.app.Status())
	}
	return f, d
}

// focusedAlertTitle is the title of the popup's focused row.
func focusedAlertTitle(a *App) string {
	shown := a.syncReminderAlerts()
	row, ok := a.reminders.alerts.FocusedRow()
	if i := slices.IndexFunc(shown, func(r data.ReminderRow) bool { return ok && r.ID == row.ID }); i >= 0 {
		return shown[i].Title
	}
	return ""
}

// The popup lists the pending MTM alerts newest first, in the Reminders
// page's Pending table, with every action hinted in the footer.
func TestReminderAlertsListAndHints(t *testing.T) {
	f, d := openReminderAlerts(t, 12, 240, 40)
	a := f.app
	var titles []string
	for _, r := range a.syncReminderAlerts() {
		titles = append(titles, r.Title)
	}
	if len(titles) != 12 || titles[0] != "Alert 12" || titles[11] != "Alert 01" {
		t.Fatalf("popup rows = %v, want Alert 12 .. Alert 01", titles)
	}
	frame := d.Frame()
	for _, want := range []string{"Persistent Notifications (12)", "Reminder", "Message", "Fired", "▲ PENDING", "message 12",
		"enter/space/a reminders.alert.ack", "A reminders.alert.ack_all", "o reminders.alert.open", "esc modal.cancel"} {
		if !strings.Contains(frame, want) {
			t.Errorf("popup frame lacks %q:\n%s", want, frame)
		}
	}
	if strings.Contains(frame, "j/k pick") {
		t.Errorf("popup still draws its own hint line:\n%s", frame)
	}
}

// g N with nothing pending says so and opens nothing.
func TestReminderAlertsNothingPending(t *testing.T) {
	f := newRemindersFixture(t)
	f.drv.Keys("g", "N")
	if f.app.Modal() != "" || !strings.Contains(f.app.Status(), "no pending persistent notifications") {
		t.Fatalf("g N with no alerts: modal=%q status=%q", f.app.Modal(), f.app.Status())
	}
}

// Acknowledging the focused alert steps the cursor to its neighbour (the row
// below, else the row above); the popup closes with the last alert.
func TestReminderAlertsAckStepsToNeighbour(t *testing.T) {
	f, d := openReminderAlerts(t, 4, 120, 30)
	a := f.app
	d.Keys("j")
	if got := focusedAlertTitle(a); got != "Alert 03" {
		t.Fatalf("j focused %q, want Alert 03", got)
	}
	d.Keys("a")
	if got := focusedAlertTitle(a); got != "Alert 02" || len(a.mtmPendingAlerts()) != 3 {
		t.Fatalf("after a: focused %q (want Alert 02), pending %d", got, len(a.mtmPendingAlerts()))
	}
	if !strings.Contains(a.Status(), "acknowledged: Alert 03 (3 remaining)") {
		t.Fatalf("status %q", a.Status())
	}
	d.Keys("G", "space")
	if got := focusedAlertTitle(a); got != "Alert 02" {
		t.Fatalf("acking the last row focused %q, want the row above (Alert 02)", got)
	}
	d.Keys("enter", "a")
	if a.Modal() != "" || len(a.mtmPendingAlerts()) != 0 || !strings.Contains(a.Status(), "acknowledged: Alert 04") {
		t.Fatalf("acking the last alert: modal=%q pending=%d status=%q", a.Modal(), len(a.mtmPendingAlerts()), a.Status())
	}
}

// A acknowledges every alert and closes; o opens the Reminders page; esc and
// q close.
func TestReminderAlertsAckAllOpenAndClose(t *testing.T) {
	f, d := openReminderAlerts(t, 3, 120, 30)
	a := f.app
	d.Keys("o")
	if a.Modal() != "" || a.Space() != SpaceReminders {
		t.Fatalf("o: modal=%q space=%q", a.Modal(), a.Space())
	}
	for _, key := range []string{"esc", "q"} {
		d.Keys("g", "N")
		d.Keys(key)
		if a.Modal() != "" || len(a.mtmPendingAlerts()) != 3 {
			t.Fatalf("%s: modal=%q pending=%d", key, a.Modal(), len(a.mtmPendingAlerts()))
		}
	}
	d.Keys("g", "N", "A")
	if a.Modal() != "" || len(a.mtmPendingAlerts()) != 0 || !strings.Contains(a.Status(), "acknowledged 3 persistent notifications") {
		t.Fatalf("A: modal=%q pending=%d status=%q", a.Modal(), len(a.mtmPendingAlerts()), a.Status())
	}
}

// / filters the popup's table; the action keys act on the filtered rows.
func TestReminderAlertsFilter(t *testing.T) {
	f, d := openReminderAlerts(t, 12, 120, 30)
	a := f.app
	d.Keys("/")
	if a.Mode() != ModeFilter {
		t.Fatalf("/ in the popup: mode %q", a.Mode())
	}
	d.Type("Alert 03")
	d.Keys("enter")
	if a.Mode() != ModeReminderAlerts || a.Modal() != reminderAlertsModalID {
		t.Fatalf("enter after filtering: mode=%q modal=%q", a.Mode(), a.Modal())
	}
	if shown := a.syncReminderAlerts(); len(shown) != 1 || shown[0].Title != "Alert 03" {
		t.Fatalf("filtered rows = %+v", shown)
	}
	d.Keys("a")
	if len(a.mtmPendingAlerts()) != 11 || a.Modal() != reminderAlertsModalID {
		t.Fatalf("a on the filtered row: pending=%d modal=%q", len(a.mtmPendingAlerts()), a.Modal())
	}
	if !strings.Contains(d.Frame(), "No reminders match the filter.") {
		t.Fatalf("filtered popup with no row left:\n%s", d.Frame())
	}
}

// Captures the popup as it draws, for the lane report (MTM_CAPTURE=path).
func TestReminderAlertsCapture(t *testing.T) {
	out := os.Getenv("MTM_CAPTURE")
	if out == "" {
		t.Skip("set MTM_CAPTURE to a file to capture the popup")
	}
	f := newRemindersFixture(t)
	fireReminderAlerts(t, f, 8)
	d := NewDriver(f.app, 120, 30)
	d.Keys("g", "N")
	d.Keys("j", "j")
	if err := os.WriteFile(out, []byte(d.Frame()), 0o600); err != nil {
		t.Fatal(err)
	}
}
