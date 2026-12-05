package views

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/internal/pageview"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
)

// section is one related section of a Show page.
type section struct {
	key, title string
	targetKind string // schema kind of records in this section, when known
	field      string // reference field linking those records to the Show page's record
	relKind    string // relation kind for relation-backed sections
	entries    []sectionEntry
	always     bool // shown even when empty
	creatable  bool // targetKind is a registered schema
}

// sectionTitle names a snapshot section: its declared title, or one made from
// the relation kind and the side the record is on.
func sectionTitle(sec data.ShowSection) string {
	if sec.Title != "" {
		return sec.Title
	}
	if !sec.Always && sec.Direction == data.Incoming {
		return Label(sec.RelKind) + " of"
	}
	return Label(sec.RelKind)
}

// sectionOf lays out one snapshot section: an entry per link.
func sectionOf(src data.ShowSection) section {
	sec := section{key: src.Key, title: sectionTitle(src), targetKind: src.TargetKind, field: src.Field, relKind: src.RelKind,
		always: src.Always, creatable: src.Creatable}
	for _, link := range src.Links {
		id := "show.sec." + src.Key + "." + data.RefText(link.Ref)
		sec.entries = append(sec.entries, sectionEntry{id: id, ref: link.Ref, schema: link.Schema, rec: link.Record, pres: link.Presentation, place: link.Place})
	}
	return sec
}

// relatedSections lays out the related side of a Show page from its snapshot.
// A relation section named like an earlier one joins it: a task's notes by
// reference and its notes by "about" are one "Notes" list.
func relatedSections(snap data.ShowSnapshot, opts ShowOptions) []section {
	var out []section
	for _, src := range snap.Sections {
		sec := sectionOf(src)
		named := slices.IndexFunc(out, func(s section) bool { return s.title == sec.title })
		if src.RelKind == "" || named < 0 {
			out = append(out, sec)
			continue
		}
		out[named].entries = append(out[named].entries, sec.entries...)
	}
	return out
}

// ShowView renders the Show page of any record: a header with its title,
// Ref, status, star and archive badges and action hints, then its regions:
// Props (one focusable row per property), its content, its timeline and its
// connections. Every related row carries the Scope and Ref of the record it
// shows, so with focusID on one the context chain runs from that record,
// through the page's record, to the app, and "enter" opens the focused
// record's own Show page. show.layout only chooses the container the same
// regions sit in.
// focusID names the focused node; it is used to say what "enter" opens.
//
// The page is drawn from snap alone (the store's LoadShowSnapshot): nothing
// here reads the store.
func ShowView(snap data.ShowSnapshot, focusID string) ui.ViewNode {
	return ShowViewWith(snap, focusID, DefaultShowOptions())
}

