package app

import (
	"slices"
	"strconv"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/form"
	"ofam.dev/ochazuke/widgets/input"
	"ofam.dev/ochazuke/widgets/modal"
)

// In-place editing on the record page (the Show tab, the index pane and the
// record page modal draw the same rows): enter on a property row edits it by
// its type, one editor per field kind (fieldEditors), each writing one
// data.Store.ApplyProps (or relate/unrelate) per change, undoable with u.
// Every property is edited the same way: a noun's field, a star, a pin, the
// record's ID or its kind. Setting show.inlineEdit off sends enter back to
// the edit form.
const (
	ModeFieldEdit = "field-edit"

	CmdRecordFieldEdit     = "record.field.edit"
	CmdRecordFieldToggle   = "record.field.toggle"
	CmdRecordRelationEdit  = "record.relation.edit"
	CmdFieldEditInsert     = "field.edit.insert"
	CmdFieldEditBackspace  = "field.edit.backspace"
	CmdFieldEditNewline    = "field.edit.newline"
	CmdFieldEditCommit     = "field.edit.commit"
	CmdFieldEditCancel     = "field.edit.cancel"
	recordFieldEnumModalID = "record.field.enum"
	recordFieldRefModalID  = "record.field.ref"
)

// fieldEditState is the inline text editor open on one record page row.
type fieldEditState struct {
	ref        core.Ref
	field, row string // row: the field, or "field.key" for part of an object
	spec       data.FieldSpec
	in         *input.Model
	prevMode   string
}

// fieldTarget is the record page row a field verb acts on.
type fieldTarget struct {
	ref        core.Ref
	field, row string
	spec       data.FieldSpec
	value      any // the row's current value
	facts      map[string]any
}

func (a *App) registerFieldEditHandlers() {
	a.handle(CmdRecordFieldEdit, a.recordFieldEdit)
	a.handle(CmdRecordFieldToggle, a.recordFieldToggle)
	a.handle(CmdRecordRelationEdit, a.recordRelationEdit)
	a.handle(CmdFieldEditInsert, func(s core.State, c core.Command) core.StepResult {
		return a.fieldEditInput(s, func(in *input.Model) {
			in.HandleCommand(core.Command{ID: input.CmdInsert, Args: map[string]any{"text": c.Arg("text")}})
		})
	})
	a.handle(CmdFieldEditBackspace, func(s core.State, _ core.Command) core.StepResult {
		return a.fieldEditInput(s, func(in *input.Model) { in.HandleKey("backspace") })
	})
	a.handle(CmdFieldEditNewline, func(s core.State, _ core.Command) core.StepResult {
		return a.fieldEditInput(s, func(in *input.Model) { in.HandleKey("enter") })
	})
	a.handle(CmdFieldEditCommit, a.fieldEditCommit)
	a.handle(CmdFieldEditCancel, a.fieldEditCancel)
	a.registerRelationOrder()
}

// focusedFieldTarget reads the focused record page row: the record the page
// shows, the row's field and the field's current value.
func (a *App) focusedFieldTarget(s core.State) (fieldTarget, bool) {
	ref, ok := a.shownInFocus(s)
	if !ok {
		return fieldTarget{}, false
	}
	root := a.View(s)
	n := root.Find(s.ActiveFrame().FocusID)
	if n == nil {
		return fieldTarget{}, false
	}
	t := fieldTarget{ref: ref, facts: n.Facts}
	t.field, _ = n.Facts["field"].(string)
	t.row, _ = n.Facts["subField"].(string)
	if t.row == "" {
		t.row = t.field
	}
	if t.field == "" {
		return t, false
	}
	t.spec = a.Store.Registry().PropertySpec(ref.Kind, t.field)
	if rec, err := a.Store.Get(ref); err == nil {
		t.value = objectPart(a.propertyValues(*rec)[t.field], t.field, t.row)
	}
	return t, true
}

// propertyValues is every property of rec by name: its fields with the
// universal properties (data.UniversalValues) laid over them.
func (a *App) propertyValues(rec data.Record) map[string]any {
	out := rec.MergedFields()
	statuses, _ := a.Store.WorkspaceStatusValues(rec.Ref())
	for name, v := range data.UniversalValues(rec, statuses) {
		key := data.PropertyKey(rec.Kind, name) // "*.name": always the universal one
		if _, own := out[name]; !own {
			out[name] = v
		}
		out[key] = v
	}
	return out
}

// fieldEditors is the editor for each field kind (form.KindFor of the
// field's spec); every other kind edits inline as text.
var fieldEditors = map[form.FieldKind]func(a *App, s core.State, t fieldTarget) core.StepResult{
	form.KindBool: (*App).toggleField,
	form.KindEnum: (*App).pickEnumField,
	form.KindRef:  (*App).pickRefField,
}

