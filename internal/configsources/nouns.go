package configsources

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/internal/config"
	"ofam.dev/ochazuke/core"
)

// NounsSourceName is the record source of the noun meta-noun
// (data/nouns/noun.json): every registered noun served as a record.
const NounsSourceName = "registry:nouns"

// Noun definition keys the writer reads apart from the rest.
const (
	nounKeyKind           = "kind"
	nounKeyFields         = "fields"
	nounKeyUserFieldOrder = "userFieldOrder"
	nounKeyTitle          = "title"
)

// Nouns writes the records of the noun meta-noun into the user's
// schemas.json through the shared SchemaSource, so creating, editing and
// undoing a noun record is the same act as the schema.* verbs and the
// registry follows at once:
//
//   - a noun the registry does not have yet becomes an entry of "nouns";
//   - a key of a noun from schemas.json changes that entry;
//   - a key of a built-in or extension noun goes to "override";
//   - userFieldOrder goes to "fieldOrder", and a written fields list is the
//     noun's whole field list (its "extend" entries fold into it).
//
// A record's ID is its noun's kind. Only the definition's keys are written
// (WritesField); counts and provenance the registry derives, and notes, stay
// on the store's shadow record. Archive stays on the shadow too: the noun
// and its records are kept and listed as archived.
type Nouns struct{ Source *config.SchemaSource }

// NewNouns is the writer over the shared SchemaSource of dir on reg.
func NewNouns(dir string, reg *data.Registry) Nouns {
	return Nouns{Source: config.SchemaSourceFor(dir, reg)}
}

// schemaKeys are the keys a noun definition has, as its file spells them.
var schemaKeys = sync.OnceValue(func() map[string]bool {
	out := map[string]bool{}
	t := reflect.TypeFor[data.Schema]()
	for i := range t.NumField() {
		name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
		if name != "" && name != "-" {
			out[name] = true
		}
	}
	return out
})

// WritesField reports whether field is a key of a noun's definition.
func (Nouns) WritesField(_, field string) bool { return schemaKeys()[field] }

// ArchiveField keeps archive on the shadow record.
func (Nouns) ArchiveField(string) string { return "" }

// Current serves the registered noun id and owns what the user's file holds
// for it.
func (n Nouns) Current(_, id string) (map[string]any, map[string]any, bool, error) {
	cfg, err := config.LoadSchemas(n.Source.Dir())
	if err != nil {
		return nil, nil, false, err
	}
	var served map[string]any
	sc, ok := n.Source.Registry().Get(id)
	if ok {
		served = schemaMap(sc)
	}
	return served, ownedKeys(cfg, id), ok, nil
}

// ownedKeys is what the user's layer holds for the noun id.
func ownedKeys(cfg config.SchemaOverlayFile, id string) map[string]any {
	out := map[string]any{}
	if i := userNoun(cfg, id); i >= 0 {
		out = schemaMap(cfg.Nouns[i])
		if extra := cfg.Extend[id]; len(extra) > 0 {
			fields := append(slices.Clone(cfg.Nouns[i].Fields), extra...)
			out[nounKeyFields] = plain(fields)
		}
	} else {
		maps.Copy(out, cfg.Override[id])
	}
	if order := cfg.FieldOrder[id]; len(order) > 0 {
		out[nounKeyUserFieldOrder] = plain(order)
	}
	return out
}

// Write sets and removes keys of the noun id in the user's file. A write
// that removes every key the file holds removes the noun's entry (its
// override, extend and field order with it).
func (n Nouns) Write(_, id string, set map[string]any, unset []string) error {
	return n.Source.UpdateErr(func(cfg *config.SchemaOverlayFile) error {
		owned := ownedKeys(*cfg, id)
		if len(set) == 0 && len(owned) > 0 && !slices.ContainsFunc(slices.Collect(maps.Keys(owned)), func(k string) bool { return !slices.Contains(unset, k) }) {
			removeNoun(cfg, id)
			return nil
		}
		_, registered := n.Source.Registry().Get(id)
		if i := userNoun(*cfg, id); i >= 0 || !registered {
			return writeUserNoun(cfg, id, i, set, unset)
		}
		return writeOverride(cfg, id, set, unset)
	})
}

// userNoun is the index of id among the file's nouns, or -1.
func userNoun(cfg config.SchemaOverlayFile, id string) int {
	return slices.IndexFunc(cfg.Nouns, func(s data.Schema) bool { return s.Kind == id })
}

func removeNoun(cfg *config.SchemaOverlayFile, id string) {
	if i := userNoun(*cfg, id); i >= 0 {
		cfg.Nouns = slices.Delete(cfg.Nouns, i, i+1)
		delete(cfg.Extend, id)
	}
	delete(cfg.Override, id)
	delete(cfg.FieldOrder, id)
}

