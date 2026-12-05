package app

import (
	"fmt"
	"slices"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// record.prop.add gives a record, or every record of its noun, a property
// by name and value. The value's type is read from the value (number,
// bool, date, a reference when it names a record, else text) unless the
// type is named. Scope "noun" declares the property on the noun through
// schema.prop.add (schemas.json: every record of the noun has it, the same
// for built-in, user, extension and served nouns) and sets the value on the
// record; scope "record" sets it on the record alone, a property its noun
// does not declare. The value is written through the one field write the
// record page uses (patchFieldRow: data.Store.ApplyProps, undoable).
const (
	CmdRecordPropAdd = "record.prop.add"

	// SetPropertyAddScope is the scope the add-property form starts on.
	SetPropertyAddScope = "properties.addScope"
	// SetPropertyAddShowsColumn shows an added property as a column of its
	// noun's tables at once.
	SetPropertyAddShowsColumn = "properties.addShowsColumn"

	propScopeRecord = "record"
	propScopeNoun   = "noun"
)

// propAddTarget is what record.prop.add acts on: the noun, and the record
// when there is one.
type propAddTarget struct {
	noun    string
	ref     core.Ref
	hasRef  bool
	tableID string
}

func (a *App) propAddTarget(s core.State, c core.Command) propAddTarget {
	t := propAddTarget{}
	t.ref, t.hasRef = a.subject(s, c)
	if _, id := a.focusedTableForPreset(s, c); id != "" {
		t.tableID = id
	}
	t.noun = refArgID(c, "noun", "noun")
	switch {
	case t.noun != "":
	case t.hasRef:
		t.noun = t.ref.Kind
	case t.tableID != "":
		t.noun = a.kindOfTable(t.tableID)
	}
	if t.hasRef && t.ref.Kind != t.noun {
		t.hasRef = false // a record of another noun takes no value
	}
	return t
}

// propAddScope is the scope the add-property form starts on.
func (a *App) propAddScope() string {
	if v := a.settingString(SetPropertyAddScope); v == propScopeRecord {
		return v
	}
	return propScopeNoun
}

// propAddSpecs are the add-property form's fields.
func (a *App) propAddSpecs(t propAddTarget) []core.ParamSpec {
	scopes := []string{propScopeNoun, propScopeRecord}
	return []core.ParamSpec{
		{Name: "name", Type: core.ParamString, Required: true, Description: "property name"},
		{Name: "value", Type: core.ParamString, Description: "value; its type is read from it unless type says"},
		{Name: "type", Type: core.ParamString, Enum: data.PropTypes(), Default: data.PropTypeAuto,
			Description: "auto reads number, bool, date, a record reference (kind:id or an ID), else text"},
		{Name: "scope", Type: core.ParamString, Enum: scopes, Default: a.propAddScope(),
			Description: "noun = every " + t.noun + " has it (schemas.json); record = this record alone"},
		{Name: "noun", Type: core.ParamRef, RefKinds: []string{"noun"}, Default: core.Ref{Kind: "noun", ID: t.noun},
			Description: "the noun the property belongs to"},
	}
}

func (a *App) recordPropAdd(s core.State, c core.Command) core.StepResult {
	t := a.propAddTarget(s, c)
	if strings.TrimSpace(c.Arg("name")) == "" && isInteractiveDispatch(c) {
		values := map[string]any{"type": data.PropTypeAuto, "scope": a.propAddScope(), "noun": core.Ref{Kind: "noun", ID: t.noun}}
		title := "Add property · " + t.noun
		if t.hasRef {
			title += " · " + a.refLabels([]core.Ref{t.ref})[t.ref]
		}
		m := a.newLaunchModal(title, "Add", a.propAddSpecs(t), values, "", func(st core.State, v map[string]any) (core.State, bool) {
			args := map[string]any{}
			for k, val := range v {
				args[k] = val
			}
			ok := a.addProperty(t, args)
			return st, ok
		})
		a.say("name and value · type auto reads it from the value · ctrl+s adds · esc cancels")
		return core.Next(a.pushModal(s, m))
	}
	a.addProperty(t, c.Args)
	return core.Next(s)
}

// propAdd is one add, read from the verb's arguments.
type propAdd struct {
	target propAddTarget
	name   string
	scope  string
	raw    string
	value  data.PropValue
}

// readPropAdd reads the arguments of an add: the name, the noun (which may
// leave the focused record out), the scope and the typed value.
func (a *App) readPropAdd(t propAddTarget, args map[string]any) (propAdd, error) {
	p := propAdd{target: t, name: strings.TrimSpace(data.Text(args["name"])), raw: strings.TrimSpace(data.Text(args["value"]))}
	if n := refArgID(core.Command{Args: args}, "noun", "noun"); n != "" && n != t.noun {
		p.target.noun = n
		p.target.hasRef = t.hasRef && t.ref.Kind == n
	}
	if p.name == "" || p.target.noun == "" {
		return p, fmt.Errorf("%s needs a name and a noun", CmdRecordPropAdd)
	}
	p.scope = strings.TrimSpace(data.Text(args["scope"]))
	if p.scope == "" {
		p.scope = a.propAddScope()
	}
	if p.scope == propScopeRecord && !p.target.hasRef {
		return p, fmt.Errorf("no %s record here to hold %s; scope noun declares it for every %s", p.target.noun, p.name, p.target.noun)
	}
	var err error
	p.value, err = data.ReadPropValue(p.raw, data.Text(args["type"]), a.refOfValueText)
	if err != nil {
		return p, fmt.Errorf("%s: %w", p.name, err)
	}
	return p, nil
}

// declareProp declares the property on the noun through schema.prop.add
// when the scope is the noun and the noun does not declare it yet. With no
// record to hold the value, the value is the property's default.
func (a *App) declareProp(p propAdd) error {
	if p.scope != propScopeNoun {
		return nil
	}
	if _, declared := a.schema(p.target.noun).Field(p.name); declared {
		return nil
	}
	decl := map[string]any{"noun": p.target.noun, "name": p.name, "type": string(p.value.Type)}
	if p.value.ShowFormat != "" {
		decl["showFormat"] = p.value.ShowFormat
	}
	if !p.target.hasRef && p.raw != "" {
		decl["default"] = p.value.Value
	}
	msg, err := RunSchemaCommand(a.Store, a.schemaSource, core.Command{ID: CmdSchemaPropAdd, Args: decl})
	if err == nil {
		a.say("%s", msg)
	}
	return err
}

// addProperty applies one add: the declaration (scope noun), the value on
// the record, and the column. It reports whether it did.
func (a *App) addProperty(t propAddTarget, args map[string]any) bool {
	p, err := a.readPropAdd(t, args)
	if err != nil {
		a.say("%v", err)
		return false
	}
	if err := a.declareProp(p); err != nil {
		a.fail(CmdSchemaPropAdd, err)
		return false
	}
	if p.target.hasRef && p.raw != "" {
		a.patchFieldRow(p.target.ref, p.name, p.name, p.value.Value)
	}
	a.showAddedColumn(p.target, p.name)
	a.viewMemo.gen++
	return true
}

// showAddedColumn puts name on the noun's visible columns when the setting
// asks for it and the noun's tables do not show it yet.
func (a *App) showAddedColumn(t propAddTarget, name string) {
	if !a.settingBoolOr(SetPropertyAddShowsColumn, true) {
		return
	}
	var tableID string
	if t.tableID != "" && a.kindOfTable(t.tableID) == t.noun {
		tableID = t.tableID
	}
	visible := a.visibleColumns(t.noun, tableID, a.nav.tables[tableID])
	if slices.Contains(visible, name) {
		return
	}
	a.setCustomColumns(t.noun, append(visible, name))
}

// refOfValueText reads text as a reference to a record: "kind:id" of a
// registered noun, or the ID of a stored record of any noun (a probe of the
// store's (kind, id) index, not a read of the records).
func (a *App) refOfValueText(text string) (core.Ref, bool) {
	if ref, ok := a.refOfText(text); ok {
		return ref, true
	}
	if a.Store == nil || strings.Contains(text, ":") {
		return core.Ref{}, false
	}
	schemas := a.Store.Registry().List()
	kinds := make([]string, 0, len(schemas))
	for _, sc := range schemas {
		kinds = append(kinds, sc.Kind)
	}
	found, err := a.Store.KindsHoldingID(text, kinds)
	if err != nil || len(found) == 0 {
		return core.Ref{}, false
	}
	return core.Ref{Kind: found[0], ID: text}, true
}