// recordFieldEdit edits the focused row in place by its type.
func (a *App) recordFieldEdit(s core.State, _ core.Command) core.StepResult {
	t, ok := a.focusedFieldTarget(s)
	if !ok {
		a.say("not on a field")
		return core.Next(s)
	}
	if toggle, _ := t.facts["toggle"].(bool); toggle {
		return a.toggleField(s, t)
	}
	kind := form.KindFor(t.spec.ParamSpec())
	if _, isRef := data.AsRef(t.value); isRef || len(t.spec.RefKinds) > 0 || t.facts["refField"] == true {
		kind = form.KindRef
	}
	if t.row != t.field {
		kind = form.KindText // a part of an object edits that key only
	}
	if edit, ok := fieldEditors[kind]; ok {
		return edit(a, s, t)
	}
	return a.startInlineEdit(s, t)
}

// recordFieldToggle toggles the focused two-state row (a bool property or a
// badge-styled enum).
func (a *App) recordFieldToggle(s core.State, _ core.Command) core.StepResult {
	t, ok := a.focusedFieldTarget(s)
	if !ok {
		return core.Next(s)
	}
	return a.toggleField(s, t)
}

func (a *App) toggleField(s core.State, t fieldTarget) core.StepResult {
	on, _ := t.facts["on"].(bool)
	var next any = !on
	if st := t.spec.Style; st != nil && st.Display == data.FieldDisplayBadge && st.On != "" {
		next = st.On
		if on {
			next = nilIfEmpty(st.Off)
		}
	}
	a.patchFieldRow(t.ref, t.field, t.row, next)
	return core.Next(s)
}

// pickEnumField opens the enum autocomplete picker over the page; a pick
// writes the value and closes it.
func (a *App) pickEnumField(s core.State, t fieldTarget) core.StepResult {
	req := form.EnumRequest{Field: t.field, Choices: t.spec.Enum, Current: data.Text(t.value), Required: t.spec.Required}
	m := modal.EnumPicker(recordFieldEnumModalID, req, func(v string) modal.Result {
		a.patchFieldRow(t.ref, t.field, t.row, nilIfEmpty(v))
		return modal.Result{Handled: true, Close: true, CloseReason: modal.CloseSubmit}
	})
	return core.Next(a.pushModal(s, m))
}

// pickRefField opens the ref picker on a reference field: a pick sets the
// field (or adds to a many-valued one), x removes, X clears.
func (a *App) pickRefField(s core.State, t fieldTarget) core.StepResult {
	selected := currentPickedRefs(t.value)
	if id, isText := t.value.(string); isText && len(selected) == 0 && id != "" && len(t.spec.RefKinds) == 1 {
		selected = []core.Ref{{Kind: t.spec.RefKinds[0], ID: id}} // a text field naming a record by ID
	}
	m := modal.NewRefPicker(modal.RefPickerOptions{
		ID:          recordFieldRefModalID,
		Title:       t.field,
		Field:       t.field,
		Kinds:       t.spec.RefKinds,
		StartKind:   refStartKind(selected, t.spec.RefKinds),
		Multi:       t.spec.Repeatable,
		Selected:    selected,
		Resolver:    a.refResolver(),
		CloseOnPick: a.refPickerCloseOnPick(),
		OnChange: func(ch modal.RefChange) modal.Result {
			a.patchFieldRow(t.ref, t.field, t.row, refFieldValue(ch.Refs, t.spec))
			return modal.Result{Handled: true}
		},
	})
	return core.Next(a.pushModal(s, m))
}

// recordRelationEdit opens the ref picker on the focused relation section:
// picks relate the record, x and X unrelate.
func (a *App) recordRelationEdit(s core.State, _ core.Command) core.StepResult {
	ref, ok := a.shownInFocus(s)
	root := a.View(s)
	n := root.Find(s.ActiveFrame().FocusID)
	if !ok || n == nil {
		return core.Next(s)
	}
	key, _ := n.Facts["sectionKey"].(string)
	snap, err := a.Store.LoadShowSnapshot(ref)
	if err != nil {
		a.fail("relations", err)
		return core.Next(s)
	}
	i := slices.IndexFunc(snap.Sections, func(sec data.ShowSection) bool { return sec.Key == key && sec.RelKind != "" })
	if i < 0 {
		a.say("not on a relation section")
		return core.Next(s)
	}
	sec := snap.Sections[i]
	current := make([]core.Ref, 0, len(sec.Links))
	for _, l := range sec.Links {
		current = append(current, l.Ref)
	}
	var kinds []string
	if sec.TargetKind != "" {
		kinds = []string{sec.TargetKind}
	}
	title := sec.Title
	if title == "" {
		title = sec.RelKind
	}
	m := modal.NewRefPicker(modal.RefPickerOptions{
		ID:          recordFieldRefModalID,
		Title:       title,
		Field:       sec.Key,
		Kinds:       kinds,
		StartKind:   refStartKind(current, kinds),
		Multi:       true,
		Selected:    current,
		Resolver:    a.refResolver(),
		CloseOnPick: a.refPickerCloseOnPick(),
		OnChange: func(ch modal.RefChange) modal.Result {
			current = a.syncRelation(ref, sec, current, ch.Refs)
			return modal.Result{Handled: true}
		},
	})
	return core.Next(a.pushModal(s, m))
}

