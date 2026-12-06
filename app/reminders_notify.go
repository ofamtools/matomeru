package app

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/modal"
	"ofam.dev/ochazuke/widgets/toast"
)

// Top-right Matomeru reminder notifications (temporary 30s default + persistent
// until acknowledged) and the interactive persistent-alert focus overlay.
const (
	ModeReminderAlerts       = "reminder-alerts"
	ScopeReminderNotify      = "reminders.notify"
	ScopeReminderAlerts      = "reminders.alerts"
	reminderTopRightAnchorID = "reminders.anchor"
	reminderNotifyOverlayID  = "reminders.notify"
	reminderAlertsModalID    = "reminders.alerts"
	reminderAlertsFocusID    = "reminders.alerts.list"

	CmdRemindersAlertFocus    = "reminders.alert.focus"
	CmdRemindersAlertAck      = "reminders.alert.ack"
	CmdRemindersAlertAckAll   = "reminders.alert.ack_all"
	CmdRemindersAlertOpenPage = "reminders.alert.open"
)

func (a *App) registerReminderAlertHandlers() {
	a.handle(CmdRemindersAlertFocus, a.remindersAlertFocus)
	a.handle(CmdRemindersAlertAck, a.handleModal)
	a.handle(CmdRemindersAlertAckAll, a.handleModal)
	a.handle(CmdRemindersAlertOpenPage, a.handleModal)
}

// --- Notification syncing, deduplication, and TTL expiry -----------------------

func (a *App) syncReminderNotifications(now time.Time) {
	if a == nil || a.reminders == nil || a.Store == nil {
		return
	}
	rc := a.reminders
	rev := a.storeRev()
	if rc.lastSyncOK && rc.lastSyncRev == rev {
		return
	}
	rc.lastSyncRev = rev
	rc.lastSyncOK = true

	schedules, occurrences := a.queryReminderRecords()
	rc.pendingAlerts = data.PendingPersistentAlerts(schedules, occurrences)
	schedByID := make(map[string]data.Record, len(schedules))
	for _, s := range schedules {
		schedByID[s.ID] = s
	}
	for _, occ := range occurrences {
		a.ingestTemporaryReminderOccurrence(rc, occ, schedByID, now)
	}
	if rc.toasts != nil {
		rc.toasts.Tick(now)
	}
}

func (a *App) ingestTemporaryReminderOccurrence(rc *remindersController, occ data.Record, schedByID map[string]data.Record, now time.Time) {
	if occ.IsArchived() || occ.Bool("ackRequired") || rc.seenTempOcc[occ.ID] {
		return
	}
	notifiedAt := occ.Time("notifiedAt")
	if notifiedAt.IsZero() {
		return
	}
	if !data.ChannelIncludesMTM(data.EffectiveNotifyChannel(occ)) {
		rc.seenTempOcc[occ.ID] = true
		return
	}
	rc.seenTempOcc[occ.ID] = true
	ttl := data.EffectiveNotifyTTL(occ)
	if !notifiedAt.Add(ttl).After(now) {
		return
	}
	title := resolveReminderOccTitle(occ, schedByID)
	msg := strings.TrimSpace(occ.Text("message"))
	rc.toasts.PushToast(toast.Toast{
		ID:        occ.ID,
		Text:      formatReminderToastText(title, msg),
		Level:     toast.Info,
		CreatedAt: notifiedAt,
		TTL:       ttl,
	})
}

func resolveReminderOccTitle(occ data.Record, schedByID map[string]data.Record) string {
	if ref, ok := occ.RefField("schedule"); ok {
		if sched, exists := schedByID[ref.ID]; exists {
			if t := strings.TrimSpace(sched.Text("title")); t != "" {
				return t
			}
		}
	}
	if m := strings.TrimSpace(occ.Text("message")); m != "" {
		return m
	}
	return "Reminder"
}

func formatReminderToastText(title, msg string) string {
	if msg == "" || msg == title {
		return title
	}
	return title + " · " + msg
}