// ShowOptions choose what a Show page includes and which layout it uses.
type ShowOptions struct {
	// Layout selects the container the Show page's regions sit in: "ledger"
	// (default, one column with a label margin), "stacked" (one narrow
	// column), "column", or "classic" (two columns: Props beside the rest).
	Layout string
	// Width is the available terminal width; when Layout is "ledger" and Width
	// is positive and below StackedBelowCols, the presenter switches to "stacked".
	Width int
	// StackedBelowCols is the width threshold below which "ledger" falls back to
	// "stacked" (defaults to 100).
	StackedBelowCols int
	// MarginWidth sets the ledger left-margin width in cells (defaults to 16).
	MarginWidth int
	// HideEmptyRelations collapses all 0-item relation sections behind one
	// focusable fold toggle row ("▸ N empty · space to show").
	HideEmptyRelations bool
	// EmptyFoldExpanded controls whether the collapsed empty-relations fold is
	// currently expanded.
	EmptyFoldExpanded bool
	// GroupLabelsOnce prints a relation group's label only on its first row.
	GroupLabelsOnce bool
	// FilterSections makes each relation section declare the filter trait, so
	// / narrows its rows (setting show.sectionFilter).
	FilterSections bool
	// SectionTallies shows compact per-section status tallies (e.g. "1 doing · 2 todo").
	SectionTallies bool
	// ShowMetadata lists the bookkeeping properties (FieldSpec.Bookkeeping:
	// created, updated, revision) among the Props rows; false is the one
	// opt-out that leaves them off the page (setting show.metadata).
	ShowMetadata bool
	// ShowEmptyFields lists every property, set or not ("—" when unset);
	// false lists only the properties that hold a value (the record page's
	// show-empty toggle, setting show.empty).
	ShowEmptyFields bool
	// ShowEmptyRelations keeps the declared relation sections that hold
	// nothing, so every association has its place; false leaves them out.
	ShowEmptyRelations bool
	// TitleLines caps the Show header's title rows (0: showTitleMaxLines).
	// At 1 the header title is one line cut with "…", the column layout puts
	// the header badges on that line when they fit, and the title field
	// stays a Props row so its whole text is on the page.
	TitleLines int
	// WrapFieldRows wraps a text field row's value that does not fit the
	// width under its label (hanging indent) instead of cutting it with "…".
	WrapFieldRows bool
	// CellFocus splits each Props row into a name cell and a value cell, and
	// each one-column relation line into a title cell and a meta cell, each
	// focusable on its own (facts cellRow, cellCol), so the focus and the
	// keys land on one cell (setting show.cellFocus). false keeps one
	// focusable row each.
	CellFocus bool
	// FieldGroups orders the Props rows by field group (data.FieldGroupOf),
	// in this order, the noun's field order kept inside a group (setting
	// show.fieldGroups); nil keeps the noun's field order alone
	// (show.fieldOrder=schema).
	FieldGroups []string
	// FlagGutter are the flag gutter columns each related record's row
	// draws in its marker column (StyleOptions.FlagGutter when on); none
	// keeps the plain unread/star marker.
	FlagGutter []string
	// Pinned reports whether the workspace pins a related record; nil is
	// never.
	Pinned func(core.Ref) bool
	// ExtraBadges appends caller-supplied badges (e.g. preview hints) directly
	// to the Show header during presentation.
	ExtraBadges []ui.Badge
	// ShowContent renders full Markdown body and multi-line/long-text fields
	// in dedicated readable panels without truncation.
	ShowContent bool
	// TitleAttachmentChips lifts @/path attachments out of the header title
	// onto their own chip line, so a long path never crowds the prose.
	TitleAttachmentChips bool
	// ResolvedFiles supplies disk contents loaded by the caller for fields
	// annotated with ContentFile (or keyed by "body").
	ResolvedFiles map[string]string
	// RelatedScrollOffset is an explicit vertical scroll offset for
	// show.related, set while the user scrolls the column. nil leaves the
	// renderer's stateful focus follow in charge.
	RelatedScrollOffset *int
	// PropsScrollOffset is the same for show.props.scroll.
	PropsScrollOffset *int
	// KeepHeaderFieldsInProps repeats fields across the header and Props:
	// status columns stay Props rows beside their header badges, and the
	// header summary line may repeat a field Props lists. false (the default)
	// shows every field once: status in the header, other fields in Props.
	KeepHeaderFieldsInProps bool
	// DeclarativePresentations draws references from their noun's declared
	// presentation forms (data.ResolvedPresentation): a title, or
	// "(missing task)" for a dead one, and never kind:id. false keeps the
	// raw reference text.
	DeclarativePresentations bool
	// RelationRows draws each relation section as one more Props row
	// ("NOUN (count)", folding like a tree row) instead of a separate
	// Connections region (setting index.paneRelationRows; false keeps the
	// Connections region).
	RelationRows bool
	// ExpandedRelations are the relation rows that are unfolded, by section
	// key; their records follow the row.
	ExpandedRelations map[string]bool
	// RelationCards draws an unfolded relation's records as cards in one
	// bordered block with one rule between cards (setting
	// index.paneRelationCards); false draws one line per record.
	RelationCards bool
}

// refPresentation is a field link's resolved presentation, or the missing
// one when the snapshot holds no link for target.
func refPresentation(link data.ShowLink, target core.Ref) data.ResolvedPresentation {
	if link.Presentation.Label == "" {
		return data.MissingPresentation(target, data.FormChip)
	}
	return link.Presentation
}

