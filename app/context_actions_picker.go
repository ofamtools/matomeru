package app

import (
	"fmt"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/modal"
	"ofam.dev/ochazuke/widgets/picker"
)

// The record actions picker (;) has two levels, each its own modal:
//
//	record.actions        the context chain of the focus, each item followed
//	                      by its direct relations (scope record.actions.targets)
//	record.actions.verbs  the actions of the record highlighted in level 1
//	                      (scope record.actions.verbs)
//
// Level 2 is pushed on top of level 1, so stepping back finds level 1 as it
// was left. Running an action closes both and targets the highlighted record.
const (
	recordActionsModalID      = "record.actions"
	recordActionsTargetsScope = "record.actions.targets"
	recordActionsVerbsModalID = "record.actions.verbs"
	recordActionsVerbsScope   = "record.actions.verbs"
	recordActionsSource       = "record.actions"

	// The catalog motions the picker's key rows (app/bindings/context_actions.json)
	// run: right drills into the highlighted record, left steps back.
	recordActionsDrillVerb = "motion.right"
	recordActionsBackVerb  = "motion.left"

	defaultContextRelationsLimit = 8
	minContextRelationsLimit     = 1
	maxContextRelationsLimit     = 50

	contextRoleFocused = "focused"
	contextRoleContext = "context"
)

// contextActionTarget is one row of level 1: a record actions can run on.
// owner is set on a direct relation and names the chain item it hangs under.
type contextActionTarget struct {
	ref   core.Ref
	role  string // focused, context, or the relation's label
	owner *core.Ref
}

func (a *App) contextChainPickerEnabled() bool {
	return a == nil || a.cfg == nil || a.cfg.Settings == nil || a.cfg.Settings.Bool(SetActionsContextChainPicker, true)
}

func (a *App) contextRelationsLimit() int {
	limit := defaultContextRelationsLimit
	if a != nil && a.cfg != nil && a.cfg.Settings != nil {
		limit = a.cfg.Settings.Int(SetActionsContextRelationsLimit, defaultContextRelationsLimit)
	}
	return min(max(limit, minContextRelationsLimit), maxContextRelationsLimit)
}

// contextActionsOpen opens level 1 of the record actions picker.
func (a *App) contextActionsOpen(s core.State, c core.Command) core.StepResult {
	chain := a.contextActionChain(s, c)
	if len(chain) == 0 {
		a.say("no focused record")
		return core.Next(s)
	}
	pm := picker.New("Actions · "+a.title(chain[0]), a.contextActionTargetItems(chain))
	pm.Placeholder = "record to act on · l/enter lists its actions"
	m := a.newPickerModal(pm, modal.PickerOptions{
		ID:       recordActionsModalID,
		Scope:    recordActionsTargetsScope,
		PageSize: 14,
		Facts:    contextActionTargetFacts,
		OnCommand: func(p *picker.Model, cmd core.Command) (modal.Result, bool) {
			if cmd.ID != recordActionsDrillVerb {
				return modal.Result{}, false
			}
			it, ok := p.Focused()
			if !ok {
				return modal.Result{Handled: true}, true
			}
			return a.contextActionsDrill(s, it), true
		},
		OnConfirm: func(it picker.Item) modal.Result { return a.contextActionsDrill(s, it) },
	})
	return core.Next(a.pushModal(s, m))
}

// contextActionChain is the records of the context chain, innermost first:
// the command's subject, then the subject of every enclosing frame.
func (a *App) contextActionChain(s core.State, c core.Command) []core.Ref {
	var chain []core.Ref
	seen := map[core.Ref]bool{}
	add := func(ref core.Ref) {
		if ref.ID == "" || seen[ref] {
			return
		}
		seen[ref] = true
		chain = append(chain, ref)
	}
	if ref, ok := a.subject(s, c); ok {
		add(ref)
	}
	for _, f := range ui.ContextChain(a.View(s), s.ActiveFrame().FocusID, a.Shell.AppFacts(s)) {
		if f.Subject != nil {
			add(*f.Subject)
		}
	}
	return chain
}

// contextDirectRelations lists the records one step from ref: the values of
// its ref fields in schema order, then its relation edges in both directions.
// It stops at limit and reports how many more candidates it did not list.
func (a *App) contextDirectRelations(ref core.Ref, limit int) (shown []contextActionTarget, more int) {
	candidates := a.contextRelationCandidates(ref)
	for i, cand := range candidates {
		if len(shown) == limit {
			return shown, len(candidates) - i
		}
		if _, ok := a.resolveRecord(cand.ref); ok {
			shown = append(shown, cand)
		}
	}
	return shown, 0
}

func (a *App) contextRelationCandidates(ref core.Ref) []contextActionTarget {
	var out []contextActionTarget
	seen := map[core.Ref]bool{ref: true}
	add := func(other core.Ref, label string) {
		if other.Kind == "" || other.ID == "" || seen[other] {
			return
		}
		seen[other] = true
		owner := ref
		out = append(out, contextActionTarget{ref: other, role: label, owner: &owner})
	}
	if rec, ok := a.resolveRecord(ref); ok {
		for _, f := range a.schema(ref.Kind).Fields {
			if f.Type != core.ParamRef {
				continue
			}
			if other, ok := data.AsRef(rec.Fields[f.Name]); ok {
				add(other, f.Name)
			}
		}
	}
	rels, _ := a.Store.Related(ref, "", data.Both)
	for _, rel := range rels {
		add(rel.Other(ref), relationEdgeLabel(rel, ref))
	}
	return out
}

