package app

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"maps"
	"slices"
	"unicode/utf8"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/internal/configsources"
	"ofam.dev/ochazuke/core"
)

// The register noun serves the app's register bank (ochazuke core.Registers:
// "" the last yank or delete, 0 the last yank, a-z, + the clipboard, % the
// focused record, / the last filter, : the last command, ...) as records:
// one per register that holds something, as Vim's :registers lists them.
// Its writer writes the bank, so the generic record verbs work on a
// register: record.prop.set value sets it, record.delete empties it,
// record.duplicate {id: a} copies it into "a, and u undoes each.
//
//	register -holds-> any   each record the register's value refers to

const (
	kindRegister = "register"
	relHolds     = "holds"
	// registerSourceName is the record source (and writer) of the register
	// noun, as data/nouns/register.json names it.
	registerSourceName = definitionSourcePrefix + "registers"
	// registerProvenance is where a register's value lives: this session's
	// register bank, not a file.
	registerProvenance = "runtime"
)

func (a *App) registerRegisterDefinitions() {
	a.registerDefinitionSource("registers", (*App).registerDefinitions, (*App).registerStamp)
}

// registerRegisterWriter makes writes of a register record write the bank.
func (a *App) registerRegisterWriter(writers *configsources.Registry) {
	if writers != nil {
		writers.Register(registerSourceName, registerWriter{app: a})
	}
}

// registerStamp moves when any register changes: a hash of the bank.
func (a *App) registerStamp() []any {
	raw, _ := json.Marshal(a.nav.Registers.Snapshot())
	h := fnv.New64a()
	_, _ = h.Write(raw)
	return []any{h.Sum64()}
}

// registerDefinitions lists every register that holds text or records, by
// name, with the records it refers to as its holds relations.
func (a *App) registerDefinitions() []definition {
	snap := a.nav.Registers.Snapshot()
	out := make([]definition, 0, len(snap))
	for _, reg := range slices.Sorted(maps.Keys(snap)) {
		v := snap[reg]
		if registerEmpty(v) {
			continue
		}
		id := string(reg)
		from := core.Ref{Kind: kindRegister, ID: id}
		rels := make([]data.Relation, 0, len(v.Refs))
		for i, ref := range v.Refs {
			rels = append(rels, servedRelation(from, relHolds, ref, i))
		}
		out = append(out, definition{ID: id, Fields: registerFields(reg, v), Source: registerProvenance,
			DefinedIn: ochazukeCorePackage, Relations: rels})
	}
	return out
}

func registerEmpty(v core.RegisterValue) bool { return v.Text == "" && len(v.Refs) == 0 }

// registerFields are a register's properties as the noun file names them.
func registerFields(reg rune, v core.RegisterValue) map[string]any {
	return map[string]any{
		"name": string(reg), "value": v.Text, "valueKind": v.Kind, "linewise": v.Linewise, "yankedField": v.Field,
		"cut": v.Cut, "origin": v.Source, "meta": v.Meta, "refCount": len(v.Refs),
	}
}

// registerWriter is the data.RecordWriter of the register noun: the bank is
// its one layer.
type registerWriter struct{ app *App }

// registerName is the register an id names: one character.
func registerName(id string) (rune, bool) {
	r, n := utf8.DecodeRuneInString(id)
	return r, n > 0 && n == len(id) && r != utf8.RuneError
}

func (w registerWriter) Current(_, id string) (served, owned map[string]any, ok bool, err error) {
	reg, named := registerName(id)
	if !named {
		return nil, nil, false, nil
	}
	v, has := w.app.nav.Registers.Get(reg)
	if !has || registerEmpty(v) {
		return nil, nil, false, nil
	}
	fields := registerFields(reg, v)
	return fields, maps.Clone(fields), true, nil
}

// Write sets the register's properties; unsetting every one (a delete)
// empties it.
func (w registerWriter) Write(_, id string, set map[string]any, unset []string) error {
	reg, named := registerName(id)
	if !named {
		return fmt.Errorf("register %q: a register is named by one character", id)
	}
	v, _ := w.app.nav.Registers.Get(reg)
	for _, name := range unset {
		setRegisterProp(&v, name, nil)
	}
	for name, val := range set {
		setRegisterProp(&v, name, val)
	}
	if registerEmpty(v) {
		v = core.RegisterValue{}
	}
	w.app.nav.Registers.SetValue(reg, v)
	w.app.viewMemo.gen++
	return nil
}

func (registerWriter) ArchiveField(string) string { return "" }

// setRegisterProp sets one property of v; nil unsets it. A property the
// register value has no slot for is left alone (name and refCount are read
// from the bank).
func setRegisterProp(v *core.RegisterValue, name string, val any) {
	switch name {
	case "value":
		v.Text = data.Text(val)
	case "valueKind":
		v.Kind = data.Text(val)
	case "yankedField":
		v.Field = data.Text(val)
	case "origin":
		v.Source = data.Text(val)
	case "linewise":
		v.Linewise = val == true
	case "cut":
		v.Cut = val == true
	case "meta":
		m, _ := val.(map[string]any)
		v.Meta = m
	}
}