// syncRelation relates the refs added and unrelates the ones removed, and
// returns the new set.
func (a *App) syncRelation(ref core.Ref, sec data.ShowSection, before, after []core.Ref) []core.Ref {
	ends := func(other core.Ref) (core.Ref, core.Ref) {
		if sec.Direction == data.Incoming {
			return other, ref
		}
		return ref, other
	}
	for _, r := range after {
		if !slices.Contains(before, r) {
			from, to := ends(r)
			if _, _, err := a.Store.Relate(data.RelateInput{From: from, Kind: sec.RelKind, To: to}, User); err != nil {
				a.fail("relate", err)
			}
		}
	}
	for _, r := range before {
		if !slices.Contains(after, r) {
			from, to := ends(r)
			if _, err := a.Store.Unrelate(from, sec.RelKind, to, User); err != nil {
				a.fail("unrelate", err)
			}
		}
	}
	a.viewMemo.gen++
	return slices.Clone(after)
}

// refStartKind is the kind a ref picker opens drilled into: the current
// value's, else the only allowed kind.
func refStartKind(current []core.Ref, kinds []string) string {
	if len(current) > 0 {
		return current[0].Kind
	}
	if len(kinds) == 1 {
		return kinds[0]
	}
	return ""
}

// refFieldValue is what a ref field stores for refs: one ref, a list of
// "kind:id" for a many-valued field, nil when empty.
func refFieldValue(refs []core.Ref, spec data.FieldSpec) any {
	if len(refs) == 0 {
		return nil
	}
	if !spec.Repeatable {
		// A text field that names a record (refKinds on a string) keeps
		// the picked record's ID, so its readers still see a name.
		if spec.Type == core.ParamString {
			return refs[len(refs)-1].ID
		}
		return refs[len(refs)-1]
	}
	out := make([]any, len(refs))
	for i, r := range refs {
		out[i] = data.RefText(r)
	}
	return out
}

// startInlineEdit opens the inline text editor on the focused row.
func (a *App) startInlineEdit(s core.State, t fieldTarget) core.StepResult {
	multiline := t.spec.Type == "" || t.spec.Type == core.ParamString
	in := input.New(data.Text(t.value), multiline)
	in.HandleKey("G") // last line,
	in.HandleKey("A") // insert at its end
	a.fieldEdit = &fieldEditState{ref: t.ref, field: t.field, row: t.row, spec: t.spec, in: in, prevMode: a.Engine.Mode(s)}
	a.viewMemo.gen++
	a.say("editing %s · enter saves · shift+enter newline · esc cancels", t.row)
	return core.Next(withMode(s, ModeFieldEdit))
}

// fieldEditInput applies fn to the open inline editor.
func (a *App) fieldEditInput(s core.State, fn func(*input.Model)) core.StepResult {
	if a.fieldEdit != nil {
		fn(a.fieldEdit.in)
		a.viewMemo.gen++
	}
	return core.Next(s)
}

// fieldEditReadline runs a readline command in the inline editor.
func (a *App) fieldEditReadline(c core.Command) {
	if a.fieldEdit != nil {
		a.fieldEdit.in.HandleCommand(c)
		a.viewMemo.gen++
	}
}

// fieldEditCommit writes the inline editor's value and closes it.
func (a *App) fieldEditCommit(s core.State, _ core.Command) core.StepResult {
	fe := a.fieldEdit
	if fe == nil {
		return core.Next(s)
	}
	value, err := parseFieldText(fe.spec, fe.in.Value())
	if err != nil {
		a.say("%s: %v", fe.row, err)
		return core.Next(s)
	}
	a.patchFieldRow(fe.ref, fe.field, fe.row, value)
	return a.closeFieldEdit(s)
}

// fieldEditCancel closes the inline editor without writing.
func (a *App) fieldEditCancel(s core.State, _ core.Command) core.StepResult {
	a.say("edit cancelled")
	return a.closeFieldEdit(s)
}

func (a *App) closeFieldEdit(s core.State) core.StepResult {
	prev := ModeNormal
	if a.fieldEdit != nil && a.fieldEdit.prevMode != "" {
		prev = a.fieldEdit.prevMode
	}
	a.fieldEdit = nil
	a.viewMemo.gen++
	return core.Next(withMode(s, prev))
}

