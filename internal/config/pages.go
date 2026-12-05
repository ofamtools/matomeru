package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"ofam.dev/matomeru/data"
	bundled "ofam.dev/matomeru/defaults/pages"
	"ofam.dev/ochazuke/ui"
)

const AppPageKind = "app"

// TemplatePageKind is a page whose routes are patterns ("index:{kind}"): one
// definition opens a page per value bound in the pattern, its {{...}}
// variables expanded in the page tree.
const TemplatePageKind = "template"

const (
	RecordCardKind = "record.card"
	RefCardKind    = "ref.card"
)

// PageDefinition is the ui.create_page payload shared by every page source.
// The existing slug is the route of an app page.
type PageDefinition struct {
	Pane     string `json:"pane,omitempty"`
	Task     string `json:"task,omitempty"`
	ID       string `json:"id,omitempty"`
	Title    string `json:"title"`
	Slug     string `json:"slug,omitempty"`
	PageKind string `json:"pageKind,omitempty"`
	Pinned   bool   `json:"pinned,omitempty"`
	BaseDir  string `json:"baseDir,omitempty"`
	Cwd      string `json:"cwd,omitempty"`
	// TabSetting names a boolean setting; when it is off the page is left
	// out of the top tab strip (it still opens by verb, key and palette).
	TabSetting string      `json:"tabSetting,omitempty"`
	Routes     []PageRoute `json:"routes,omitempty"`
	Root       ui.ViewNode `json:"root"`
}

// PageRoute is one route of a template page: a pattern whose {name}
// segments bind variables, the params it adds, and the instance's title.
type PageRoute struct {
	Pattern string            `json:"pattern"`
	Params  map[string]string `json:"params,omitempty"`
	Title   string            `json:"title,omitempty"`
}

func (p *PageDefinition) UnmarshalJSON(raw []byte) error {
	type definition PageDefinition
	var decoded definition
	if err := decodePageJSON(raw, &decoded); err != nil {
		return err
	}
	*p = PageDefinition(decoded)
	return nil
}

func decodePageJSON(raw []byte, into any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	return dec.Decode(into)
}

// PageFromRecord reads the same authored payload from the fields of a stored
// ui.page. String-encoded roots are supported by the store's page format.
func PageFromRecord(record data.Record) (PageDefinition, error) {
	page := PageDefinition{
		ID: record.ID, Title: record.Text("title"), Slug: record.Text("slug"),
		PageKind: record.Text("pageKind"), Pinned: record.Bool("pinned"), BaseDir: record.Text("baseDir"),
		TabSetting: record.Text("tabSetting"),
	}
	if ref, ok := record.RefField("pane"); ok {
		page.Pane = ref.ID
	}
	if ref, ok := record.RefField("task"); ok {
		page.Task = ref.ID
	}
	value, _ := record.Value("root")
	raw, err := json.Marshal(value)
	if err != nil {
		return page, err
	}
	if encoded, ok := value.(string); ok {
		raw = []byte(encoded)
	}
	if err := decodePageJSON(raw, &page.Root); err != nil {
		return page, err
	}
	if routes, ok := record.Value("routes"); ok && routes != nil {
		var decoded struct {
			Routes []PageRoute `json:"routes"`
		}
		if err := decodePageProps(map[string]any{"routes": routes}, &decoded); err != nil {
			return page, err
		}
		page.Routes = decoded.Routes
	}
	return page, page.Validate()
}

var pageKinds = declaredPageKinds()

func declaredPageKinds() []string {
	schema, _ := data.DefaultSchemas().Get(data.KindPage)
	field, _ := schema.Field("pageKind")
	kinds := slices.Clone(field.Enum)
	for _, page := range embeddedPages {
		if page.PageKind != "" && !slices.Contains(kinds, page.PageKind) {
			kinds = append(kinds, page.PageKind)
		}
	}
	return kinds
}

func PageKinds() []string { return slices.Clone(pageKinds) }

func PageNodeKinds() []string {
	return []string{
		ui.KindVStack, ui.KindHStack, ui.KindSplit, ui.KindGrid, ui.KindTabs, ui.KindPanel, ui.KindScroll, ui.KindOverlay,
		ui.KindCard, ui.KindText, ui.KindMarkdown, ui.KindTable, ui.KindTree, ui.KindInput, ui.KindForm, ui.KindPicker,
		ui.KindTerminal, ui.KindRaw, RecordCardKind, RefCardKind,
	}
}

