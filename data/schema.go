// Package data is Matomeru v2's pure Data API: schemas, records, relations,
// immutable change sets and a SQLite store.
//
// data imports only the standard library, modernc.org/sqlite and
// ofam.dev/ochazuke/core (for Ref, ParamSpec and Actor). It never imports a UI
// package.
package data

import (
	"slices"
	"strings"
	"sync"

	"ofam.dev/ochazuke/core"
)

// Universal status columns and their values, present on every record.
const (
	ColArchiveStatus = "archiveStatus"
	ColStarStatus    = "starStatus"
	// ColSnoozedUntil is the universal snooze column: a time (TimeFormat) or
	// nothing. It is written like a status, so snoozing never moves UpdatedAt.
	ColSnoozedUntil = "snoozedUntil"

	ArchiveActive   = "active"
	ArchiveArchived = "archived"
	StarUnstarred   = "unstarred"
	StarStarred     = "starred"
)

// Relation kinds any record can be on the end of.
const (
	RelPinned    = "pinned"
	RelMarked    = "marked"
	RelTag       = "tag"
	RelAbout     = "about"
	RelRelated   = "related"
	RelDirectory = "directory"
	RelContext   = "context"
	RelPage      = "page"
	RelRepo      = "repo"
	// Lane relations: the panes working a lane, its plan, what it made and ran.
	RelClaim   = "claim"
	RelPlan    = "plan"
	RelCreated = "created"
	RelRun     = "run"
)

// Relation directions used by RelationSpec.Direction.
const (
	DirectionOutgoing = "outgoing"
	DirectionIncoming = "incoming"
	DirectionBoth     = "both"
)

// Record kinds of the core schemas.
const (
	KindTask     = "task"
	KindLane     = "lane"
	KindPane     = "pane"
	KindPage     = "ui.page"
	KindDocument = "document"
	KindNote     = "note"
	KindSchedule = "schedule"
	// KindOccurrence is one due time of a schedule.
	KindOccurrence = "schedule.occurrence"
	KindRun        = "run"
	KindExtension  = "extension"
	KindTag        = "tag"
	KindWorkspace  = "workspace"
	// KindSignal is one event from outside (a notification, a mention, a CI
	// result) waiting to be triaged; KindTriageRule is a rule that triages them.
	KindSignal     = "signal"
	KindTriageRule = "triage.rule"
	// First-class daily workflow nouns: questions asked by agents, suggested
	// commands to run, and harvested/explicit context items (URLs, PRs, files).
	KindQuestion = "question"
	KindCommand  = "command"
	KindContext  = "context"
	KindConcept  = "concept"
	// KindQueue is a named line of agent work that tasks and lanes join and
	// agent panes watch.
	KindQueue = "queue"
	// KindRepo is a tracked git repository linked to tasks and lanes via RelRepo.
	KindRepo = "repo"
	// KindCapture is a persistent dictation or composed prompt capture record.
	KindCapture = "capture"
)

// Pane roles. A pane with no role is a normal one.
const (
	RoleNormal      = "normal"
	RoleScratchTerm = "scratch-term" // the one global scratch terminal
	RoleScratchVim  = "scratch-vim"  // the one global scratch editor
	RoleSideTerm    = "side-term"    // a terminal opened beside parentPane
	RoleSideVim     = "side-vim"     // an editor opened beside parentPane
)

// PaneRoles lists the pane roles.
var PaneRoles = []string{RoleNormal, RoleScratchTerm, RoleScratchVim, RoleSideTerm, RoleSideVim}

// Triage states of a signal and actions of a triage rule.
const (
	TriageUnreviewed = "unreviewed"
	TriageActionable = "actionable"
	TriageNoise      = "noise"
	TriageDone       = "done"

	ActionMarkNoise      = "mark_noise"
	ActionMarkActionable = "mark_actionable"
	ActionSnooze         = "snooze"
	ActionTag            = "tag"
	ActionRelateTask     = "relate_task"
)

// TriageActions lists what a triage rule can do to a signal it matches.
var TriageActions = []string{ActionMarkNoise, ActionMarkActionable, ActionSnooze, ActionTag, ActionRelateTask}

// ShowFormat values declare how a Show page renders a field's full content.
const (
	ShowFormatMarkdown = "markdown"
	ShowFormatCode     = "code"
	ShowFormatText     = "text"
	ShowFormatList     = "list"
	ShowFormatViewNode = "viewNode"
	// ShowFormatTime is a time held as RFC 3339 text: shown in local time.
	ShowFormatTime = "time"
)

