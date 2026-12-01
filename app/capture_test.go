package app

import (
	"errors"
	"strings"
	"testing"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/ptyhost"
	"ofam.dev/ochazuke/config"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/widgets/pathpicker"
)

type captureTestHost struct {
	sessions map[string]bool
	writes   map[string][]string
	writeErr error
}

func (h *captureTestHost) Open(id, _, _ string, _, _ int) error {
	if h.sessions == nil {
		h.sessions = map[string]bool{}
	}
	h.sessions[id] = true
	return nil
}
func (h *captureTestHost) Write(id string, p []byte) error {
	if h.writeErr != nil {
		return h.writeErr
	}
	if h.writes == nil {
		h.writes = map[string][]string{}
	}
	h.writes[id] = append(h.writes[id], string(p))
	return nil
}
func (h *captureTestHost) Resize(string, int, int) error { return nil }
func (h *captureTestHost) Snapshot(id string) (ptyhost.Frame, bool) {
	if !h.sessions[id] {
		return ptyhost.Frame{}, false
	}
	return ptyhost.Frame{ID: id}, true
}
func (h *captureTestHost) Close(id string) error { delete(h.sessions, id); return nil }
func (h *captureTestHost) CloseAll()             { clear(h.sessions) }

type captureFixture struct {
	t      *testing.T
	app    *App
	driver *Driver
	host   *captureTestHost
	now    time.Time
	proj   data.Record
	paneA  data.Record
	paneB  data.Record
}

func setupCaptureFixture(t *testing.T) *captureFixture {
	t.Helper()
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	host := &captureTestHost{sessions: map[string]bool{}, writes: map[string][]string{}}
	f := &captureFixture{
		t:    t,
		host: host,
		now:  time.Date(2026, 11, 27, 15, 0, 0, 0, time.UTC),
	}
	a, err := New(store, Options{
		FS:        pathpicker.OSFS{},
		Now:       func() time.Time { return f.now },
		DataDir:   t.TempDir(),
		ConfigDir: t.TempDir(),
		Host:      host,
	})
	if err != nil {
		t.Fatal(err)
	}
	f.app = a
	f.driver = NewDriver(a, 120, 36)
	f.proj = f.mk(data.KindTask, map[string]any{"title": "Apollo", "defaultDir": "/tmp"})
	f.paneA = f.mk(data.KindPane, map[string]any{"title": "claude-alpha", "harness": "claude", "runStatus": "idle", "task": f.proj.Ref()})
	f.paneB = f.mk(data.KindPane, map[string]any{"title": "codex-beta", "harness": "codex", "runStatus": "idle", "task": f.proj.Ref()})
	host.sessions[f.paneA.ID] = true
	host.sessions[f.paneB.ID] = true
	return f
}

func (f *captureFixture) mk(kind string, fields map[string]any) data.Record {
	f.t.Helper()
	rec, _, err := f.app.Store.Create(data.CreateInput{Kind: kind, Fields: fields}, User)
	if err != nil {
		f.t.Fatalf("create %s: %v", kind, err)
	}
	return *rec
}

// deliveriesOf are the delivery records of a prompt.
func (f *captureFixture) deliveriesOf(prompt data.Record) []data.Record {
	f.t.Helper()
	res, err := f.app.Store.Query(data.Query{Kind: data.KindDelivery})
	if err != nil {
		f.t.Fatal(err)
	}
	var out []data.Record
	for _, rec := range res.Items {
		if ref, ok := rec.RefField("prompt"); ok && ref.ID == prompt.ID {
			out = append(out, rec)
		}
	}
	return out
}

func (f *captureFixture) setting(name string, value any) {
	f.app.cfg.userSettings[name] = value
	f.app.reloadSettings()
	f.app.applySettings()
}

func TestCaptureBindingsAndSpecsValid(t *testing.T) {
	diags := config.CheckBindings(Modes(), DefaultBindings(), CommandSpecs()...)
	for _, d := range diags {
		if d.Severity == config.SevError {
			t.Errorf("binding error: %+v", d)
		}
	}
}

func TestCaptureComposeSaveToLogFromAnywhereAndLeaderInTerminal(t *testing.T) {
	f := setupCaptureFixture(t)
	enableLegacyPagesForTest(f.app, SpacePanes)

	// Open Capture modal from 2 Work via g i.
	f.driver.Keys("2")
	f.driver.Keys("g", "i")
	if f.app.Modal() != captureComposeModalID {
		t.Fatalf("g i modal = %q, want %q", f.app.Modal(), captureComposeModalID)
	}

	// Type multi-line dictation/compose text and press ctrl+s (no pinned agent -> Save to Log).
	f.driver.Type("First dictated line")
	f.driver.Keys("enter")
	f.driver.Type("Second line with details")
	f.driver.Keys("ctrl+s")
	if f.app.Modal() != "" {
		t.Fatalf("expected modal closed after ctrl+s, still %q", f.app.Modal())
	}

	res, err := f.app.Store.Query(data.Query{Kind: data.KindPrompt})
	if err != nil || len(res.Items) != 1 {
		t.Fatalf("captures = %d (err=%v), want 1", len(res.Items), err)
	}
	cap1 := res.Items[0]
	if cap1.Text("promptStatus") != data.PromptStatusDraft {
		t.Fatalf("promptStatus = %q, want draft", cap1.Text("promptStatus"))
	}
	if ref, ok := cap1.RefField("task"); !ok || ref.ID == "" {
		t.Logf("prompt saved without a task anchor (no project in view)")
	}
	if cap1.Text("title") != "First dictated line" || !strings.Contains(cap1.Text("body"), "Second line with details") {
		t.Fatalf("unexpected capture title/body: title=%q body=%q", cap1.Text("title"), cap1.Text("body"))
	}

	// Verify leader mirroring inside live ModeTerminal: ctrl+a g i opens Capture modal!
	f.driver.Keys("1")
	f.driver.Keys("enter")
	if f.app.Mode() != ModeTerminal {
		t.Fatalf("mode = %q, want %q", f.app.Mode(), ModeTerminal)
	}
	f.driver.Keys("ctrl+a", "g", "i")
	if f.app.Modal() != captureComposeModalID {
		t.Fatalf("ctrl+a g i in ModeTerminal did not open capture modal (got %q)", f.app.Modal())
	}
	f.driver.Keys("esc")
}