// showScrollProps are the props of a Show scroll column: the record as its
// content identity (scrollKey), and the explicit offset when one is set.
func showScrollProps(ref core.Ref, offset *int) map[string]any {
	props := map[string]any{"scrollKey": data.RefText(ref)}
	if offset != nil {
		props["offset"] = *offset
	}
	return props
}

// DefaultShowOptions returns the default ledger Show page options.
func DefaultShowOptions() ShowOptions {
	return ShowOptions{
		Layout:             ShowLayoutLedger,
		StackedBelowCols:   defaultStackedBelowCols,
		MarginWidth:        defaultLedgerMarginWidth,
		GroupLabelsOnce:    true,
		ShowMetadata:       true,
		SectionTallies:     true,
		FilterSections:     true,
		ShowEmptyRelations: true,
		ShowContent:        true,

		TitleAttachmentChips:     true,
		DeclarativePresentations: true,
	}
}

func formatListItem(item any) string {
	m, ok := item.(map[string]any)
	if !ok {
		if s := strings.TrimSpace(data.Text(item)); s != "" {
			return "• " + s
		}
		return ""
	}
	pick := func(exclude map[string]bool, keys ...string) (string, string) {
		for _, k := range keys {
			if exclude[k] {
				continue
			}
			if s := strings.TrimSpace(data.Text(m[k])); s != "" {
				return k, s
			}
		}
		return "", ""
	}
	used := map[string]bool{}
	pk, primary := pick(used, "label", "title", "name", "id", "text", "value", "path", "url")
	if pk != "" {
		used[pk] = true
	}
	kk, kind := pick(used, "kind")
	if kk != "" && kind != primary {
		used[kk] = true
	} else {
		kind = ""
	}
	dk, detail := pick(used, "description", "detail", "summary", "notes")
	if dk != "" && detail != primary {
		used[dk] = true
	} else {
		detail = ""
	}
	lk, loc := pick(used, "path", "url", "value")
	if lk != "" && loc != primary && loc != detail {
		used[lk] = true
	} else {
		loc = ""
	}
	var line string
	switch {
	case kind != "" && primary != "":
		line = fmt.Sprintf("[%s] %s", kind, primary)
	case primary != "":
		line = primary
	case kind != "":
		line = kind
	}
	if loc != "" {
		if line != "" {
			line += " (" + loc + ")"
		} else {
			line = loc
		}
	}
	if detail != "" {
		if line != "" {
			line += " — " + detail
		} else {
			line = detail
		}
	}
	if line == "" {
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		parts := make([]string, 0, len(keys))
		for _, k := range keys {
			if s := strings.TrimSpace(data.Text(m[k])); s != "" {
				parts = append(parts, k+": "+s)
			}
		}
		line = strings.Join(parts, ", ")
	}
	if line == "" {
		return ""
	}
	return "• " + line
}

func formatListContent(v any) string {
	var items []any
	switch x := v.(type) {
	case []any:
		items = x
	case []string:
		items = make([]any, len(x))
		for i, s := range x {
			items[i] = s
		}
	case []map[string]any:
		items = make([]any, len(x))
		for i, m := range x {
			items[i] = m
		}
	case string:
		trimmed := strings.TrimSpace(x)
		if trimmed == "" {
			return ""
		}
		if strings.HasPrefix(trimmed, "[") {
			var parsed []any
			if err := json.Unmarshal([]byte(trimmed), &parsed); err == nil {
				items = parsed
			}
		}
		if len(items) == 0 {
			return "• " + trimmed
		}
	default:
		return ""
	}
	var lines []string
	for _, it := range items {
		if ln := formatListItem(it); ln != "" {
			lines = append(lines, ln)
		}
	}
	return strings.Join(lines, "\n")
}

func isPathContentField(schema data.Schema, name string) bool {
	if name == "path" || name == "filePath" {
		return true
	}
	for _, f := range schema.Fields {
		if f.Name == name && f.Type == core.ParamPath {
			return true
		}
	}
	return false
}