// FieldRole values declare a field's structural role on Show pages, lists, and
// edit forms so presenters never branch on noun kinds or hardcoded field names.
const (
	FieldRoleTitle  = "title"
	FieldRoleProp   = "prop"
	FieldRoleBody   = "body"
	FieldRoleHidden = "hidden"
)

// FieldSpec declares one field of a Schema. Its flat fields mirror
// core.ParamSpec and carry declarative schema metadata such as
// ShowIncludeArchived, ShowFormat, Role, and ContentFile so views never branch
// on noun kinds or hardcoded field names.
type FieldSpec struct {
	Name     string         `json:"name"`
	Type     core.ParamType `json:"type"`
	Role     string         `json:"role,omitempty"`
	Required bool           `json:"required,omitempty"`
	Default  any            `json:"default,omitempty"`
	Enum     []string       `json:"enum,omitempty"`
	// EnumFrom names a source whose values join Enum (Registry.SetEnumSource;
	// "nouns" on a universal field is every registered kind).
	EnumFrom            string   `json:"enumFrom,omitempty"`
	RefKinds            []string `json:"refKinds,omitempty"`
	SourceQuery         string   `json:"sourceQuery,omitempty"`
	Description         string   `json:"description,omitempty"`
	ShowIncludeArchived bool     `json:"showIncludeArchived,omitempty"`
	ShowFormat          string   `json:"showFormat,omitempty"`
	ContentFile         bool     `json:"contentFile,omitempty"`
	VisibleWhen         string   `json:"visibleWhen,omitempty"`
	Repeatable          bool     `json:"repeatable,omitempty"`
	AddLabel            string   `json:"addLabel,omitempty"`
	// Derive computes the field at read time from another field through a
	// named probe (see field_derive.go); the stored value is never truth.
	Derive *FieldDerive `json:"derive,omitempty"`
	// Style is the field's presentation (field_style.go), such as a
	// two-state badge.
	Style *FieldStyle `json:"style,omitempty"`
	// Bookkeeping marks a field that counts or stamps rather than holds
	// content (a sighting count, a last-seen time): a write of only such
	// fields moves the record's revision without bumping its UpdatedAt, so
	// it neither reorders "recent" lists nor marks the record unread.
	Bookkeeping bool `json:"bookkeeping,omitempty"`
}

// EffectiveRole returns the field's declared role, falling back cleanly from
// existing declarative schema properties (SummaryField, ShowFormat, ContentFile)
// so current catalogs work without manual edits.
func (f FieldSpec) EffectiveRole(summaryField string) string {
	if f.Role != "" {
		return f.Role
	}
	if summaryField != "" && f.Name == summaryField {
		return FieldRoleTitle
	}
	if f.ShowFormat != "" || f.ContentFile {
		return FieldRoleBody
	}
	return FieldRoleProp
}

// ParamSpec converts f into its equivalent core.ParamSpec for forms and CLI flags.
func (f FieldSpec) ParamSpec() core.ParamSpec {
	return core.ParamSpec{
		Name:        f.Name,
		Type:        f.Type,
		Required:    f.Required,
		Default:     f.Default,
		Enum:        slices.Clone(f.Enum),
		RefKinds:    slices.Clone(f.RefKinds),
		SourceQuery: f.SourceQuery,
		Description: f.Description,
		VisibleWhen: f.VisibleWhen,
		Repeatable:  f.Repeatable,
		AddLabel:    f.AddLabel,
	}
}

// HierarchySpec declares how records of a noun nest into a tree.
type HierarchySpec struct {
	ParentField string `json:"parentField"`
	OrderField  string `json:"orderField,omitempty"`
	RootTitle   string `json:"rootTitle,omitempty"`
	DefaultView string `json:"defaultView,omitempty"` // "tree" or "table"
}

// StyleRule declaratively assigns row or cell tones/icons when an expression holds.
type StyleRule struct {
	When     string `json:"when"`
	Target   string `json:"target"` // "row" or a field/column name
	Tone     string `json:"tone,omitempty"`
	Icon     string `json:"icon,omitempty"`
	IconTone string `json:"iconTone,omitempty"`
}