// fieldEditing reports whether ref has a row open in the inline editor.
func (a *App) fieldEditing(ref core.Ref) bool {
	return a.fieldEdit != nil && a.fieldEdit.ref == ref
}

// decorateFieldEdit draws the inline editor in place of the edited row.
func (a *App) decorateFieldEdit(page *ui.ViewNode, ref core.Ref) {
	fe := a.fieldEdit
	if fe == nil || fe.ref != ref {
		return
	}
	for _, id := range []string{"show.prop." + fe.row, "show.field." + fe.row} {
		n := page.Find(id)
		if n == nil {
			continue
		}
		label, _ := n.Facts["label"].(string)
		if label == "" {
			label = fe.row
		}
		box := fe.in.View(id)
		box.Facts = mergeFacts(box.Facts, n.Facts)
		box.Facts["editing"] = true
		*n = ui.ViewNode{ID: id + ".edit", Kind: ui.KindVStack, Children: []ui.ViewNode{
			text(id+".edit.label", "  "+label+"   enter saves · shift+enter newline · esc cancels", "accent"),
			box,
		}}
		return
	}
}

func mergeFacts(dst, src map[string]any) map[string]any {
	out := make(map[string]any, len(dst)+len(src))
	for k, v := range src {
		out[k] = v
	}
	for k, v := range dst {
		out[k] = v
	}
	return out
}

// parseFieldText turns typed text into the field's value: a number for a
// number field, nil for blank, else the text.
func parseFieldText(spec data.FieldSpec, raw string) (any, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	switch spec.Type {
	case core.ParamInt:
		return strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	case core.ParamFloat:
		return strconv.ParseFloat(strings.TrimSpace(raw), 64)
	}
	return raw, nil
}

// patchFieldRow writes value to the row: the field itself, or one key of an
// object field (the rest of the object kept).
func (a *App) patchFieldRow(ref core.Ref, field, row string, value any) {
	if row != field {
		rec, err := a.Store.Get(ref)
		if err != nil {
			a.fail("edit "+row, err)
			return
		}
		value = setObjectPart(rec.MergedFields()[field], strings.Split(strings.TrimPrefix(row, field+"."), "."), value)
	}
	rec, _, err := a.Store.ApplyProps(ref, map[string]any{field: value}, User)
	if err != nil {
		a.fail("edit "+row, err)
		return
	}
	a.followRecord(ref, rec.Ref())
	a.viewMemo.gen++
	a.say("%s saved · u undoes", row)
}

// followRecord keeps every page showing the record at from on it after a
// write gave it the identity to (its ID or its kind changed): the Show
// history, the Show tabs, the record page modal and the open inline editor.
func (a *App) followRecord(from, to core.Ref) {
	if from == to {
		return
	}
	follow := func(ref *core.Ref) {
		if *ref == from {
			*ref = to
		}
	}
	for i := range a.nav.history {
		follow(&a.nav.history[i].ref)
	}
	for _, vt := range a.nav.viewTabs {
		follow(&vt.ref)
		for i := range vt.history {
			follow(&vt.history[i].ref)
		}
	}
	if a.nav.recordPageRef != nil {
		follow(a.nav.recordPageRef)
	}
	if a.fieldEdit != nil {
		follow(&a.fieldEdit.ref)
	}
}

// objectPart is the value of row inside an object field ("env.FOO").
func objectPart(v any, field, row string) any {
	if row == field {
		return v
	}
	for _, key := range strings.Split(strings.TrimPrefix(row, field+"."), ".") {
		obj, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = obj[key]
	}
	return v
}

// setObjectPart returns a copy of obj with path set to value (deleted when
// value is nil).
func setObjectPart(obj any, path []string, value any) map[string]any {
	src, _ := obj.(map[string]any)
	out := make(map[string]any, len(src)+1)
	for k, v := range src {
		out[k] = v
	}
	if len(path) == 1 {
		if value == nil {
			delete(out, path[0])
		} else {
			out[path[0]] = value
		}
		return out
	}
	out[path[0]] = setObjectPart(out[path[0]], path[1:], value)
	return out
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// formFieldStyles is the form presentation of schema's styled properties,
// its own and the universal ones (a two-state enum declared
// "style": {"display": "badge", ...}), so a form draws the same toggle badge
// the record page does.
func formFieldStyles(schema data.Schema) map[string]form.FieldStyle {
	var out map[string]form.FieldStyle
	for _, f := range schema.AllFields() {
		if f.Style == nil {
			continue
		}
		if out == nil {
			out = map[string]form.FieldStyle{}
		}
		st := *f.Style
		out[f.Name] = form.FieldStyle{Display: st.Display, On: st.On, Off: st.Off, OnLabel: st.OnLabel, OffLabel: st.OffLabel}
	}
	return out
}
