package data

import (
	"errors"
	"fmt"
	"maps"
	"strings"

	"ofam.dev/ochazuke/core"
)

// DeriveInput describes a record.derive: a new TargetKind record built from
// SourceRefs and linked to each by an ordered derived_from relation.
type DeriveInput struct {
	SourceRefs []core.Ref `json:"sources"`
	TargetKind string     `json:"targetKind"`
	// Inline copies each source's body text into the target body; otherwise
	// the body is one "Work on kind:id — title." line per source.
	Inline bool `json:"inline,omitempty"`
	// Fields set target fields directly; they win over every derived value.
	Fields map[string]any `json:"fields,omitempty"`
}

// derivedSource is one loaded source of a derive and its schema.
type derivedSource struct {
	rec    Record
	schema Schema
}

// DeriveRecord creates a TargetKind record from in.SourceRefs and links it
// to each source by a derived_from relation, in order, in one change set.
// Every value comes from schema data: the target's SummaryField takes the
// sources' titles, its first body-role field takes the intent lines (or the
// sources' bodies when Inline), and its anchor field (AnchorField) takes the
// sources' shared anchor. Fields the caller sets are never overwritten.
func (s *Store) DeriveRecord(in DeriveInput, actor core.Actor) (*Record, *ChangeSet, error) {
	target, sources, err := s.deriveInputs(in)
	if err != nil {
		return nil, nil, err
	}
	ref := core.Ref{Kind: target.Kind, ID: newID()}
	fields := CoerceRefFields(target, in.Fields)
	if anchor, ok := s.ResolveSourcesAnchor(sources); ok {
		setAnchorField(target, fields, anchor)
	}
	summary := fmt.Sprintf("derive %s from %d record(s)", RefText(ref), len(sources))
	cs, err := s.write(actor, "record.derive", summary, 0, false, func(t *txn) error {
		loaded, err := t.loadDerivedSources(sources)
		if err != nil {
			return err
		}
		setDerivedText(target, fields, loaded, in.Inline)
		if err := t.createRecord(ref, CreateInput{Kind: target.Kind, Fields: fields}, actor); err != nil {
			return err
		}
		return t.relateDerivedFrom(ref, sources)
	})
	if err != nil {
		return nil, nil, err
	}
	rec, err := s.Get(ref)
	return rec, cs, err
}

// deriveInputs checks in and returns the target schema and the distinct
// sources in order.
func (s *Store) deriveInputs(in DeriveInput) (Schema, []core.Ref, error) {
	kind := strings.TrimSpace(in.TargetKind)
	if kind == "" {
		return Schema{}, nil, errors.New("data: derive needs a target kind")
	}
	target, ok := s.reg.Get(kind)
	if !ok {
		return Schema{}, nil, fmt.Errorf("data: derive target kind %q has no schema", kind)
	}
	seen := map[core.Ref]bool{}
	var sources []core.Ref
	for _, ref := range in.SourceRefs {
		ref = core.Ref{Kind: strings.TrimSpace(ref.Kind), ID: strings.TrimSpace(ref.ID)}
		if ref.Kind == "" || ref.ID == "" {
			return Schema{}, nil, errors.New("data: derive source needs a kind and an id")
		}
		if !seen[ref] {
			seen[ref] = true
			sources = append(sources, ref)
		}
	}
	if len(sources) == 0 {
		return Schema{}, nil, errors.New("data: derive needs at least one source")
	}
	return target, sources, nil
}

func (t *txn) loadDerivedSources(refs []core.Ref) ([]derivedSource, error) {
	out := make([]derivedSource, 0, len(refs))
	for _, ref := range refs {
		rec, err := t.s.loadRecord(t.tx, ref)
		if err != nil {
			return nil, fmt.Errorf("derive source %s: %w", RefText(ref), err)
		}
		schema, _ := t.s.reg.Get(ref.Kind)
		out = append(out, derivedSource{rec: *rec, schema: schema})
	}
	return out, nil
}

func (t *txn) relateDerivedFrom(ref core.Ref, sources []core.Ref) error {
	for i, src := range sources {
		link := Relation{From: ref, Kind: RelDerivedFrom, To: src, Position: i + 1}
		if err := t.apply(FieldChange{Ref: ref, Op: OpRelate, New: link}); err != nil {
			return err
		}
	}
	return nil
}

