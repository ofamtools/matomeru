package data

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"ofam.dev/ochazuke/core"
)

// The properties every record has, whatever its noun, are data:
// universal_fields.json is their one list. Each is an ordinary FieldSpec
// (Schema.AllFields, Schema.Field), shown and edited like a noun's own
// fields. Where the store keeps one (a column of the records table, a
// relation from the workspace) is this package's own business: nothing
// outside it can tell such a property from a field.
//
//go:embed universal_fields.json
var universalFieldsJSON []byte

// The names of the universal properties.
const (
	ColID              = "id"
	ColRecordKind      = "recordKind"
	ColArchivedAt      = "archivedAt"
	ColCreatedAt       = "createdAt"
	ColUpdatedAt       = "updatedAt"
	ColChangeSetNumber = "changeSetNumber"
)

// universalField is one entry of universal_fields.json: the FieldSpec, its
// title, and where the store keeps it. column is a column of the records
// table (with equals, the value that counts as "set" in a usage scan; a
// showFormat "time" column holds nanoseconds); relation is a relation kind
// from the workspace. enumFrom "nouns" fills Enum with the registered kinds.
type universalField struct {
	FieldSpec
	Title    string        `json:"title"`
	Column   string        `json:"column,omitempty"`
	Equals   string        `json:"equals,omitempty"`
	NotNull  bool          `json:"notNull,omitempty"`
	Relation string        `json:"relation,omitempty"`
	EnumFrom string        `json:"enumFrom,omitempty"`
	Status   *StatusColumn `json:"status,omitempty"`
}

// sqlColumnName is what a universal field's column may be: a plain name.
var sqlColumnName = regexp.MustCompile(`^[a-z_]+$`)