func (a *App) tickReminderToasts() bool {
	if a == nil || a.reminders == nil || a.reminders.toasts == nil {
		return false
	}
	now := a.now()
	a.syncReminderNotifications(now)
	a.reminders.toasts.SetEnabled(a.reminderToastsEnabled())
	return a.reminders.toasts.Tick(now)
}

func (a *App) reminderToastDue() bool {
	if a == nil || a.reminders == nil || a.reminders.toasts == nil || !a.reminderToastsEnabled() {
		return false
	}
	exp, ok := a.reminders.toasts.NextExpiry()
	return ok && !a.now().Before(exp)
}

func (a *App) mtmPendingAlerts() []data.ReminderAlert {
	if a == nil || a.reminders == nil {
		return nil
	}
	a.syncReminderNotifications(a.now())
	var out []data.ReminderAlert
	for _, al := range a.reminders.pendingAlerts {
		if data.ChannelIncludesMTM(al.NotifyChannel) {
			out = append(out, al)
		}
	}
	return out
}

func (a *App) activeReminderToasts(now time.Time) []toast.Toast {
	if a == nil || a.reminders == nil || a.reminders.toasts == nil || !a.reminderToastsEnabled() {
		return nil
	}
	a.reminders.toasts.SetEnabled(true)
	a.reminders.toasts.Tick(now)
	return a.reminders.toasts.Active()
}

func (a *App) reminderNotifyViewKey() string {
	if a == nil || a.reminders == nil || !a.reminderToastsEnabled() {
		return ""
	}
	now := a.now()
	alerts := a.mtmPendingAlerts()
	toasts := a.activeReminderToasts(now)
	if len(alerts) == 0 && len(toasts) == 0 {
		return ""
	}
	var b strings.Builder
	for _, al := range alerts {
		fmt.Fprintf(&b, "p:%s|", al.OccurrenceID)
	}
	for _, t := range toasts {
		fmt.Fprintf(&b, "t:%s|", t.ID)
	}
	return b.String()
}

// --- Passive top-right notification overlay ------------------------------------

func (a *App) appendReminderOverlay(overlays []ui.ViewNode) []ui.ViewNode {
	ov, ok := a.reminderOverlay()
	if !ok {
		return overlays
	}
	return append(overlays, ov)
}

func (a *App) reminderOverlay() (ui.ViewNode, bool) {
	if a == nil || a.reminders == nil || !a.reminderToastsEnabled() {
		return ui.ViewNode{}, false
	}
	if a.modals != nil && a.modals.Get(reminderAlertsModalID) != nil {
		return ui.ViewNode{}, false
	}
	now := a.now()
	a.syncReminderNotifications(now)
	alerts := a.mtmPendingAlerts()
	toasts := a.activeReminderToasts(now)
	if len(alerts) == 0 && len(toasts) == 0 {
		return ui.ViewNode{}, false
	}
	return buildReminderNotifyOverlay(alerts, toasts, now, a.topChromeRedesignEnabled()), true
}