func buildContentPanel(schema data.Schema, name, format, raw string) ui.ViewNode {
	var child ui.ViewNode
	switch format {
	case data.ShowFormatMarkdown:
		child = ui.ViewNode{
			ID:    "show.content." + name + ".md",
			Kind:  ui.KindMarkdown,
			Props: map[string]any{"markdown": raw, "wrap": true},
		}
	case data.ShowFormatCode:
		child = ui.ViewNode{
			ID:    "show.content." + name + ".code",
			Kind:  ui.KindText,
			Tone:  "md.code",
			Props: map[string]any{"text": raw, "wrap": true},
		}
	case data.ShowFormatList:
		child = ui.ViewNode{
			ID:    "show.content." + name + ".list",
			Kind:  ui.KindText,
			Props: map[string]any{"text": raw, "wrap": true},
		}
	default:
		child = ui.ViewNode{
			ID:    "show.content." + name + ".text",
			Kind:  ui.KindText,
			Props: map[string]any{"text": raw, "wrap": true},
		}
	}
	return showContentPanel(schema, name, format, raw, child)
}

func showContentPanel(schema data.Schema, name, format, raw string, child ui.ViewNode) ui.ViewNode {
	title := fieldTitle(schema, name)
	facts := map[string]any{
		"contentField": name,
		"showFormat":   format,
		"label":        strings.ToLower(title),
		"crumb":        title,
		"copy":         raw,
	}
	if isPathContentField(schema, name) {
		facts["tokenType"] = "path"
		facts["path"] = strings.TrimSpace(raw)
	}
	return ui.ViewNode{
		ID:        "show.content." + name,
		Kind:      ui.KindPanel,
		Scope:     "show.content",
		Focusable: true,
		Title:     title,
		Border:    true,
		Facts:     facts,
		Children:  []ui.ViewNode{child},
	}
}

// structuredContentPanel renders fields whose values use a format other than plain text.
func structuredContentPanel(schema data.Schema, name, format string, value any) (ui.ViewNode, bool) {
	switch format {
	case data.ShowFormatList:
		if list := formatListContent(value); list != "" {
			return buildContentPanel(schema, name, format, list), true
		}
	case data.ShowFormatViewNode:
		root, err := pageview.Decode(value)
		if err != nil {
			root = text("", "This tree cannot be read: "+err.Error(), "error")
		}
		if root.Kind != "" {
			return showContentPanel(schema, name, format, "", inlineShowTree(root)), true
		}
	default:
		return ui.ViewNode{}, false
	}
	return ui.ViewNode{}, true
}

// Show already scrolls, so the authored outer viewport fills its natural height.
func inlineShowTree(root ui.ViewNode) ui.ViewNode {
	if root.Kind == ui.KindScroll {
		root.Box.FixedH, root.Box.MinH, root.Box.MaxH, root.Box.Flex = 0, 0, 0, 0
	}
	return flowCanvasTree(root)
}