// BadgeRule declaratively attaches a badge chip when an expression holds.
type BadgeRule struct {
	When string `json:"when"`
	Text string `json:"text"`
	Tone string `json:"tone,omitempty"`
}

// GutterRule declaratively assigns a 1-character left gutter glyph and tone
// when an expression holds. The first matching rule wins.
type GutterRule struct {
	When  string `json:"when"`
	Glyph string `json:"glyph"`
	Tone  string `json:"tone,omitempty"`
}

// StatusValue is one value of a status column.
type StatusValue struct {
	Name     string `json:"name"`
	Label    string `json:"label,omitempty"`
	Tone     string `json:"tone,omitempty"`
	RowTone  string `json:"rowTone,omitempty"`
	Icon     string `json:"icon,omitempty"`
	IconTone string `json:"iconTone,omitempty"`
	Position int    `json:"position"`
	Starts   bool   `json:"starts,omitempty"`
	Ends     bool   `json:"ends,omitempty"`
	Open     bool   `json:"open,omitempty"`
	Archives bool   `json:"archives,omitempty"`
}

// StatusColumn is a stored field with a finite, declared set of values.
type StatusColumn struct {
	Name            string        `json:"name"`
	Title           string        `json:"title,omitempty"`
	Values          []StatusValue `json:"values"`
	Default         string        `json:"default,omitempty"`
	PrimaryRowStyle bool          `json:"primaryRowStyle,omitempty"`
}

// Value returns the declared value named name.
func (c StatusColumn) Value(name string) (StatusValue, bool) {
	for _, v := range c.Values {
		if v.Name == name {
			return v, true
		}
	}
	return StatusValue{}, false
}

// Names returns the value names in position order.
func (c StatusColumn) Names() []string {
	vals := slices.Clone(c.Values)
	slices.SortStableFunc(vals, func(a, b StatusValue) int { return a.Position - b.Position })
	out := make([]string, len(vals))
	for i, v := range vals {
		out[i] = v.Name
	}
	return out
}

// RelationSpec declares a relation kind a noun shows a section for.
type RelationSpec struct {
	Kind            string   `json:"kind"`
	Title           string   `json:"title,omitempty"`
	TargetKinds     []string `json:"targetKinds,omitempty"`
	Direction       string   `json:"direction,omitempty"` // outgoing (default), incoming, both
	InForm          bool     `json:"inForm,omitempty"`
	FormField       string   `json:"formField,omitempty"`
	FormAddLabel    string   `json:"formAddLabel,omitempty"`
	FormDescription string   `json:"formDescription,omitempty"`
	// LinkFrom derives this relation from the record's own fields (see
	// LinkRule in link_rules.go).
	LinkFrom []LinkRule `json:"linkFrom,omitempty"`
	// Repeat lists the section's records on a Show page even when an earlier
	// section holds them (a noun's Uses next to its Fields).
	Repeat bool `json:"repeat,omitempty"`
}

