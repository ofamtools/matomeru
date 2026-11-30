package app

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"sync"
	"time"
	"weak"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/form"
	"ofam.dev/ochazuke/widgets/modal"
	"ofam.dev/ochazuke/widgets/picker"
	"ofam.dev/ochazuke/widgets/tree"
)

const (
	refinerReviewScope     = "refiner.review"
	cmdRefinerReviewMove   = "refiner.review.move"
	cmdRefinerReviewCommit = "refiner.review.commit"
	refinerReviewDebounce  = 350 * time.Millisecond
)

var refinerLineageKinds = []string{data.RelDerivedFrom, data.RelSplitFrom, data.RelJoinedFrom}

var refinerReviewActions = []struct{ key, command, label string }{
	{refinerApproveKey, cmdRefinerApprove, "Approve"},
	{refinerQueueKey, cmdRefinerApproveQueue, "Approve & Queue"},
	{refinerRawKey, cmdRefinerLeaveRaw, "Leave raw"},
	{refinerDenyKey, cmdRefinerDeny, "Deny"},
}

func refinerModalBindings() []core.Binding {
	out := []core.Binding{
		with(bind(ModeForm, refinerReviewScope, "ctrl+n", cmdRefinerReviewMove, "next proposal"), map[string]any{"dir": "next"}),
		with(bind(ModeForm, refinerReviewScope, "ctrl+p", cmdRefinerReviewMove, "previous proposal"), map[string]any{"dir": "prev"}),
		when(with(bind(ModeFormEdit, refinerReviewScope, "shift+enter", form.CmdInsert, "insert line break"), map[string]any{"text": "\n"}), `facts.field == "description"`),
		with(bind(ModeFormEdit, refinerPromptScope, "shift+enter", form.CmdInsert, "insert line break"), map[string]any{"text": "\n"}),
	}
	for _, action := range refinerReviewActions {
		out = append(out, when(bind(ModeForm, refinerReviewScope, action.key, action.command, action.label), "facts.hasCheckedProposals"))
	}
	return out
}

type refinerReviewIndex struct {
	revision int64
	err      error
	items    map[core.Ref]data.Record
	sources  map[core.Ref][]core.Ref
	proposed map[core.Ref][]core.Ref
}

var refinerReviewIndexes = struct {
	sync.Mutex
	stores map[weak.Pointer[data.Store]]refinerReviewIndex
}{stores: map[weak.Pointer[data.Store]]refinerReviewIndex{}}

// Batch the source fact for all outlines once per store revision.
func (a *App) refinerReviewIndex() (refinerReviewIndex, error) {
	key, revision := weak.Make(a.Store), a.storeRev()
	refinerReviewIndexes.Lock()
	defer refinerReviewIndexes.Unlock()
	if cached, ok := refinerReviewIndexes.stores[key]; ok && cached.revision == revision {
		return cached, cached.err
	}
	for old := range refinerReviewIndexes.stores {
		if old.Value() == nil {
			delete(refinerReviewIndexes.stores, old)
		}
	}
	index, err := loadRefinerReviewIndex(a.Store, revision)
	index.err = err
	refinerReviewIndexes.stores[key] = index
	return index, err
}

func loadRefinerReviewIndex(store *data.Store, revision int64) (refinerReviewIndex, error) {
	index := refinerReviewIndex{
		revision: revision, items: map[core.Ref]data.Record{}, sources: map[core.Ref][]core.Ref{}, proposed: map[core.Ref][]core.Ref{},
	}
	links, err := store.RelationsOfKinds(refinerLineageKinds...)
	if err != nil {
		return index, err
	}
	var refs []core.Ref
	for _, link := range links {
		refs = append(refs, link.From)
	}
	records := store.ResolveRefs(refs)
	for _, link := range links {
		proposal := records[link.From]
		if !isOpenRefinerProposal(proposal) || !data.IsTaskRef(link.To) {
			continue
		}
		index.items[link.From] = proposal
		index.sources[link.From] = append(index.sources[link.From], link.To)
		index.proposed[link.To] = append(index.proposed[link.To], link.From)
	}
	return index, nil
}

