package data

import (
	"bytes"
	"cmp"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"slices"
	"strings"
	"sync"

	"ofam.dev/ochazuke/core"
)

// Every built-in noun is an instance, so it is data: one JSON file per noun
// in nouns/, read through the same decode, normalize and validate steps as a
// noun a user adds in schemas.json or an extension declares in its catalog.
//
//go:embed nouns/*.json
var embeddedNouns embed.FS

// The star and archive columns every record has are data too.
//
//go:embed universal_status_columns.json
var universalStatusColumnsJSON []byte

var universalStatusColumns = sync.OnceValue(func() []StatusColumn {
	var cols []StatusColumn
	if err := json.Unmarshal(universalStatusColumnsJSON, &cols); err != nil {
		panic("data: universal_status_columns.json: " + err.Error())
	}
	return cols
})

// UniversalStatusColumns returns the status columns every record has.
func UniversalStatusColumns() []StatusColumn {
	cols := universalStatusColumns()
	out := make([]StatusColumn, len(cols))
	for i, c := range cols {
		c.Values = slices.Clone(c.Values)
		out[i] = c
	}
	return out
}

// NounFilesDir is the embedded directory the built-in noun files live in.
const NounFilesDir = "nouns"

// FieldTypeEnum is the schema-file spelling of a string field with choices.
const FieldTypeEnum = "enum"

var schemaFieldTypes = []string{
	string(core.ParamString), string(core.ParamInt), string(core.ParamFloat),
	string(core.ParamBool), string(core.ParamDuration), string(core.ParamPath),
	string(core.ParamRef), string(core.ParamList), string(core.ParamObject), FieldTypeEnum,
}

// SchemaFieldTypes lists the field types a noun file may declare.
func SchemaFieldTypes() []string { return slices.Clone(schemaFieldTypes) }

// DecodeSchema reads one noun definition. Unknown keys are refused so a typo
// never silently drops a property.
func DecodeSchema(raw []byte) (Schema, error) {
	var s Schema
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&s); err != nil {
		return s, err
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return s, errors.New("expected one noun object")
	}
	return s, nil
}

// LoadSchemaFiles decodes, validates and normalizes every *.json noun file
// in dir of fsys, ordered by Position and then by kind.
func LoadSchemaFiles(fsys fs.FS, dir string) ([]Schema, error) {
	names, err := fs.Glob(fsys, path.Join(dir, "*.json"))
	if err != nil {
		return nil, err
	}
	out := make([]Schema, 0, len(names))
	var problems []string
	for _, name := range names {
		raw, err := fs.ReadFile(fsys, name)
		if err != nil {
			return nil, err
		}
		s, err := DecodeSchema(raw)
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", name, err))
			continue
		}
		if want := strings.TrimSuffix(path.Base(name), ".json"); s.Kind != want {
			problems = append(problems, fmt.Sprintf("%s: kind %q does not match its file name", name, s.Kind))
		}
		problems = append(problems, ValidateSchema(s)...)
		out = append(out, NormalizeSchema(s))
	}
	if len(problems) > 0 {
		return nil, errors.New(strings.Join(problems, "; "))
	}
	slices.SortStableFunc(out, func(a, b Schema) int {
		return cmp.Or(cmp.Compare(a.Position, b.Position), cmp.Compare(a.Kind, b.Kind))
	})
	return out, nil
}

// EmbeddedSchemas returns the built-in nouns from the embedded noun files.
func EmbeddedSchemas() ([]Schema, error) {
	return LoadSchemaFiles(embeddedNouns, NounFilesDir)
}

// EmbeddedSchemaFiles exposes the embedded noun files for inspection.
func EmbeddedSchemaFiles() fs.FS { return embeddedNouns }

// ValidateSchema reports the structural problems of one noun definition.
func ValidateSchema(s Schema) []string {
	if strings.TrimSpace(s.Kind) == "" {
		return []string{"noun kind is empty"}
	}
	names := map[string]bool{}
	problems := ValidateSchemaFields(s.Kind, names, s.Fields)
	return append(problems, ValidateStatusColumns(s.Kind, names, s.StatusColumns)...)
}