// Schema declares one noun.
type Schema struct {
	Kind           string         `json:"kind"`
	Title          string         `json:"title"`
	Plural         string         `json:"plural"`
	Fields         []FieldSpec    `json:"fields"`
	StatusColumns  []StatusColumn `json:"statusColumns,omitempty"`
	DefaultColumns []string       `json:"defaultColumns,omitempty"`
	Relations      []RelationSpec `json:"relations,omitempty"`
	SummaryField   string         `json:"summaryField,omitempty"`

	// ColumnsField names a list field each record carries with its own
	// column keys in order (a SQL row's columns); an index with no column
	// list of the user's shows DefaultColumns, then those keys.
	ColumnsField string `json:"columnsField,omitempty"`

	// FieldOrder names the fields (and record columns such as id or
	// createdAt) in the order the record page, the edit form and the index's
	// default columns show them; unlisted fields follow in schema order.
	// UserFieldOrder is the user's override from schemas.json ("fieldOrder"),
	// which wins when set (EffectiveFieldOrder).
	FieldOrder     []string `json:"fieldOrder,omitempty"`
	UserFieldOrder []string `json:"userFieldOrder,omitempty"`

	// Icon, when set, is the glyph every presentation form of the noun
	// starts from; a form's own icon wins. Position orders the noun among
	// the others (lowest first, then by kind).
	Icon     string `json:"icon,omitempty"`
	Position int    `json:"position,omitempty"`

	// UniqueFields names the natural keys of the noun (an extension's name, a
	// page's slug). A record's ID stays opaque and stable; Store.GetByField
	// finds a record by one of these. UniqueScope, when set, names the
	// reference field a value is unique within (a page's slug is unique per
	// pane). A write that repeats a value is not refused: it is recorded as
	// a Conflict of kind ConflictUnique on its change set.
	UniqueFields []string `json:"uniqueFields,omitempty"`
	UniqueScope  string   `json:"uniqueScope,omitempty"`

	// IDFields name the fields whose first value a create sets is a new
	// record's ID when the create gives none (a noun record's kind, else its
	// title): the value is normalized (NormalizeID) and written to the first
	// of them, and a create of an ID a record already has writes nothing and
	// answers ExistsError with that record's ref.
	IDFields []string `json:"idFields,omitempty"`

	// Declarative presenter and hierarchy metadata.
	ShowTimeline bool           `json:"showTimeline,omitempty"`
	UnreadField  string         `json:"unreadField,omitempty"`
	FactFields   []string       `json:"factFields,omitempty"`
	BadgeRules   []BadgeRule    `json:"badgeRules,omitempty"`
	GutterRules  []GutterRule   `json:"gutterRules,omitempty"`
	StyleRules   []StyleRule    `json:"styleRules,omitempty"`
	Hierarchy    *HierarchySpec `json:"hierarchy,omitempty"`

	// Presentations declares the noun's own presentation forms (chip,
	// inline, row, card, detail), as an extension catalog does; the
	// PresentationRegistry lays the embedded and user files over them.
	Presentations map[string]PresentationSpec `json:"presentations,omitempty"`

	// RecordSource names the record source that serves the noun's records
	// (an I/O adapter the app registers by name, such as "harness"). Empty
	// or RecordSourceStore means mtm's own store. Star, archive, notes and
	// edits of a sourced record are kept in the store as a shadow of the
	// same kind and ID.
	RecordSource string `json:"recordSource,omitempty"`

	// Orderings declares named orderings of the noun's records (see
	// OrderKey), and DefaultOrdering the one lists follow unless the
	// "<kind>.sort" setting picks another. Lists that show the noun's records
	// in an order of their own (the index, the Portal, pickers, the prompt
	// context block) sort by it through Store.OrderRecords.
	Orderings       map[string][]OrderKey `json:"orderings,omitempty"`
	DefaultOrdering string                `json:"defaultOrdering,omitempty"`

	// SeedRecords are records the noun ships with (seed_records.go): the
	// store makes each one once, when it keeps no record of the noun with
	// that ID, so they are the noun's built-in instances as data.
	SeedRecords []SeedRecord `json:"seedRecords,omitempty"`

	// Collection, when set, makes each record of the noun a collection of
	// other records (collection.go): the members a verb's over argument
	// runs on.
	Collection *CollectionSpec `json:"collection,omitempty"`
}

// RecordSourceStore is the recordSource of a noun whose records live in
// mtm's own store. No source registers under it, so it reads the store, as
// an empty recordSource does; a noun file names it to say so explicitly.
const RecordSourceStore = "store"

// Where a definition comes from (D3 provenance): the source field of a
// definition record (noun, field, verb, binding, mode, route, setting). An
// extension's definitions say which extension: "extension:<id>".
const (
	ProvenanceBuiltin         = "builtin"
	ProvenanceUserConfig      = "user-config"
	ProvenanceStore           = "store"
	ProvenanceExtensionPrefix = "extension:"
)

// ProvenanceExtension is the provenance of a definition extension id made.
func ProvenanceExtension(id string) string { return ProvenanceExtensionPrefix + id }

// Field returns the field named name: one the noun declares, else a
// universal property every record has (universal_fields.go).
func (s Schema) Field(name string) (FieldSpec, bool) {
	for _, f := range s.Fields {
		if f.Name == name {
			return f, true
		}
	}
	if f, ok := universalFieldNamed(name); ok {
		return f.FieldSpec, true
	}
	return FieldSpec{}, false
}

// ParamSpecs returns the schema's fields converted to core.ParamSpec values.
func (s Schema) ParamSpecs() []core.ParamSpec {
	out := make([]core.ParamSpec, len(s.Fields))
	for i, f := range s.Fields {
		out[i] = f.ParamSpec()
	}
	return out
}