func isOpenRefinerProposal(rec data.Record) bool {
	return data.IsTaskRef(rec.Ref()) && rec.ArchiveStatus == data.ArchiveActive &&
		data.Readiness(rec) == data.ReadinessProposed && !data.IsIdea(rec)
}

func isRefinerReviewSource(rec data.Record) bool {
	return rec.ArchiveStatus == data.ArchiveActive && data.CanRefine(rec) && !data.IsIdea(rec)
}

func (a *App) applyRefinerSourceFact(rec data.Record, node *tree.Node) {
	node.Facts["hasOpenProposals"] = false
	if a.Store != nil && isRefinerReviewSource(rec) {
		index, _ := a.refinerReviewIndex()
		node.Facts["hasOpenProposals"] = len(index.proposed[rec.Ref()]) > 0
	}
}

type refinerReviewRow struct {
	source core.Ref
	item   core.Ref
}

type refinerReviewModal struct {
	*modal.FormModal
	app       *App
	rows      []refinerReviewRow
	items     map[core.Ref]data.Record
	sources   map[core.Ref][]core.Ref
	sourceRec map[core.Ref]data.Record
	features  map[core.Ref][]string
	checked   map[core.Ref]bool
	active    int
	multi     bool
	editSeq   uint64
}

func (a *App) openRefinerReview(s core.State, cmd core.Command) core.StepResult {
	if a.Store == nil {
		a.say("refiner: no store")
		return core.Next(s)
	}
	index, err := a.refinerReviewIndex()
	if err != nil {
		a.fail("refiner review", err)
		return core.Next(s)
	}
	refs, multi := a.targetRefs(s, cmd)
	projectID := a.defaultCaptureProjectID(s)
	if multi || cmd.Target != nil || len(cmd.Targets) > 0 {
		projectID = ""
	}
	if len(cmd.Targets) > 0 {
		refs = cmd.Targets
	}
	items, err := a.refinerReviewItems(index, refs, projectID)
	if err != nil {
		a.fail("refiner review", err)
		return core.Next(s)
	}
	if len(items) == 0 {
		a.say("no open refinement proposals")
		return core.Next(s)
	}
	review, err := a.newRefinerReview(index, items, multi)
	if err != nil {
		a.fail("refiner review", err)
		return core.Next(s)
	}
	return core.Next(a.pushModal(s, review))
}

func (a *App) refinerReviewItems(index refinerReviewIndex, refs []core.Ref, projectID string) (map[core.Ref]data.Record, error) {
	items := map[core.Ref]data.Record{}
	for ref, record := range a.Store.ResolveRefs(refs) {
		if isOpenRefinerProposal(record) {
			items[ref] = record
		}
		if isRefinerReviewSource(record) {
			for _, proposal := range index.proposed[ref] {
				items[proposal] = index.items[proposal]
			}
		}
	}
	if len(items) > 0 || projectID == "" {
		return items, nil
	}
	scope, err := a.Store.ProjectScope(projectID, nil, true)
	if err != nil {
		return nil, err
	}
	for _, record := range scope.Tasks {
		if isOpenRefinerProposal(record) {
			items[record.Ref()] = record
		}
	}
	return items, nil
}

func (a *App) newRefinerReview(index refinerReviewIndex, items map[core.Ref]data.Record, multi bool) (*refinerReviewModal, error) {
	review := &refinerReviewModal{
		app: a, multi: multi, items: items, sources: index.sources, checked: map[core.Ref]bool{}, features: map[core.Ref][]string{},
	}
	var sources []core.Ref
	for ref := range items {
		features, err := data.FeaturesOf(a.Store, ref)
		if err != nil {
			return nil, err
		}
		for _, feature := range features {
			review.features[ref] = append(review.features[ref], feature.Text("title"))
		}
		sources = append(sources, index.sources[ref]...)
		review.checked[ref] = true
	}
	review.sourceRec = a.Store.ResolveRefs(sources)
	review.rows = review.groupedRows()
	review.FormModal = modal.NewFormModal(review.newForm(), modal.FormOptions{
		ID: refinerReviewScope, Title: "Refinement review", WidthPct: 88, HeightPct: 86,
		DisableDrafts: true, DisableSubmit: true,
		RenderBody: review.body,
		OnCommand:  review.command,
		OnClose:    func(modal.CloseReason) { review.commitEdits() },
	})
	return review, nil
}