// writeUserNoun changes (or, at i < 0, adds) the file's noun id.
func writeUserNoun(cfg *config.SchemaOverlayFile, id string, i int, set map[string]any, unset []string) error {
	entry := map[string]any{}
	if i >= 0 {
		entry = schemaMap(cfg.Nouns[i])
	}
	if err := applyKeys(cfg, id, entry, i >= 0, set, unset); err != nil {
		return err
	}
	noun, err := decodeNoun(entry)
	if err != nil {
		return fmt.Errorf("noun %q: %w", id, err)
	}
	noun.Kind = id
	noun = withNounDefaults(noun, cfg.Extend[id])
	if i >= 0 {
		cfg.Nouns[i] = noun
	} else {
		cfg.Nouns = append(cfg.Nouns, noun)
	}
	return nil
}

// writeOverride changes the override keys of the registered noun id.
func writeOverride(cfg *config.SchemaOverlayFile, id string, set map[string]any, unset []string) error {
	entry := maps.Clone(cfg.Override[id])
	if entry == nil {
		entry = map[string]any{}
	}
	if err := applyKeys(cfg, id, entry, true, set, unset); err != nil {
		return err
	}
	delete(entry, nounKeyKind)
	if len(entry) == 0 {
		delete(cfg.Override, id)
		return nil
	}
	if cfg.Override == nil {
		cfg.Override = map[string]map[string]any{}
	}
	cfg.Override[id] = entry
	return nil
}

// applyKeys lays set and unset over entry: definition keys only, the field
// order into the file's fieldOrder, and a fields list folding the noun's
// extend list in. A kind other than id on an existing noun is a rename,
// which the record's id does (record.retype moves the entry).
func applyKeys(cfg *config.SchemaOverlayFile, id string, entry map[string]any, exists bool, set map[string]any, unset []string) error {
	for _, k := range slices.Sorted(maps.Keys(set)) {
		v := set[k]
		switch {
		case !schemaKeys()[k]:
		case k == nounKeyKind:
			if kind := strings.TrimSpace(data.Text(v)); exists && kind != "" && kind != id {
				return fmt.Errorf("noun %q: its kind is its record's id; set the id to %q to rename it", id, kind)
			}
		case k == nounKeyUserFieldOrder:
			setFieldOrder(cfg, id, v)
		default:
			if k == nounKeyFields {
				delete(cfg.Extend, id)
			}
			entry[k] = v
		}
	}
	for _, k := range unset {
		switch {
		case !schemaKeys()[k] || k == nounKeyKind:
		case k == nounKeyUserFieldOrder:
			delete(cfg.FieldOrder, id)
		default:
			if k == nounKeyFields {
				delete(cfg.Extend, id)
			}
			delete(entry, k)
		}
	}
	return nil
}

func setFieldOrder(cfg *config.SchemaOverlayFile, id string, v any) {
	var order []string
	_ = remarshal(v, &order)
	if len(order) == 0 {
		delete(cfg.FieldOrder, id)
		return
	}
	if cfg.FieldOrder == nil {
		cfg.FieldOrder = map[string][]string{}
	}
	cfg.FieldOrder[id] = order
}

// withNounDefaults gives a user noun what every noun needs to show: a
// title (its kind), a plural (its title), and a summary field (title) that
// it declares, as a string field when no field (extend's included) has
// that name. schema.noun.add and creating a noun record share it.
func withNounDefaults(noun data.Schema, extend []data.FieldSpec) data.Schema {
	if strings.TrimSpace(noun.Title) == "" {
		noun.Title = noun.Kind
	}
	if strings.TrimSpace(noun.Plural) == "" {
		noun.Plural = noun.Title
	}
	if strings.TrimSpace(noun.SummaryField) == "" {
		noun.SummaryField = nounKeyTitle
	}
	declared := slices.ContainsFunc(append(slices.Clone(noun.Fields), extend...), func(f data.FieldSpec) bool { return f.Name == noun.SummaryField })
	if !declared && !data.IsUniversalField(noun.SummaryField) {
		summary := data.FieldSpec{Name: noun.SummaryField, Type: core.ParamString, Required: true}
		noun.Fields = append([]data.FieldSpec{summary}, noun.Fields...)
	}
	return noun
}

// decodeNoun reads entry as a noun definition, refusing a key no noun has.
func decodeNoun(entry map[string]any) (data.Schema, error) {
	raw, err := json.Marshal(entry)
	if err != nil {
		return data.Schema{}, err
	}
	var noun data.Schema
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	return noun, dec.Decode(&noun)
}

// schemaMap is a noun definition as its file spells it.
func schemaMap(sc data.Schema) map[string]any {
	out := map[string]any{}
	_ = remarshal(sc, &out)
	return out
}

// plain is v as plain JSON values.
func plain(v any) any {
	var out any
	_ = remarshal(v, &out)
	return out
}

func remarshal(v, out any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}