// CoerceRefFields returns a copy of raw where a string value of a ref field
// of schema becomes a reference: "kind:id", or a bare id when the field
// names exactly one ref kind.
func CoerceRefFields(schema Schema, raw map[string]any) map[string]any {
	out := make(map[string]any, len(raw)+3)
	maps.Copy(out, raw)
	for name, v := range raw {
		str, isStr := v.(string)
		f, ok := schema.Field(name)
		if !isStr || !ok || f.Type != core.ParamRef {
			continue
		}
		if ref, ok := parseFieldRef(f, str); ok {
			out[name] = ref
		}
	}
	return out
}

func parseFieldRef(f FieldSpec, text string) (core.Ref, bool) {
	text = strings.TrimSpace(text)
	if kind, id, ok := strings.Cut(text, ":"); ok && kind != "" && id != "" {
		return core.Ref{Kind: kind, ID: id}, true
	}
	if text != "" && len(f.RefKinds) == 1 {
		return core.Ref{Kind: f.RefKinds[0], ID: text}, true
	}
	return core.Ref{}, false
}

func setAnchorField(target Schema, fields map[string]any, anchor core.Ref) {
	field, ok := AnchorField(target)
	if !ok {
		return
	}
	if _, set := fields[field.Name]; !set {
		fields[field.Name] = anchor
	}
}

// setDerivedText fills the target's summary and first body-role field from
// the sources, leaving fields the caller set alone.
func setDerivedText(target Schema, fields map[string]any, sources []derivedSource, inline bool) {
	if name := target.SummaryField; name != "" {
		if _, set := fields[name]; !set {
			fields[name] = derivedTitle(sources)
		}
	}
	body, ok := BodyField(target)
	if !ok {
		return
	}
	if _, set := fields[body.Name]; !set {
		fields[body.Name] = derivedBody(sources, inline)
	}
}

// BodyField returns schema's first field whose effective role is body.
func BodyField(schema Schema) (FieldSpec, bool) {
	for _, f := range schema.Fields {
		if f.EffectiveRole(schema.SummaryField) == FieldRoleBody {
			return f, true
		}
	}
	return FieldSpec{}, false
}

// RecordTitle is rec's summary text under schema: its SummaryField, else its
// title, else its ID.
func RecordTitle(schema Schema, rec Record) string {
	for _, name := range []string{schema.SummaryField, "title"} {
		if name == "" {
			continue
		}
		if v := strings.TrimSpace(rec.Text(name)); v != "" {
			return v
		}
	}
	return rec.ID
}

// RecordBody is rec's body text under schema: its first body-role field.
func RecordBody(schema Schema, rec Record) string {
	f, ok := BodyField(schema)
	if !ok {
		return ""
	}
	return strings.TrimSpace(rec.Text(f.Name))
}

// RecordSummary formats rec's DefaultColumns as "column: value" lines,
// skipping empty values.
func RecordSummary(schema Schema, rec Record) string {
	var lines []string
	for _, col := range schema.DefaultColumns {
		if v := strings.TrimSpace(rec.Text(col)); v != "" {
			lines = append(lines, col+": "+v)
		}
	}
	return strings.Join(lines, "\n")
}

func derivedTitle(sources []derivedSource) string {
	title := RecordTitle(sources[0].schema, sources[0].rec)
	if len(sources) > 1 {
		title += fmt.Sprintf(" (+%d more)", len(sources)-1)
	}
	return title
}

func derivedBody(sources []derivedSource, inline bool) string {
	var b strings.Builder
	for i, src := range sources {
		title := RecordTitle(src.schema, src.rec)
		if !inline {
			fmt.Fprintf(&b, "Work on %s — %s.\n", RefText(src.rec.Ref()), title)
			continue
		}
		if i > 0 {
			b.WriteString("\n")
		}
		if len(sources) > 1 {
			fmt.Fprintf(&b, "## %s — %s\n\n", RefText(src.rec.Ref()), title)
		}
		b.WriteString(inlineText(src))
		b.WriteString("\n")
	}
	return b.String()
}

// inlineText is a source's body, or its DefaultColumns summary when it has
// no body text.
func inlineText(src derivedSource) string {
	if body := RecordBody(src.schema, src.rec); body != "" {
		return body
	}
	return RecordSummary(src.schema, src.rec)
}
