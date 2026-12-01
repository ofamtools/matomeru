package app

import (
	"context"
	"slices"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/widgets/form"
	"ofam.dev/ochazuke/widgets/picker"
)

type refinerReviewFixture struct {
	app     *App
	driver  *Driver
	store   *data.Store
	project core.Ref
}

func newRefinerReviewFixture(t *testing.T) refinerReviewFixture {
	t.Helper()
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	a, err := New(store, Options{FS: smokeFS(), ConfigDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	enableLegacyPagesForTest(a, SpacePanes)
	f := refinerReviewFixture{app: a, driver: NewDriver(a, 120, 36), store: store}
	f.project = makeNeedsMeRecord(t, store, data.KindTask, map[string]any{"title": "Project"}).Ref()
	return f
}

func (f refinerReviewFixture) raw(t *testing.T, title string) core.Ref {
	t.Helper()
	return makeNeedsMeRecord(t, f.store, data.KindTask, map[string]any{
		"title": title, "parent": f.project, data.FieldReadiness: data.ReadinessRaw,
	}).Ref()
}

func (f refinerReviewFixture) propose(t *testing.T, sources []core.Ref, items ...data.ProposedItem) []data.Record {
	t.Helper()
	proposals, err := data.ProposeRefinementWith(f.store, data.RefineProposalInput{Sources: sources, Items: items}, false, User, data.LineageOptions{JoinPlacement: data.JoinPlacementFirst}) // proposals end up adjacent, so one visual selection covers two
	if err != nil {
		t.Fatal(err)
	}
	return proposals
}

func (f refinerReviewFixture) get(t *testing.T, ref core.Ref) data.Record {
	t.Helper()
	got, err := f.store.Get(ref)
	if err != nil {
		t.Fatal(err)
	}
	return *got
}

func (f refinerReviewFixture) workRow(t *testing.T, ref core.Ref) {
	t.Helper()
	f.driver.Keys("2", "z", "R", "g", "g")
	tm := f.app.trees.workModel(data.KindTask)
	for range tm.Flatten() {
		if got, _ := f.app.subject(f.app.State(), core.Command{}); got == ref {
			return
		}
		f.driver.Keys("j")
	}
	t.Fatalf("row %v not reachable in Work: %s", ref, f.driver.Frame())
}

func (f refinerReviewFixture) openReviewFromPalette(t *testing.T) *refinerReviewModal {
	t.Helper()
	f.driver.Keys(":")
	f.driver.Type(cmdRefinerReview)
	f.driver.Keys("enter")
	m, _ := f.app.modals.Top().(*refinerReviewModal)
	if m == nil {
		t.Fatalf("review did not open: modal %q status %q", f.app.Modal(), f.app.Status())
	}
	return m
}

func (f refinerReviewFixture) confirmReviewQueue(t *testing.T, name string) {
	t.Helper()
	pm := f.app.activePicker(queueNamePickerID)
	if pm == nil {
		t.Fatalf("expected the existing queue picker: %s", f.app.Status())
	}
	model := pm.Model()
	model.SelectedIdx = slices.IndexFunc(model.Items, func(item picker.Item) bool { return item.ID == "add:"+name })
	if model.SelectedIdx < 0 {
		t.Fatalf("picker did not include queue %q", name)
	}
	f.driver.Keys("enter")
}

func TestRefinerSettleBindings(t *testing.T) {
	for _, action := range refinerReviewActions {
		for _, multi := range []bool{false, true} {
			name := action.label + "/single"
			if multi {
				name = action.label + "/visual"
			}
			t.Run(name, func(t *testing.T) {
				f := newRefinerReviewFixture(t)
				sourceA := f.raw(t, "Source A")
				sourceB := f.raw(t, "Source B")
				first := f.propose(t, []core.Ref{sourceA}, data.ProposedItem{Title: "Proposal A"})[0].Ref()
				second := f.propose(t, []core.Ref{sourceB}, data.ProposedItem{Title: "Proposal B"})[0].Ref()
				targets := []core.Ref{first, second}
				if action.command == cmdRefinerLeaveRaw {
					targets = []core.Ref{sourceA, sourceB}
				}
				if action.command == cmdRefinerApproveQueue {
					if _, err := f.store.EnsureNamedQueue("review", f.project.ID, nil, User); err != nil {
						t.Fatal(err)
					}
				}
				f.workRow(t, targets[0])
				if multi {
					f.driver.Keys("v")
					tm := f.app.trees.workModel(data.KindTask)
					f.driver.Keys("j")
					if len(tm.VisualIDs()) != 2 {
						t.Fatalf("expected two visual targets, got %v", tm.VisualIDs())
					}
				}
				f.driver.Keys(action.key)
				if action.command == cmdRefinerApproveQueue {
					f.confirmReviewQueue(t, "review")
					if name := f.get(t, first).Text(data.FieldQueueName); name != "review" {
						t.Fatalf("queued proposal in %q instead of the picked queue", name)
					}
				}
				assertRefinerSettlement(t, f, action.command, first)
				if multi {
					assertRefinerSettlement(t, f, action.command, second)
				} else if record := f.get(t, second); !isOpenRefinerProposal(record) {
					t.Fatalf("unselected proposal changed: %+v", record)
				}
				if action.command == cmdRefinerLeaveRaw {
					if record := f.get(t, sourceA); !isRefinerReviewSource(record) {
						t.Fatalf("leave raw changed the source: %+v", record)
					}
				}
			})
		}
	}
}

func assertRefinerSettlement(t *testing.T, f refinerReviewFixture, command string, ref core.Ref) {
	t.Helper()
	rec := f.get(t, ref)
	switch command {
	case cmdRefinerApprove:
		if data.Readiness(rec) != data.ReadinessRefined || rec.IsArchived() {
			t.Fatalf("proposal not approved: %+v (%s)", rec.Fields, f.app.Status())
		}
	case cmdRefinerApproveQueue:
		if data.Readiness(rec) != data.ReadinessRefined || rec.Text("agentStatus") != data.AgentStatusQueued {
			t.Fatalf("proposal not approved and queued: %+v (%s)", rec.Fields, f.app.Status())
		}
	case cmdRefinerLeaveRaw, cmdRefinerDeny:
		if !rec.IsArchived() || data.Readiness(rec) != data.ReadinessProposed {
			t.Fatalf("proposal not dismissed: %+v (%s)", rec, f.app.Status())
		}
	}
}

func TestRefinerLeaveRawGuard(t *testing.T) {
	f := newRefinerReviewFixture(t)
	raw := f.raw(t, "Raw with proposal")
	empty := f.raw(t, "Raw without proposal")
	proposal := f.propose(t, []core.Ref{raw}, data.ProposedItem{Title: "Proposal"})[0].Ref()
	for _, ref := range []core.Ref{empty, proposal} {
		f.workRow(t, ref)
		f.driver.Keys(refinerRawKey)
		if !isOpenRefinerProposal(f.get(t, proposal)) || strings.Contains(f.app.Status(), "left sources raw") {
			t.Fatalf("leave raw fired on %v: %q", ref, f.app.Status())
		}
	}
	f.workRow(t, raw)
	f.driver.Keys(refinerRawKey)
	assertRefinerSettlement(t, f, cmdRefinerLeaveRaw, proposal)
	f.workRow(t, raw)
	f.app.say("")
	f.driver.Keys(refinerRawKey)
	if strings.Contains(f.app.Status(), "left sources raw") {
		t.Fatalf("leave raw fired after its last open proposal was dismissed: %q", f.app.Status())
	}
}

func TestRefinerReviewGroupsAndPatches(t *testing.T) {
	f := newRefinerReviewFixture(t)
	split := f.raw(t, "A split source")
	left := f.raw(t, "B join source")
	right := f.raw(t, "C join source")
	rewrite := f.raw(t, "D rewrite source")
	feature := makeNeedsMeRecord(t, f.store, data.KindConcept, map[string]any{"title": "Feature alpha"}).Ref()
	parts := f.propose(t, []core.Ref{split},
		data.ProposedItem{Title: "A first part", Description: "Original proposal text", Features: []core.Ref{feature}},
		data.ProposedItem{Title: "B second part"})
	joined := f.propose(t, []core.Ref{left, right}, data.ProposedItem{Title: "Combined proposal"})[0].Ref()
	rewritten := f.propose(t, []core.Ref{rewrite}, data.ProposedItem{Title: "Rewritten proposal"})[0].Ref()
	other := makeNeedsMeRecord(t, f.store, data.KindTask, map[string]any{"title": "Other project"}).Ref()
	otherFixture := f
	otherFixture.project = other
	unrelated := otherFixture.raw(t, "Unrelated raw")
	otherFixture.propose(t, []core.Ref{unrelated}, data.ProposedItem{Title: "Unrelated proposal"})

	f.driver.Send(core.CommandEvent{Command: core.Command{ID: CmdProjectTabOpen, Args: map[string]any{"project": f.project.ID}, Actor: User}})
	m := f.openReviewFromPalette(t)
	wantRows := []refinerReviewRow{
		{source: split, item: parts[0].Ref()}, {source: split, item: parts[1].Ref()},
		{source: left, item: joined}, {source: right, item: joined}, {source: rewrite, item: rewritten},
	}
	if !slices.Equal(m.rows, wantRows) || len(m.checked) != 4 {
		t.Fatalf("grouped rows = %+v checked = %v", m.rows, m.checked)
	}
	frame := f.driver.Frame()
	for _, want := range []string{"A split source", "A first part", "B second part", "split", "join", "rewrite", "Feature alpha", "Approve & Queue", "Original proposal text"} {
		if !strings.Contains(frame, want) {
			t.Errorf("review is missing %q:\n%s", want, frame)
		}
	}
	f.driver.Keys("ctrl+n", "ctrl+n", "space", "ctrl+n")
	if m.activeRef() != joined || m.checked[joined] || m.Model().Values["checked"] != false {
		t.Fatal("the duplicated join row did not share its proposal check")
	}
	f.driver.Keys("ctrl+p", "ctrl+p", "ctrl+p", "j", "i", "!")
	if got := f.get(t, parts[0].Ref()).Text("title"); got != "A first part" {
		t.Fatalf("keystroke patched immediately: %q", got)
	}
	// Drive the adapter's async effect explicitly because the headless
	// Driver abandons timers longer than its 40 ms pump deadline.
	result := m.Handle(core.Command{ID: form.CmdInsert, Args: map[string]any{"text": "!"}})
	effect := result.Effects[0].(core.AsyncEffect)
	value, err := effect.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	f.driver.Send(core.EffectResultEvent{Slot: effect.Slot, Command: effect.Command, Value: value})
	if got := f.get(t, parts[0].Ref()).Text("title"); got != "A first part!!" {
		t.Fatalf("coalesced title patch = %q (%s)", got, f.app.Status())
	}
	f.driver.Keys("enter", "j", "i", "shift+enter")
	f.driver.Type("Owner wording")
	f.driver.Keys("enter", "ctrl+n")
	if got := f.get(t, parts[0].Ref()).Text("description"); got != "Original proposal text\nOwner wording" {
		t.Fatalf("description on leaving field = %q (%s)", got, f.app.Status())
	}
	if _, err := f.store.UndoLast(User); err != nil {
		t.Fatal(err)
	}
	if got := f.get(t, parts[0].Ref()).Text("description"); got != "Original proposal text" {
		t.Fatalf("undo left description %q", got)
	}
}

func TestRefinerReviewPublish(t *testing.T) {
	for _, action := range refinerReviewActions {
		t.Run(action.label, func(t *testing.T) {
			f := newRefinerReviewFixture(t)
			raw := f.raw(t, "Selected raw")
			proposals := f.propose(t, []core.Ref{raw}, data.ProposedItem{Title: "First"}, data.ProposedItem{Title: "Second"})
			f.workRow(t, raw)
			f.driver.Keys(refinerReviewKey)
			if f.app.Modal() != refinerReviewScope {
				t.Fatalf("raw review key did not open review: %s", f.app.Status())
			}
			f.driver.Keys("ctrl+n", "space")
			f.driver.Keys(action.key)
			if action.command == cmdRefinerApproveQueue {
				if f.app.activePicker(queueNamePickerID) == nil {
					t.Fatal("publish did not open queue picker")
				}
				f.driver.Keys("q")
				if f.app.Modal() != refinerReviewScope || !isOpenRefinerProposal(f.get(t, proposals[0].Ref())) {
					t.Fatalf("queue picker cancel changed review state: %s", f.app.Status())
				}
				f.driver.Keys(action.key, "enter")
			}
			if f.app.Modal() != "" {
				t.Fatalf("publish left %q open: %s", f.app.Modal(), f.app.Status())
			}
			assertRefinerSettlement(t, f, action.command, proposals[0].Ref())
			if action.command == cmdRefinerLeaveRaw {
				assertRefinerSettlement(t, f, action.command, proposals[1].Ref())
				if !isRefinerReviewSource(f.get(t, raw)) {
					t.Fatal("leave raw archived original wording")
				}
			} else if got := f.get(t, proposals[1].Ref()); !isOpenRefinerProposal(got) {
				t.Fatalf("unchecked item changed: %+v", got)
			}
		})
	}
}
