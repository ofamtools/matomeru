package app

import (
	"slices"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/widgets/form"
	"ofam.dev/ochazuke/widgets/modal"
	"ofam.dev/ochazuke/widgets/picker"
)

const cmdQueueAgentEdit = "queue.agent.edit"

func (a *App) queueAgentEdit(s core.State, _ core.Command) core.StepResult {
	projectID := a.queueScope(s)
	snap := a.syncQueue(projectID)
	name := a.queue.active
	rec := snap.queueRecord(name)
	values := map[string]any{}
	if rec != nil {
		values = rec.MergedFields()
	}
	schema := a.schema(data.KindQueue)
	catalogs := a.AgentCatalogs()
	choices := map[string][]string{
		data.FieldQueueAgentProfile:  {""},
		data.FieldQueuePromptSegment: {""},
	}
	for _, profile := range catalogs.Profiles.List(false) {
		choices[data.FieldQueueAgentProfile] = append(choices[data.FieldQueueAgentProfile], profile.ID)
	}
	for _, segment := range catalogs.Segments.List("") {
		choices[data.FieldQueuePromptSegment] = append(choices[data.FieldQueuePromptSegment], segment.ID)
	}
	fields := []string{data.FieldQueueAgentProfile, data.FieldQueuePromptSegment, data.FieldQueuePromptOverride, data.FieldQueueApprovalMode}
	specs := make([]core.ParamSpec, 0, len(fields))
	initial := make(map[string]any, len(fields))
	for _, key := range fields {
		field, _ := schema.Field(key)
		spec := field.ParamSpec()
		current := strings.TrimSpace(data.Text(values[key]))
		if ids, ok := choices[key]; ok {
			if !slices.Contains(ids, current) {
				ids = append(ids, current)
			}
			spec.Enum = ids
		}
		initial[key] = spec.Default
		if current != "" {
			initial[key] = current
		}
		specs = append(specs, spec)
	}
	title := "Queue agent · " + name
	fm := form.New(title, specs, initial)
	fm.SubmitRow, fm.SubmitLabel, fm.Wrap = true, "Save queue agent", a.wrapInputs()
	m := modal.NewFormModal(fm, modal.FormOptions{
		ID:            cmdQueueAgentEdit,
		DisableDrafts: true,
		OnCommand:     a.pickQueueAgentSetting,
		OnSubmit: func(vals map[string]any) modal.Result {
			return a.saveQueueAgentSettings(rec, name, projectID, initial, vals)
		},
	})
	a.say("p chooses a catalog entry · ctrl+s saves")
	return core.Next(a.pushModal(s, m))
}

func (a *App) pickQueueAgentSetting(fm *form.Model, cmd core.Command) (modal.Result, bool) {
	if cmd.ID != form.CmdPick || fm.ActiveIdx < 0 || fm.ActiveIdx >= len(fm.Specs) {
		return modal.Result{}, false
	}
	spec := fm.Specs[fm.ActiveIdx]
	if len(spec.Enum) == 0 {
		return modal.Result{}, false
	}
	items := make([]picker.Item, 0, len(spec.Enum))
	for _, id := range spec.Enum {
		title := id
		if title == "" {
			title = "None"
		}
		items = append(items, picker.Item{ID: id, Title: title})
	}
	pm := picker.New(spec.Name, items)
	pm.MatchMode = a.matchMode()
	if i := slices.Index(spec.Enum, data.Text(fm.Values[spec.Name])); i >= 0 {
		pm.SelectedIdx = i
	}
	m := a.newPickerModal(pm, modal.PickerOptions{
		ID: cmdQueueAgentEdit + ".pick",
		OnConfirm: func(item picker.Item) modal.Result {
			fm.SetValue(spec.Name, item.ID)
			return modal.Result{Handled: true, Close: true, CloseReason: modal.CloseSubmit}
		},
	})
	return modal.Result{Handled: true, Push: m}, true
}

func (a *App) saveQueueAgentSettings(rec *data.Record, name, projectID string, initial, vals map[string]any) modal.Result {
	updates := make(map[string]any, len(vals))
	for key, original := range initial {
		if data.Text(vals[key]) != data.Text(original) {
			updates[key] = vals[key]
		}
	}
	saved := modal.Result{Handled: true, Close: true, CloseReason: modal.CloseSubmit}
	if len(updates) == 0 {
		a.say("queue agent settings unchanged")
		return saved
	}
	implicit := rec == nil
	if implicit {
		var err error
		rec, err = a.Store.EnsureNamedQueue(name, projectID, updates, User)
		if err != nil {
			a.fail("save queue agent", err)
			return modal.Result{Handled: true}
		}
	}
	_, change, err := a.Store.Patch(data.PatchInput{Ref: rec.Ref(), Fields: updates, IfRevision: rec.ChangeSetNumber}, User)
	if err != nil {
		a.fail("save queue agent", err)
		return modal.Result{Handled: true}
	}
	a.invalidateQueueViews()
	if implicit && change == nil {
		a.say("saved queue agent · u undoes")
	} else {
		a.wrote("saved queue agent", change, nil)
	}
	return saved
}