// contentPanels builds readable full-content panels from declarative schema
// FieldSpec.ShowFormat / ContentFile metadata, with a generic fallback for
// undeclared/extension string fields. It also returns the set of field names
// rendered so Props and show.header do not show abbreviated duplicates.
func contentPanels(schema data.Schema, rec data.Record, opts ShowOptions) ([]ui.ViewNode, map[string]bool) {
	merged := rec.MergedFields()
	if len(merged) == 0 && len(opts.ResolvedFiles) == 0 {
		return nil, nil
	}
	recTitle := strings.TrimSpace(Title(schema, rec))

	byName := make(map[string]*data.FieldSpec, len(schema.Fields))
	order := make([]string, 0, len(schema.Fields)+len(merged))
	seen := make(map[string]bool, len(schema.Fields)+len(merged))
	for i := range schema.Fields {
		f := &schema.Fields[i]
		byName[f.Name] = f
		order = append(order, f.Name)
		seen[f.Name] = true
	}
	var extras []string
	for name := range merged {
		if !seen[name] {
			extras = append(extras, name)
		}
	}
	slices.Sort(extras)
	order = append(order, extras...)

	fallbackFile := strings.TrimSpace(opts.ResolvedFiles["body"])
	fallbackRaw := opts.ResolvedFiles["body"]
	if fallbackFile == "" {
		for _, f := range schema.Fields {
			if f.ContentFile {
				if raw := opts.ResolvedFiles[f.Name]; strings.TrimSpace(raw) != "" {
					fallbackFile = strings.TrimSpace(raw)
					fallbackRaw = raw
					break
				}
			}
		}
	}

	var out []ui.ViewNode
	rendered := map[string]bool{}
	usedFile := false

	for _, name := range order {
		f := byName[name]
		if f != nil && f.ContentFile {
			continue
		}
		v, ok := merged[name]
		format := ""
		if f != nil {
			format = f.ShowFormat
			if format == "" && f.Role == data.FieldRoleBody {
				format = data.ShowFormatMarkdown
			}
		}

		// File-backed body fallback: prefer non-empty inline body, fall back to resolved file.
		if name == "body" {
			inlineStr, _ := v.(string)
			if strings.TrimSpace(inlineStr) == "" && fallbackFile != "" {
				out = append(out, buildContentPanel(schema, name, data.ShowFormatMarkdown, fallbackRaw))
				rendered[name] = true
				usedFile = true
				continue
			}
		}
		if !ok || v == nil {
			continue
		}
		if panel, handled := structuredContentPanel(schema, name, format, v); handled {
			if panel.ID != "" {
				out = append(out, panel)
				rendered[name] = true
			}
			continue
		}

		if _, isRef := data.AsRef(v); isRef {
			continue
		}
		if f != nil && f.Type == core.ParamRef {
			continue
		}

		raw, isStr := v.(string)
		if !isStr {
			continue
		}
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		multiline := strings.Contains(trimmed, "\n")

		if format != "" {
			if name == schema.SummaryField && !multiline && len([]rune(trimmed)) <= 80 && trimmed == recTitle {
				continue
			}
			out = append(out, buildContentPanel(schema, name, format, raw))
			rendered[name] = true
			continue
		}

		// Generic fallback for undeclared/extension string fields (and long plain strings).
		if name == "title" || name == "name" || name == schema.SummaryField {
			continue
		}
		if f != nil && len(f.Enum) > 0 {
			continue
		}
		longText := len([]rune(trimmed)) > 40
		if !multiline && !longText {
			continue
		}
		fallbackFormat := data.ShowFormatMarkdown
		if f != nil && f.Type == core.ParamPath {
			fallbackFormat = data.ShowFormatText
		}
		out = append(out, buildContentPanel(schema, name, fallbackFormat, raw))
		rendered[name] = true
	}

	// If the schema has a ContentFile field (or caller supplied ResolvedFiles["body"])
	// and no body panel consumed it yet, render the resolved file content directly.
	if !usedFile && len(opts.ResolvedFiles) > 0 {
		for _, f := range schema.Fields {
			if f.ContentFile {
				if raw := opts.ResolvedFiles[f.Name]; strings.TrimSpace(raw) != "" && !rendered["body"] {
					out = append(out, buildContentPanel(schema, f.Name, data.ShowFormatMarkdown, raw))
					usedFile = true
					break
				}
			}
		}
		if !usedFile && !rendered["body"] {
			if raw := opts.ResolvedFiles["body"]; strings.TrimSpace(raw) != "" {
				out = append(out, buildContentPanel(schema, "body", data.ShowFormatMarkdown, raw))
				rendered["body"] = true
			}
		}
	}
	return out, rendered
}

// ShowViewWith is ShowView with options: the ledger presenter draws every
// layout but the one-column ShowLayoutColumn, which draws the same Props
// region and relation rows with its own section headings.
func ShowViewWith(snap data.ShowSnapshot, focusID string, opts ShowOptions) ui.ViewNode {
	sections := relatedSections(snap, opts)
	if opts.effectiveLayout() == ShowLayoutColumn {
		return showViewColumn(snap, sections, focusID, opts)
	}
	return showViewLedger(snap, sections, focusID, opts)
}

// markBadges are the header badges of a pinned or marked record.
func markBadges(snap data.ShowSnapshot) []ui.Badge {
	var badges []ui.Badge
	if snap.Pinned {
		badges = append(badges, ui.Badge{Text: "pinned", Tone: "warning"})
	}
	if snap.Marked {
		badges = append(badges, ui.Badge{Text: "marked", Tone: "warning"})
	}
	return badges
}