func buildReminderNotifyOverlay(alerts []data.ReminderAlert, toasts []toast.Toast, now time.Time, hasTopAnchor bool) ui.ViewNode {
	kids := make([]ui.ViewNode, 0, len(alerts)+len(toasts)+1)
	for i, al := range alerts {
		if i >= 4 {
			kids = append(kids, text(fmt.Sprintf("rem.more.%d", i), fmt.Sprintf("  +%d more persistent alerts", len(alerts)-i), "muted"))
			break
		}
		kids = append(kids, text("rem.p."+al.OccurrenceID, "▲ "+formatReminderToastText(al.Title, al.Message), "warning"))
	}
	for i := len(toasts) - 1; i >= 0; i-- {
		t := toasts[i]
		rem := int(t.CreatedAt.Add(t.TTL).Sub(now).Round(time.Second).Seconds())
		if rem < 1 {
			rem = 1
		}
		kids = append(kids, text("rem.t."+t.ID, fmt.Sprintf("🔔 %s (%ds)", t.Text, rem), "info"))
	}
	title, tone, badgeTone := "🔔 Reminders", "info", "accent"
	if len(alerts) > 0 {
		title, tone, badgeTone = "▲ Reminder Alert", "warning", "warning"
		kids = append(kids, text("rem.hint", "g N focus · a ack · A ack all", "muted"))
	}
	ov := modal.Frame{
		ID:       reminderNotifyOverlayID,
		Scope:    ScopeReminderNotify,
		Title:    title,
		Tone:     tone,
		WidthPct: 44,
		Badges:   []ui.Badge{{Text: fmt.Sprint(len(alerts) + len(toasts)), Tone: badgeTone}},
		// A notice, not a modal: it never takes the focus (ui.FocusTrap);
		// g N opens the alerts modal.
		Facts: map[string]any{"pendingCount": len(alerts), "toastCount": len(toasts), ui.FactTrapFocus: false},
	}.Overlay(kids...)
	if hasTopAnchor {
		if ov.Props == nil {
			ov.Props = map[string]any{}
		}
		ov.Props["anchorId"] = reminderTopRightAnchorID
	}
	return ov
}

// --- Persistent notifications popup (g N / ctrl+a g N) --------------------------
//
// The popup is the one content modal (modal.NewContent) holding the
// Reminders page's Pending table (views.RemindersTable) over its own
// table.Model: the model keeps the cursor, the scroll offset and the filter,
// the shared motion rows reach it through the table's traits, and the modal
// frame draws the title and the footer hints from the binding rows.

const (
	reminderAlertsWidthPct  = 64
	reminderAlertsHeightPct = 60
)

func (a *App) remindersAlertFocus(s core.State, _ core.Command) core.StepResult {
	if len(a.mtmPendingAlerts()) == 0 {
		a.say("no pending persistent notifications")
		return core.Next(s)
	}
	tbl := a.reminders.alerts
	tbl.Filter("", tbl.FilterMode())
	tbl.SelectedIdx, tbl.Offset = 0, 0
	var cm *modal.ContentModal
	cm = modal.NewContent(modal.ContentSpec{
		ID:    reminderAlertsModalID,
		Scope: ScopeReminderAlerts,
		Mode:  ModeReminderAlerts,
		TitleFunc: func(ui.ViewNode) string {
			return fmt.Sprintf("▲ Persistent Notifications (%d)", len(tbl.Rows))
		},
		Tone:         "warning",
		WidthPct:     reminderAlertsWidthPct,
		HeightPct:    reminderAlertsHeightPct,
		InitialFocus: reminderAlertsFocusID,
		Render: func(_, _ int, _ string) []ui.ViewNode {
			return []ui.ViewNode{a.reminderAlertsTable(cm.NodeID(reminderAlertsFocusID))}
		},
		OnCommand: func(c core.Command, _ string) modal.Result { return a.reminderAlertsCommand(c) },
		OnClose: func(modal.CloseReason) {
			if reg := a.filterRegistry(); reg != nil {
				reg.Unregister(cm.NodeID(reminderAlertsFocusID))
			}
		},
	})
	// The table's filter and viewport go by the node's ID in the modal's view.
	a.registerFilterable(cm.NodeID(reminderAlertsFocusID), tbl)
	return core.Next(a.pushModal(s, cm))
}

// syncReminderAlerts loads the pending MTM alerts into the popup's table and
// returns the rows it shows, in order.
func (a *App) syncReminderAlerts() []data.ReminderRow {
	return syncReminderTable(a.reminders.alerts, data.PendingReminderRows(a.mtmPendingAlerts()))
}