// ValidateSchemaFields checks fields against each other and the names
// already in names, recording each field name it sees.
func ValidateSchemaFields(kind string, names map[string]bool, fields []FieldSpec) []string {
	var problems []string
	for _, f := range fields {
		var problem string
		switch {
		case strings.TrimSpace(f.Name) == "":
			problem = "field name is empty"
		case names[f.Name]:
			problem = fmt.Sprintf("duplicate field %q", f.Name)
		case !slices.Contains(schemaFieldTypes, string(f.Type)):
			problem = fmt.Sprintf("field %q has unknown type %q", f.Name, f.Type)
		case f.Type == FieldTypeEnum && len(f.Enum) == 0:
			problem = fmt.Sprintf("field %q has no enum choices", f.Name)
		case len(f.Enum) > 0 && invalidChoice(f.Enum, f.Default):
			problem = fmt.Sprintf("field %q default %v is outside its enum", f.Name, f.Default)
		}
		if problem != "" {
			problems = append(problems, fmt.Sprintf("noun %q: %s", kind, problem))
		}
		names[f.Name] = true
	}
	return problems
}

func invalidChoice(choices []string, value any) bool {
	if value == nil {
		return false
	}
	text, ok := value.(string)
	return !ok || !slices.Contains(choices, text)
}

// ValidateStatusColumns checks that status columns are named once and that
// each default is one of the column's values.
func ValidateStatusColumns(kind string, names map[string]bool, columns []StatusColumn) []string {
	var problems []string
	seen := make(map[string]bool)
	for _, col := range columns {
		if strings.TrimSpace(col.Name) == "" || seen[col.Name] {
			problems = append(problems, fmt.Sprintf("noun %q has an empty or duplicate status column %q", kind, col.Name))
		}
		if col.Default != "" && !slices.Contains(col.Names(), col.Default) {
			problems = append(problems, fmt.Sprintf("noun %q status column %q has an unknown default %q", kind, col.Name, col.Default))
		}
		seen[col.Name] = true
		names[col.Name] = true
	}
	return problems
}

// NormalizeSchema fills what a noun file may leave out: the title and plural
// fall back to the kind, the default column to the summary field, the icon
// to every presentation form, each status column to a field, an "enum" field
// to a string with choices, and a whole-number default of an int field to an
// int (JSON numbers decode as floats).
func NormalizeSchema(s Schema) Schema {
	s.Title = cmp.Or(s.Title, s.Kind)
	s.Plural = cmp.Or(s.Plural, s.Title)
	if len(s.DefaultColumns) == 0 && s.SummaryField != "" {
		s.DefaultColumns = []string{s.SummaryField}
	}
	s.Fields = slices.Clone(s.Fields)
	for i := range s.Fields {
		f := &s.Fields[i]
		if f.Type == FieldTypeEnum {
			f.Type = core.ParamString
		}
		if n, ok := f.Default.(float64); ok && f.Type == core.ParamInt && n == float64(int(n)) {
			f.Default = int(n)
		}
	}
	for _, col := range s.StatusColumns {
		s.Fields = mergeStatusField(s.Fields, col)
	}
	if s.Icon != "" {
		forms := make(map[string]PresentationSpec, len(PresentationForms))
		for k, v := range s.Presentations {
			forms[k] = v
		}
		for _, form := range PresentationForms {
			spec := forms[form]
			spec.Icon = cmp.Or(spec.Icon, s.Icon)
			forms[form] = spec
		}
		s.Presentations = forms
	}
	return s
}

// mergeStatusField makes the field behind a status column carry the column's
// values and default, adding the field when the noun does not declare it.
func mergeStatusField(fields []FieldSpec, col StatusColumn) []FieldSpec {
	i := slices.IndexFunc(fields, func(f FieldSpec) bool { return f.Name == col.Name })
	if i < 0 {
		fields = append(fields, FieldSpec{Name: col.Name, Type: core.ParamString})
		i = len(fields) - 1
	}
	fields[i].Enum = col.Names()
	if col.Default != "" {
		fields[i].Default = col.Default
	}
	return fields
}