func (m *refinerReviewModal) groupedRows() []refinerReviewRow {
	var rows []refinerReviewRow
	for item := range m.items {
		if len(m.sources[item]) == 0 {
			rows = append(rows, refinerReviewRow{item: item})
		}
		for _, source := range m.sources[item] {
			rows = append(rows, refinerReviewRow{source: source, item: item})
		}
	}
	slices.SortFunc(rows, m.compareRows)
	return slices.Compact(rows)
}

func (m *refinerReviewModal) compareRows(left, right refinerReviewRow) int {
	return cmp.Or(cmp.Compare(m.sourceTitle(left.source), m.sourceTitle(right.source)),
		cmp.Compare(left.source.ID, right.source.ID),
		cmp.Compare(m.items[left.item].Text("title"), m.items[right.item].Text("title")),
		cmp.Compare(left.item.ID, right.item.ID))
}

func (m *refinerReviewModal) sourceTitle(ref core.Ref) string {
	return cmp.Or(m.sourceRec[ref].Text("title"), ref.ID, "Unlinked proposal")
}

func (m *refinerReviewModal) activeRef() core.Ref { return m.rows[m.active].item }

func (m *refinerReviewModal) newForm() *form.Model {
	ref := m.activeRef()
	item := m.items[ref]
	fm := form.New("", []core.ParamSpec{
		{Name: "checked", Type: core.ParamBool},
		{Name: "title", Type: core.ParamString, Required: true},
		{Name: "description", Type: core.ParamString},
	}, map[string]any{"checked": m.checked[ref], "title": item.Text("title"), "description": item.Text("description")})
	fm.Wrap, fm.SubmitLabel = true, "change field · edits apply automatically"
	return fm
}

func (m *refinerReviewModal) body(fm *form.Model, focusID string) ui.ViewNode {
	rows := make([]views.RefinerReviewRow, 0, len(m.rows))
	for _, row := range m.rows {
		rows = append(rows, views.RefinerReviewRow{
			Group: row.source.ID, Source: m.sourceTitle(row.source), Title: m.items[row.item].Text("title"),
			Change: m.items[row.item].Text(data.FieldTaskType), Checked: m.checked[row.item],
		})
	}
	hints := make([]ui.ActionHint, 0, len(refinerReviewActions))
	for _, action := range refinerReviewActions {
		hints = append(hints, ui.ActionHint{Key: action.key, Label: action.label, Command: action.command})
	}
	return views.RefinerReviewBody(refinerReviewScope, rows, m.active, len(m.checked), m.features[m.activeRef()], hints, fm.View(focusID))
}

func (m *refinerReviewModal) command(fm *form.Model, cmd core.Command) (modal.Result, bool) {
	switch cmd.ID {
	case cmdRefinerReviewMove:
		if !m.commitEdits() {
			return modal.Result{Handled: true}, true
		}
		delta := 1
		if cmd.Arg("dir") == "prev" {
			delta = -1
		}
		m.active = (m.active + delta + len(m.rows)) % len(m.rows)
		*fm = *m.newForm()
		return modal.Result{Handled: true, Mode: m.Mode()}, true
	case modal.CmdCancel:
		if !m.commitEdits() {
			return modal.Result{Handled: true}, true
		}
	}
	return modal.Result{}, false
}