// reminderAlertsTable is the popup's content: the Pending table of the
// Reminders page with the model's cursor drawn on it. filterID is the
// table's ID in the modal's view, where its filter is registered.
func (a *App) reminderAlertsTable(filterID string) ui.ViewNode {
	rows := a.syncReminderAlerts()
	st := a.styleOptions()
	for i := range rows {
		rows[i].Flags = st.RefFlags(rows[i].Ref)
	}
	tbl := a.reminders.alerts
	node := views.RemindersTable(views.RemindersPageSpec{
		FlagGutter:  flagGutterOf(st),
		ViewMode:    views.RemindersViewPending,
		Rows:        rows,
		SelectedIdx: tbl.SelectedIdx,
		FilterQuery: tbl.FilterQuery(),
		Now:         a.now(),
		ListID:      reminderAlertsFocusID,
		FilterID:    filterID,
	})
	return withTableCursor(node, tbl)
}

// reminderAlertsCommand runs the popup's verbs; the motions move its table.
func (a *App) reminderAlertsCommand(c core.Command) modal.Result {
	if a.reminders.alerts.HandleMotion(c) {
		return modal.Result{Handled: true}
	}
	switch c.ID {
	case CmdRemindersAlertAck:
		return a.ackFocusedReminderAlert()
	case CmdRemindersAlertAckAll:
		return a.ackAllReminderAlerts()
	case CmdRemindersAlertOpenPage:
		a.afterModal(func(st core.State) core.State { return a.openSpace(st, SpaceReminders) })
		return modal.Result{Handled: true, Close: true, CloseReason: modal.CloseSubmit}
	}
	return modal.Result{}
}

// ackFocusedReminderAlert acknowledges the focused alert. Its row leaves the
// table, so the cursor first steps to the neighbour row (stepOffTable, as
// archive does); the popup closes with the last alert.
func (a *App) ackFocusedReminderAlert() modal.Result {
	shown := a.syncReminderAlerts()
	tbl := a.reminders.alerts
	focused, ok := tbl.FocusedRow()
	i := slices.IndexFunc(shown, func(r data.ReminderRow) bool { return ok && r.ID == focused.ID })
	if i < 0 || a.Store == nil {
		if len(shown) == 0 && len(tbl.Rows) > 0 {
			return modal.Result{Handled: true} // the filter hides every alert
		}
		return modal.Result{Handled: true, Close: true, CloseReason: modal.CloseSubmit}
	}
	row := shown[i]
	if a.removalCursorEnabled() {
		runStep(stepOffTable(tbl, map[string]bool{row.ID: true}))
	}
	if _, err := a.Store.AcknowledgeOccurrence(row.Ref, a.now(), User); err != nil {
		return modal.Result{Handled: true, Status: "acknowledge failed: " + err.Error(), SetStatus: true}
	}
	a.invalidateReminderSync()
	remaining := len(a.mtmPendingAlerts())
	if remaining == 0 {
		return modal.Result{Handled: true, Close: true, CloseReason: modal.CloseSubmit, Status: "acknowledged: " + row.Title, SetStatus: true}
	}
	return modal.Result{Handled: true, Status: fmt.Sprintf("acknowledged: %s (%d remaining)", row.Title, remaining), SetStatus: true}
}

func (a *App) ackAllReminderAlerts() modal.Result {
	if a.Store == nil {
		return modal.Result{Handled: true, Close: true, CloseReason: modal.CloseSubmit}
	}
	n, err := a.Store.AcknowledgeAllPendingOccurrences(a.now(), User)
	if err != nil {
		return modal.Result{Handled: true, Status: "acknowledge all failed: " + err.Error(), SetStatus: true}
	}
	a.invalidateReminderSync()
	return modal.Result{Handled: true, Close: true, CloseReason: modal.CloseSubmit, Status: fmt.Sprintf("acknowledged %d persistent notifications", n), SetStatus: true}
}

func (a *App) invalidateReminderSync() {
	if a == nil {
		return
	}
	a.refreshStoreRev()
	if a.reminders != nil {
		a.reminders.lastSyncOK = false
	}
	a.viewMemo.gen++
}