var universalFields = sync.OnceValue(func() []universalField {
	var fields []universalField
	dec := json.NewDecoder(strings.NewReader(string(universalFieldsJSON)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&fields); err != nil {
		panic("data: universal_fields.json: " + err.Error())
	}
	for i, f := range fields {
		if (f.Relation == "") == (f.Column == "") || (f.Column != "" && !sqlColumnName.MatchString(f.Column)) {
			panic(fmt.Sprintf("data: universal_fields.json: %s needs one of a column name or a relation", f.Name))
		}
		if f.Type == FieldTypeEnum {
			fields[i].Type = core.ParamString
		}
	}
	return fields
})

// isTime reports whether the store keeps f as a time.
func (f universalField) isTime() bool { return f.ShowFormat == ShowFormatTime }

func universalFieldNamed(name string) (universalField, bool) {
	name = strings.TrimPrefix(name, universalPrefix)
	for _, f := range universalFields() {
		if f.Name == name {
			return f, true
		}
	}
	return universalField{}, false
}

// UniversalFields returns the properties every record has, in their order.
// recordKind's choices are the registered kinds: Registry.UniversalFields
// fills them in.
func UniversalFields() []FieldSpec {
	fields := universalFields()
	out := make([]FieldSpec, len(fields))
	for i, f := range fields {
		out[i] = f.FieldSpec
		out[i].Enum = slices.Clone(f.Enum)
	}
	return out
}

// UniversalFieldNames returns the names of UniversalFields.
func UniversalFieldNames() []string {
	fields := universalFields()
	out := make([]string, len(fields))
	for i, f := range fields {
		out[i] = f.Name
	}
	return out
}

// IsUniversalField reports whether name is a property every record has.
func IsUniversalField(name string) bool {
	_, ok := universalFieldNamed(name)
	return ok
}

// UniversalFieldTitle is the display title of the universal property name
// ("" when name is not one).
func UniversalFieldTitle(name string) string {
	f, _ := universalFieldNamed(name)
	return f.Title
}

// universalPrefix starts the full key of a property every record has.
const universalPrefix = "*."

// universalKey resolves a property name a write gives: "*.name" is always
// the universal property; a bare name is too, unless own reports that the
// record carries a field of its own by that name (a database row's "id"
// column, a source's "createdAt"), which the bare name then means. It
// returns the name without its prefix.
func universalKey(name string, own func(string) bool) (string, bool) {
	if bare, ok := strings.CutPrefix(name, universalPrefix); ok {
		return bare, IsUniversalField(bare)
	}
	return name, IsUniversalField(name) && !own(name)
}

// PropertyKey is a property's full key: "*.name" for a property every
// record has, "noun.name" for a field of one noun.
func PropertyKey(kind, name string) string {
	if IsUniversalField(name) {
		return universalPrefix + strings.TrimPrefix(name, universalPrefix)
	}
	return kind + "." + name
}

// UniversalFields is the package's UniversalFields with recordKind's
// choices filled in: every registered kind, sorted.
func (r *Registry) UniversalFields() []FieldSpec {
	out := UniversalFields()
	for i, f := range universalFields() {
		if f.EnumFrom == "nouns" && r != nil {
			out[i].Enum = nil
			for _, schema := range r.List() {
				out[i].Enum = append(out[i].Enum, schema.Kind)
			}
			slices.Sort(out[i].Enum)
		}
	}
	return out
}

// PropertySpec is the spec of the property name of kind's records: the
// noun's own field, else the universal property (choices filled in), else
// a bare spec of that name for a field no schema declares.
func (r *Registry) PropertySpec(kind, name string) FieldSpec {
	if schema, ok := r.Get(kind); ok {
		for _, f := range schema.Fields {
			if f.Name == name {
				return f
			}
		}
	}
	name = strings.TrimPrefix(name, universalPrefix)
	for _, f := range r.UniversalFields() {
		if f.Name == name {
			return f
		}
	}
	return FieldSpec{Name: name}
}

// UniversalStatusColumns returns the status columns every record has.
func UniversalStatusColumns() []StatusColumn {
	var out []StatusColumn
	for _, f := range universalFields() {
		if f.Status == nil {
			continue
		}
		col := *f.Status
		col.Name, col.Title, col.Default = f.Name, f.Title, Text(f.Default)
		col.Values = slices.Clone(col.Values)
		out = append(out, col)
	}
	return out
}

// workspaceStatuses reads the universal properties kept as a relation from
// the workspace out of universal_fields.json.
func workspaceStatuses() []WorkspaceStatus {
	var out []WorkspaceStatus
	for _, f := range universalFields() {
		if f.Relation != "" && f.Style != nil {
			out = append(out, WorkspaceStatus{Field: f.Name, Rel: f.Relation, Off: f.Style.Off, On: f.Style.On})
		}
	}
	return out
}

// AllFields returns the noun's own fields followed by the universal
// properties every record has.
func (s Schema) AllFields() []FieldSpec {
	out := slices.Clone(s.Fields)
	for _, f := range UniversalFields() {
		if !slices.ContainsFunc(s.Fields, func(have FieldSpec) bool { return have.Name == f.Name }) {
			out = append(out, f)
		}
	}
	return out
}

// UniversalValues returns the value of every universal property of rec, by
// name: text for a status, RFC 3339 text for a time ("" when unset), a
// number for the revision. statuses are the record's workspace statuses
// (Store.WorkspaceStatusValues); a missing one is off, and nil statuses
// (not read) leave those properties out.
func UniversalValues(rec Record, statuses map[string]any) map[string]any {
	when := func(t *time.Time) string {
		if t == nil || t.IsZero() {
			return ""
		}
		return t.UTC().Format(TimeFormat)
	}
	out := map[string]any{
		ColID:              rec.ID,
		ColRecordKind:      rec.Kind,
		ColStarStatus:      rec.StarStatus,
		ColArchiveStatus:   rec.ArchiveStatus,
		ColArchivedAt:      when(rec.ArchivedAt),
		ColSnoozedUntil:    when(rec.SnoozedUntil),
		ColCreatedAt:       when(&rec.CreatedAt),
		ColUpdatedAt:       when(&rec.UpdatedAt),
		ColChangeSetNumber: rec.ChangeSetNumber,
	}
	for _, st := range WorkspaceStatuses {
		if statuses == nil {
			break
		}
		out[st.Field] = st.Off
		if v := Text(statuses[st.Field]); v != "" {
			out[st.Field] = v
		}
	}
	for _, f := range universalFields() {
		if v, ok := out[f.Name]; ok && Text(v) == "" && f.Default != nil {
			out[f.Name] = f.Default
		}
	}
	return out
}

// timeLayouts are the spellings a universal time property is read in.
var timeLayouts = []string{TimeFormat, time.RFC3339, "2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02 15:04", "2006-01-02"}

// ParseTime reads a time a person or a tool wrote: RFC 3339, or a date
// with or without a clock time (taken as local).
func ParseTime(text string) (time.Time, error) {
	text = strings.TrimSpace(text)
	for _, layout := range timeLayouts {
		if t, err := time.ParseInLocation(layout, text, time.Local); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("data: %q is not a time like %s", text, time.RFC3339)
}