func (p PageDefinition) Validate() error {
	if strings.TrimSpace(p.Title) == "" {
		return errors.New("title is required")
	}
	if p.Root.Kind == "" {
		return errors.New("root is required: a ViewNode with a kind")
	}
	if err := ValidatePageNode(p.Root); err != nil {
		return err
	}
	if p.PageKind != "" && !slices.Contains(pageKinds, p.PageKind) {
		return fmt.Errorf("pageKind %q is not one of %s", p.PageKind, strings.Join(pageKinds, ", "))
	}
	if p.PageKind == TemplatePageKind && len(p.Routes) == 0 {
		return errors.New("a template page needs routes (patterns such as \"index:{kind}\")")
	}
	return nil
}

// Route applies the same slug derivation as ui.create_page.
func (p PageDefinition) Route() string {
	if p.Slug != "" {
		return p.Slug
	}
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(p.Title) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		case b.Len() > 0 && !dash:
			b.WriteByte('-')
			dash = true
		}
	}
	if slug := strings.TrimSuffix(b.String(), "-"); slug != "" {
		return slug
	}
	return "page"
}

// PageTableProps bind a table to a noun. The columns use the same payload
// keys as an authored ViewNode table.
type PageTableProps struct {
	Noun    string            `json:"noun"`
	Columns []PageTableColumn `json:"columns"`
	Query   PageTableQuery    `json:"query"`
	// Layout is hierarchy when the table is a noun's index: it shows as a
	// tree when its noun has a hierarchy (work.hierarchyLayout, the schema's
	// defaultView and g t choose), and as a table otherwise; any other value,
	// or none, is always a table.
	Layout string `json:"layout"`
}

// TableLayoutHierarchy is PageTableProps.Layout for a noun index that shows
// its noun's hierarchy as a tree.
const TableLayoutHierarchy = "hierarchy"

// PageTableQuery narrows the records a bound table lists. ArchiveStatus is
// active or archived (any other value, or none, follows the global archived
// toggle).
type PageTableQuery struct {
	ArchiveStatus string `json:"archiveStatus"`
}

type PageTableColumn struct {
	Key   string `json:"key"`
	Title string `json:"title"`
	Width int    `json:"width"`
	Align string `json:"align"`
}

func (c *PageTableColumn) UnmarshalJSON(raw []byte) error {
	if len(raw) > 0 && raw[0] == '"' {
		if err := json.Unmarshal(raw, &c.Key); err != nil {
			return err
		}
		c.Title = c.Key
		return nil
	}
	type column PageTableColumn
	var decoded struct {
		column
		Name  string `json:"name"`
		Label string `json:"label"`
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return err
	}
	*c = PageTableColumn(decoded.column)
	if c.Key == "" {
		c.Key = decoded.Name
		if c.Key == "" {
			c.Key = c.Title
		}
	}
	if c.Title == "" {
		c.Title = decoded.Label
		if c.Title == "" {
			c.Title = c.Key
		}
	}
	return nil
}

type PagePanelProps struct {
	SummaryOf   string `json:"summaryOf"`
	SelectionOf string `json:"selectionOf"`
	// SelectionView is what a selectionOf panel draws for the bound table's
	// focused record: SelectionViewSummary (the default) or SelectionViewShow.
	SelectionView string `json:"selectionView"`
	// ShowLayout is the Show layout a selectionView show panel draws its
	// record in (a show.layout value, such as "column"); empty leaves the
	// choice to ShowLayoutSetting.
	ShowLayout string `json:"showLayout"`
	// ShowLayoutSetting names the setting whose value picks that layout
	// (index.paneLayout for the index pages); its value "show", or no
	// setting at all, keeps the Show tab's own layout (show.layout).
	ShowLayoutSetting string `json:"showLayoutSetting"`
	// SelectionRoute names the route (of the selected record's kind, or a
	// "*" route) a selectionView route panel composes: the page that route
	// opens for the selected record is drawn in the panel, the same page
	// definition, with the same node IDs, scopes and keys, as its own tab.
	SelectionRoute string `json:"selectionRoute"`
}