func relationEdgeLabel(rel data.Relation, ref core.Ref) string {
	if rel.From == ref {
		return rel.Kind + " →"
	}
	return "← " + rel.Kind
}

func (a *App) contextActionTargetItems(chain []core.Ref) []picker.Item {
	limit := a.contextRelationsLimit()
	var items []picker.Item
	for i, ref := range chain {
		role := contextRoleContext
		if i == 0 {
			role = contextRoleFocused
		}
		relations, more := a.contextDirectRelations(ref, limit)
		head := a.contextActionTargetItem(contextActionTarget{ref: ref, role: role})
		if more > 0 {
			head.Badges = append(head.Badges, ui.Badge{Text: fmt.Sprintf("+%d more relations", more), Tone: "muted"})
		}
		items = append(items, head)
		for _, rel := range relations {
			items = append(items, a.contextActionTargetItem(rel))
		}
	}
	return items
}

func (a *App) contextActionTargetItem(t contextActionTarget) picker.Item {
	schema := a.schema(t.ref.Kind)
	title := data.RefText(t.ref)
	if rec, ok := a.resolveRecord(t.ref); ok {
		title = views.Title(schema, *rec)
	}
	title = strings.TrimSpace(schema.Icon + " " + title)
	id := "chain/" + data.RefText(t.ref)
	if t.owner != nil {
		id = "rel/" + data.RefText(*t.owner) + "/" + data.RefText(t.ref)
		title = "  └ " + title
	}
	ref := t.ref
	return picker.Item{
		ID:       id,
		Title:    title,
		Subtitle: t.role + " · " + schema.Title,
		Keywords: []string{t.ref.Kind, schema.Title, t.role, data.RefText(t.ref)},
		Ref:      &ref,
		Data:     t,
	}
}

// contextActionTargetFacts says what the highlighted row of level 1 is.
func contextActionTargetFacts(pm *picker.Model) map[string]any {
	facts := map[string]any{"query": pm.Query, "targetCount": len(pm.Items)}
	it, ok := pm.Focused()
	if !ok {
		return facts
	}
	if t, ok := it.Data.(contextActionTarget); ok {
		facts["targetKind"] = t.ref.Kind
		facts["targetRef"] = data.RefText(t.ref)
		facts["targetRole"] = t.role
		facts["targetIsRelation"] = t.owner != nil
	}
	return facts
}

// contextActionsDrill pushes level 2 for the record of a level 1 row.
func (a *App) contextActionsDrill(s core.State, it picker.Item) modal.Result {
	t, ok := it.Data.(contextActionTarget)
	if !ok {
		return modal.Result{Handled: true}
	}
	items := a.recordActionItems(s, t.ref)
	if len(items) == 0 {
		return modal.Result{Handled: true, Status: "no actions for " + a.title(t.ref), SetStatus: true}
	}
	a.viewMemo.overlayGen++
	return modal.Result{Handled: true, Push: a.contextActionsVerbsModal(t.ref, items)}
}

// contextActionsVerbsModal is level 2: the actions of target. Confirming one
// closes level 1 as well and runs the action on target.
func (a *App) contextActionsVerbsModal(target core.Ref, items []picker.Item) *modal.PickerModal {
	pm := picker.New("Actions · "+a.title(target), items)
	pm.Placeholder = "action for this " + strings.ToLower(a.schema(target.Kind).Title) + " · h back to refs"
	return a.newPickerModal(pm, modal.PickerOptions{
		ID:       recordActionsVerbsModalID,
		Scope:    recordActionsVerbsScope,
		PageSize: 10,
		Ref:      &target,
		OnCommand: func(_ *picker.Model, cmd core.Command) (modal.Result, bool) {
			if cmd.ID != recordActionsBackVerb {
				return modal.Result{}, false
			}
			a.viewMemo.overlayGen++
			return modal.Result{Handled: true, Close: true, CloseReason: modal.CloseCancel}, true
		},
		OnConfirm: func(picked picker.Item) modal.Result {
			r := target
			var args map[string]any
			if p, ok := picked.Data.(recordActionPayload); ok {
				args = p.args
			}
			a.nav.Registers.SetSpecial(core.RegCommand, picked.Title)
			a.afterModal(func(st core.State) core.State {
				st, _ = a.modals.Close(st, recordActionsModalID, modal.CloseSubmit)
				return st
			})
			return modal.Result{
				Handled:     true,
				Close:       true,
				CloseReason: modal.CloseSubmit,
				Emit: []core.Command{{
					ID:     picked.ID,
					Target: &r,
					Args:   args,
					Source: recordActionsSource,
					Actor:  User,
				}},
			}
		},
	})
}