func (m *refinerReviewModal) Handle(cmd core.Command) modal.Result {
	fm := m.Model()
	beforeTitle, beforeDescription := fm.Values["title"], fm.Values["description"]
	result := m.FormModal.Handle(cmd)
	ref := m.activeRef()
	if checked, _ := fm.Values["checked"].(bool); checked {
		m.checked[ref] = true
	} else {
		delete(m.checked, ref)
	}
	if cmd.ID != cmdRefinerReviewMove && (beforeTitle != fm.Values["title"] || beforeDescription != fm.Values["description"]) {
		result.Effects = append(result.Effects, m.debounceEdit())
	}
	return result
}

type refinerReviewEdit struct {
	review *refinerReviewModal
	seq    uint64
}

func (m *refinerReviewModal) debounceEdit() core.Effect {
	m.editSeq++
	edit := refinerReviewEdit{review: m, seq: m.editSeq}
	return core.AsyncEffect{Slot: refinerReviewScope, Command: cmdRefinerReviewCommit, Run: func(ctx context.Context) (any, error) {
		timer := time.NewTimer(refinerReviewDebounce)
		defer timer.Stop()
		select {
		case <-timer.C:
			return edit, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}}
}

func (a *App) commitRefinerReviewEffect(s core.State, cmd core.Command) core.StepResult {
	edit, ok := cmd.Args["value"].(refinerReviewEdit)
	if ok && edit.seq == edit.review.editSeq {
		edit.review.commitEdits()
	}
	return core.Next(s)
}

func (m *refinerReviewModal) commitEdits() bool {
	m.editSeq++
	ref := m.activeRef()
	item := m.items[ref]
	title, _ := m.Model().Values["title"].(string)
	description, _ := m.Model().Values["description"].(string)
	fields := map[string]any{}
	if title = strings.TrimSpace(title); title != item.Text("title") {
		if title == "" {
			m.app.say("a proposal needs a title")
			return false
		}
		fields["title"] = title
	}
	if description != item.Text("description") {
		fields["description"] = description
	}
	if len(fields) == 0 {
		return true
	}
	record, cs, err := m.app.Store.Patch(data.PatchInput{
		Ref: ref, Fields: fields, IfRevision: item.ChangeSetNumber, Summary: "edit refinement proposal",
	}, User)
	if err == nil {
		m.items[ref] = *record
	}
	m.app.wrote("edited proposal", cs, err)
	return err == nil
}

func (m *refinerReviewModal) publishRefs(command string) []core.Ref {
	var refs []core.Ref
	seen := map[core.Ref]bool{}
	for _, row := range m.rows {
		if !m.checked[row.item] {
			continue
		}
		if command == cmdRefinerLeaveRaw {
			if seen[row.source] || !isRefinerReviewSource(m.sourceRec[row.source]) {
				continue
			}
			refs = append(refs, row.source)
			seen[row.source] = true
		} else if !seen[row.item] {
			refs = append(refs, row.item)
			seen[row.item] = true
		}
	}
	return refs
}

func (a *App) pickRefinerQueue(s core.State, refs []core.Ref, multi bool) core.State {
	if len(refs) == 0 {
		a.say("refiner: select at least one proposal")
		return s
	}
	projectID := a.Store.RootTaskID(refs[0].ID)
	items := slices.DeleteFunc(buildRichQueuePickerItems(a.queueSnapshot(projectID).queues), func(item picker.Item) bool {
		return item.Data.(queueAddChoice).mode != data.EnqueueModeAdd
	})
	pm := picker.New("Approve & Queue", items)
	pm.MatchMode = a.matchMode()
	pm.Placeholder = "pick a queue"
	return a.pushModal(s, a.newPickerModal(pm, modal.PickerOptions{
		ID: queueNamePickerID, PageSize: 12,
		OnConfirm: func(item picker.Item) modal.Result {
			choice := item.Data.(queueAddChoice)
			return modal.Result{Close: true, CloseReason: modal.CloseSubmit, Emit: []core.Command{{
				ID: cmdRefinerApproveQueue, Targets: refs, Args: map[string]any{"queue": choice.queue, "visual": multi},
			}}}
		},
	}))
}