// The views a selectionOf panel can draw.
const (
	SelectionViewSummary = "summary"
	SelectionViewShow    = "show"
	// SelectionViewRoute composes the page of the selected record's
	// SelectionRoute into the panel.
	SelectionViewRoute = "route"
)

// SelectionViews lists the accepted selectionView values.
var SelectionViews = []string{SelectionViewSummary, SelectionViewShow, SelectionViewRoute}

// SettingPropSuffix marks a page prop whose value is a setting's name:
// "<prop>Setting": "<setting>" sets the node's <prop> to that setting's
// value each time the page is drawn ("ratio" and "gap" set the node's own
// layout fields), so a page's geometry and choices are settings the user
// changes without editing the page.
const SettingPropSuffix = "Setting"

// BoundPageTable reads the typed props of a table with a live noun source.
// Static authored tables continue to use the regular renderer props.
func BoundPageTable(n ui.ViewNode) (PageTableProps, bool, error) {
	var props PageTableProps
	if n.Kind != ui.KindTable || n.Props["noun"] == nil {
		return props, false, nil
	}
	if err := decodePageProps(n.Props, &props); err != nil {
		return props, false, err
	}
	if strings.TrimSpace(props.Noun) == "" || n.ID == "" {
		return props, false, errors.New("a bound table requires a noun and a node ID")
	}
	return props, true, nil
}

func BoundPagePanel(n ui.ViewNode) (PagePanelProps, error) {
	var props PagePanelProps
	if !selectionHost(n.Kind) || (n.Props["summaryOf"] == nil && n.Props["selectionOf"] == nil) {
		return props, nil
	}
	err := decodePageProps(n.Props, &props)
	return props, err
}

// selectionHost reports whether a node of kind can follow a table with
// summaryOf or selectionOf: a panel (framed) or a vstack (no frame, for a
// region whose composed page draws its own).
func selectionHost(kind string) bool {
	return kind == ui.KindPanel || kind == ui.KindVStack
}

func decodePageProps(value map[string]any, into any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, into)
}