// FormRelations returns the outgoing relations declared for inclusion in record forms.
func (s Schema) FormRelations() []RelationSpec {
	var out []RelationSpec
	for _, rel := range s.Relations {
		if !rel.InForm || rel.FormField == "" {
			continue
		}
		if rel.Direction != "" && rel.Direction != DirectionOutgoing && rel.Direction != DirectionBoth {
			continue
		}
		out = append(out, rel)
	}
	return out
}

// EffectiveHierarchy returns the schema's explicit HierarchySpec, or infers one
// when the schema declares a self-referencing ParamRef field.
func (s Schema) EffectiveHierarchy() *HierarchySpec {
	if s.Hierarchy != nil {
		cp := *s.Hierarchy
		return &cp
	}
	if s.Kind == "" {
		return nil
	}
	for _, f := range s.Fields {
		if f.Type == core.ParamRef && slices.Contains(f.RefKinds, s.Kind) {
			return &HierarchySpec{
				ParentField: f.Name,
				DefaultView: "tree",
			}
		}
	}
	return nil
}

// StatusColumn returns the type's own or universal status column named name.
func (s Schema) StatusColumn(name string) (StatusColumn, bool) {
	for _, c := range s.AllStatusColumns() {
		if c.Name == name {
			return c, true
		}
	}
	return StatusColumn{}, false
}

// AllStatusColumns returns the type's own status columns followed by the
// universal ones every record has.
func (s Schema) AllStatusColumns() []StatusColumn {
	return append(slices.Clone(s.StatusColumns), UniversalStatusColumns()...)
}

// PrimaryStatusField returns the schema's primary cyclable status field name
// and ordered enum values, derived declaratively from schema metadata without
// per-noun special cases. Declared StatusColumns are checked first (preferring
// PrimaryRowStyle), followed by the first declared enum field named "status" or
// ending with "Status" (excluding universal archiveStatus and starStatus).
func (s Schema) PrimaryStatusField() (string, []string, bool) {
	for _, c := range s.StatusColumns {
		if c.PrimaryRowStyle && len(c.Values) > 0 && c.Name != ColArchiveStatus && c.Name != ColStarStatus {
			return c.Name, c.Names(), true
		}
	}
	for _, c := range s.StatusColumns {
		if len(c.Values) > 0 && c.Name != ColArchiveStatus && c.Name != ColStarStatus {
			return c.Name, c.Names(), true
		}
	}
	for _, f := range s.Fields {
		if len(f.Enum) > 0 && f.Name != ColArchiveStatus && f.Name != ColStarStatus &&
			(f.Name == "status" || strings.HasSuffix(f.Name, "Status")) {
			return f.Name, slices.Clone(f.Enum), true
		}
	}
	return "", nil, false
}

// Registry holds schemas by kind. It is safe for concurrent use.
type Registry struct {
	mu    sync.RWMutex
	byKey map[string]Schema
	order []string
	rev   int64
	enums enumSources

	attachMu sync.Mutex
	attached map[any]any // Attached's values
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry { return &Registry{byKey: map[string]Schema{}} }

// Register adds or replaces schemas.
func (r *Registry) Register(schemas ...Schema) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, s := range schemas {
		if _, ok := r.byKey[s.Kind]; !ok {
			r.order = append(r.order, s.Kind)
		}
		r.byKey[s.Kind] = r.enums.fill(s, true)
	}
	r.rev++
}

// Revision moves whenever a schema is registered or an overlay replaces
// schemas, so a reader can tell its copy of the registry is stale.
func (r *Registry) Revision() int64 {
	if r == nil {
		return 0
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.rev
}

// Get returns the schema for kind.
func (r *Registry) Get(kind string) (Schema, bool) {
	if r == nil {
		return Schema{}, false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	s, ok := r.byKey[kind]
	return s, ok
}

// List returns every schema in registration order.
func (r *Registry) List() []Schema {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Schema, len(r.order))
	for i, k := range r.order {
		out[i] = r.byKey[k]
	}
	return out
}

// DefaultSchemas returns a registry holding the built-in nouns, read from the
// embedded noun files (data/nouns/*.json). The files ship with the binary, so
// a problem in them is a build defect, and TestEmbeddedNounFilesLoad reports
// it before release.
func DefaultSchemas() *Registry {
	schemas, err := EmbeddedSchemas()
	if err != nil {
		panic("data: built-in noun files: " + err.Error())
	}
	r := NewRegistry()
	r.Register(schemas...)
	return r
}