func TestCaptureSendToPinnedSaveOverrideAndPickAgent(t *testing.T) {
	f := setupCaptureFixture(t)

	// Pin paneA.
	f.driver.Send(core.CommandEvent{Command: core.Command{ID: CmdPanePin, Args: map[string]any{"pane": f.paneA.ID}, Actor: User}})

	// 1) Default submit (ctrl+s) sends directly to active pinned agent & logs status=sent.
	f.driver.Keys("g", "i")
	f.driver.Type("Ship the pinned prompt")
	f.driver.Keys("ctrl+s")
	// The Enter that submits the paste is a second, delayed write; let it land
	// before counting writes so it is not mistaken for a later send.
	f.app.WaitBackground()

	if got := strings.Join(f.host.writes[f.paneA.ID], ""); !strings.Contains(got, "Ship the pinned prompt") {
		t.Fatalf("expected pinned paneA to receive prompt, got %q", got)
	}
	res, err := f.app.Store.Query(data.Query{Kind: data.KindPrompt})
	if err != nil || len(res.Items) != 1 {
		t.Fatalf("captures = %d (err=%v), want 1", len(res.Items), err)
	}
	sent := res.Items[0]
	if sent.Text("promptStatus") != data.PromptStatusReady {
		t.Fatalf("promptStatus = %q, want ready", sent.Text("promptStatus"))
	}
	deliveries := f.deliveriesOf(sent)
	if len(deliveries) != 1 {
		t.Fatalf("deliveries = %d, want 1", len(deliveries))
	}
	got := deliveries[0]
	if pRef, ok := got.RefField("pane"); !ok || pRef.ID != f.paneA.ID {
		t.Fatalf("delivery pane = %+v (ok=%v), want %s", pRef, ok, f.paneA.ID)
	}
	if got.Text("deliveryStatus") != data.DeliveryStatusDispatched || got.Text("mode") != data.DeliveryModeImmediate ||
		!strings.Contains(got.Text("text"), "Ship the pinned prompt") || got.Time("dispatchedAt").IsZero() {
		t.Fatalf("delivery = %+v", got.Fields)
	}

	// 2) alt+s saves to log even when an agent is pinned (without sending).
	writesBefore := len(f.host.writes[f.paneA.ID])
	f.driver.Keys("alt+c")
	if f.app.Modal() != captureComposeModalID {
		t.Fatalf("alt+c modal = %q, want %q", f.app.Modal(), captureComposeModalID)
	}
	f.driver.Type("Save only note")
	f.driver.Keys("alt+s")
	if len(f.host.writes[f.paneA.ID]) != writesBefore {
		t.Fatal("alt+s should save without sending to pinned pane")
	}

	// 3) alt+a opens agent picker, picks paneB, sends & logs status=sent to paneB.
	f.driver.Keys("g", "i")
	f.driver.Type("Send to picked beta")
	f.driver.Keys("alt+a")
	if f.app.Modal() != captureAgentPickerID {
		t.Fatalf("alt+a modal = %q, want %q", f.app.Modal(), captureAgentPickerID)
	}
	// paneA is pinned so it is first; j selects paneB, enter confirms.
	f.driver.Keys("j", "enter")
	f.app.WaitBackground()
	if got := strings.Join(f.host.writes[f.paneB.ID], ""); !strings.Contains(got, "Send to picked beta") {
		t.Fatalf("expected picked paneB to receive prompt, got %q", got)
	}

	// 4) Failed delivery preserves capture with status=failed and error text.
	f.host.writeErr = errors.New("pty broken pipe")
	f.driver.Keys("g", "i")
	f.driver.Type("Will fail cleanly")
	f.driver.Keys("alt+g")
	f.host.writeErr = nil

	res, _ = f.app.Store.Query(data.Query{Kind: data.KindPrompt})
	foundFailed := false
	for _, rec := range res.Items {
		if rec.Text("title") == "Will fail cleanly" {
			foundFailed = true
			deliveries := f.deliveriesOf(rec)
			if len(deliveries) != 1 || deliveries[0].Text("deliveryStatus") != data.DeliveryStatusFailed ||
				!strings.Contains(deliveries[0].Text("error"), "pty broken pipe") || deliveries[0].Text("dispatchedAt") != "" {
				t.Fatalf("expected one failed delivery with the error, got %+v", deliveries)
			}
		}
	}
	if !foundFailed {
		t.Fatal("failed capture record was not saved")
	}
}

func TestCaptureComposeOptOutSetting(t *testing.T) {
	f := setupCaptureFixture(t)
	f.setting(SetCaptureComposeEnabled, false)
	f.driver.Keys("g", "i")
	if f.app.Modal() != "" {
		t.Fatalf("expected modal blocked when ui.captureComposeEnabled=false, got %q", f.app.Modal())
	}
	if !strings.Contains(f.app.Status(), "disabled") {
		t.Fatalf("expected disabled status message, got %q", f.app.Status())
	}
}