func ValidatePageNode(root ui.ViewNode) error {
	kinds := PageNodeKinds()
	seen := map[string]bool{}
	tables := map[string]bool{}
	var panels []PagePanelProps
	var walk func(ui.ViewNode, string) error
	walk = func(n ui.ViewNode, path string) error {
		if !slices.Contains(kinds, n.Kind) {
			return fmt.Errorf("%s: unknown kind %q (one of %s)", path, n.Kind, strings.Join(kinds, ", "))
		}
		if n.ID != "" {
			if seen[n.ID] {
				return fmt.Errorf("%s: id %q is used twice", path, n.ID)
			}
			seen[n.ID] = true
		}
		if _, bound, err := BoundPageTable(n); err != nil {
			return fmt.Errorf("%s.props: %w", path, err)
		} else if bound {
			tables[n.ID] = true
		}
		if _, _, err := BoundPageTree(n); err != nil {
			return fmt.Errorf("%s.props: %w", path, err)
		}
		panel, err := BoundPagePanel(n)
		if err != nil {
			return fmt.Errorf("%s.props: %w", path, err)
		}
		if panel != (PagePanelProps{}) {
			if panel.SelectionView != "" && !slices.Contains(SelectionViews, panel.SelectionView) {
				return fmt.Errorf("%s.props.selectionView: %q is not one of %s", path, panel.SelectionView, strings.Join(SelectionViews, ", "))
			}
			if panel.SelectionView == SelectionViewRoute && panel.SelectionRoute == "" && n.Props["selectionRoute"+SettingPropSuffix] == nil {
				return fmt.Errorf("%s.props: selectionView route needs selectionRoute (or selectionRouteSetting)", path)
			}
			panels = append(panels, panel)
		}
		for i, child := range n.Children {
			if err := walk(child, fmt.Sprintf("%s.children[%d]", path, i)); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(root, "root"); err != nil {
		return err
	}
	for _, panel := range panels {
		for _, id := range []string{panel.SummaryOf, panel.SelectionOf} {
			if id != "" && !tables[id] {
				return fmt.Errorf("panel references %q, which is not a bound table", id)
			}
		}
	}
	return nil
}

// PropWarnings diagnoses unrecognized props on the bound widgets. The
// ViewNode keeps every prop so existing authored payloads remain usable.
func (p PageDefinition) PropWarnings() []string {
	var warnings []string
	var walk func(ui.ViewNode, string)
	walk = func(n ui.ViewNode, path string) {
		var keys []string
		switch {
		case n.Kind == ui.KindTable && n.Props["noun"] != nil:
			keys = []string{"noun", "columns", "query", "layout", "rows", "selected", "offset", "selectedCol", "visualFrom", "visualTo",
				"activeLink", "fill", "headless", "wrap", "rowGap", "lineGap", "header", "columnGap"}
		case n.Kind == ui.KindTree && n.Props["noun"] != nil:
			keys = slices.Clone(PageTreePropKeys)
		case selectionHost(n.Kind) && (n.Props["summaryOf"] != nil || n.Props["selectionOf"] != nil):
			keys = []string{"summaryOf", "selectionOf", "selectionView", "selectionRoute", "showLayout", "showLayoutSetting"}
		}
		if len(keys) > 0 {
			keys = append(keys, "borderToken", "rowToken", "semanticTokens", "trail")
			for _, key := range slices.Sorted(maps.Keys(n.Props)) {
				if !slices.Contains(keys, key) && !slices.Contains(keys, strings.TrimSuffix(key, SettingPropSuffix)) {
					warnings = append(warnings, fmt.Sprintf("%s.props: unknown prop %q", path, key))
				}
			}
		}
		for i, child := range n.Children {
			walk(child, fmt.Sprintf("%s.children[%d]", path, i))
		}
	}
	walk(p.Root, "root")
	return warnings
}

var embeddedPages, embeddedPageErr = readPageFiles(bundled.Files)

// PageFiles is the file-backed part of the page catalog. Read these files at
// startup and resolve mounted or stored definitions as they change.
type PageFiles struct {
	user []PageDefinition
}

func LoadPages(configDir string) (PageFiles, error) {
	if configDir == "" {
		return PageFiles{}, embeddedPageErr
	}
	user, err := readPageFiles(os.DirFS(filepath.Join(configDir, "pages")))
	return PageFiles{user: user}, errors.Join(embeddedPageErr, err)
}

func readPageFiles(files fs.FS) ([]PageDefinition, error) {
	entries, err := fs.ReadDir(files, ".")
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var definitions []PageDefinition
	var problems []error
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || filepath.Ext(name) != ".json" {
			continue
		}
		var page PageDefinition
		raw, err := fs.ReadFile(files, name)
		if err == nil {
			err = json.Unmarshal(raw, &page)
		}
		if err != nil {
			problems = append(problems, fmt.Errorf("pages/%s: %w", name, err))
			continue
		}
		definitions = append(definitions, page)
	}
	return definitions, errors.Join(problems...)
}

// Resolve overlays complete definitions in source order. A page can replace
// a previous definition by either ID or route. Existing positions are retained.
func (f PageFiles) Resolve(extensions, stored []PageDefinition) ([]PageDefinition, error) {
	var result []PageDefinition
	var problems []error
	for _, source := range [][]PageDefinition{embeddedPages, extensions, f.user, stored} {
		for _, page := range source {
			if err := page.Validate(); err != nil {
				problems = append(problems, fmt.Errorf("page %q: %w", page.Title, err))
				continue
			}
			page.Slug = page.Route()
			idx := slices.IndexFunc(result, func(p PageDefinition) bool {
				return page.ID != "" && p.ID == page.ID
			})
			route := slices.IndexFunc(result, func(p PageDefinition) bool { return p.Slug == page.Slug })
			if idx >= 0 && route >= 0 && idx != route {
				problems = append(problems, fmt.Errorf("page %q: ID and route %q match different pages", page.ID, page.Slug))
				continue
			}
			if idx = max(idx, route); idx >= 0 {
				if page.ID == "" {
					page.ID = result[idx].ID
				}
				result[idx] = page
			} else {
				result = append(result, page)
			}
		}
	}
	return result, errors.Join(problems...)
}
