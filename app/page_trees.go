package app

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"ofam.dev/matomeru/data"
	mtmconfig "ofam.dev/matomeru/internal/config"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/tree"
)

// pageTree is the live state of a data page's tree bound to records: the
// widget model (focus, folds, filter) and the record rows it has shown, so
// defaultFolded folds each record row once, when it first appears. A tree
// over a query (rich_view.go) also keeps the page it is on, the query text
// it last read and its memoized matches.
type pageTree struct {
	model  *tree.Model
	kind   string
	seen   map[string]bool
	page   string
	query  string
	seeded bool
	source treeSource
}

// pageTreeFor returns the bound tree drawn as node id, if any.
func (a *App) pageTreeFor(id string) (*pageTree, bool) {
	if a.pageData == nil || id == "" {
		return nil, false
	}
	pt := a.pageData.trees[id]
	return pt, pt != nil
}

// bindPageTrees replaces every tree bound to records under node (on page)
// with its records as rows.
func (a *App) bindPageTrees(node *ui.ViewNode, page string) {
	if props, bound, _ := mtmconfig.BoundPageTree(*node); bound {
		*node = a.pageTreeView(*node, props, page)
		return
	}
	for i := range node.Children {
		a.bindPageTrees(&node.Children[i], page)
	}
}

func (a *App) pageTreeView(node ui.ViewNode, props mtmconfig.PageTreeProps, page string) ui.ViewNode {
	if a.pageData.trees == nil {
		a.pageData.trees = map[string]*pageTree{}
	}
	pt := a.pageData.trees[node.ID]
	if pt == nil || pt.kind != props.Noun {
		pt = &pageTree{model: tree.New(nil), kind: props.Noun, seen: map[string]bool{}}
		a.pageData.trees[node.ID] = pt
	}
	pt.page = page
	recs, values := a.pageTreeRecords(node.ID, pt, props)
	styleOpts := a.styleOptions()
	nodes := pageTreeNodes(a.schema, recs, values, props, styleOpts)
	// Record rows draw the flag gutter; group and detail rows pad to it.
	pt.model.ShowGutter = styleOpts.FlagGutterOn()
	views.AlignGutterColumns(nodes, len(flagGutterOf(styleOpts)))
	if props.DefaultFolded {
		pt.foldNew(pageTreeRecordIDs(nodes))
	}
	applyPageTreeLook(pt.model, props)
	a.applyTaskLaneStripsToTreeNodes(nodes)
	pt.model.SetNodes(nodes)
	a.registerTreeFilterable(node.ID, pt.model)
	view := pt.model.View(node.ID)
	node.Props = mergePageValues(node.Props, view.Props)
	node.Facts = mergePageValues(node.Facts, view.Facts)
	if node.Facts == nil {
		node.Facts = map[string]any{}
	}
	node.Facts["isTree"] = true
	node.Facts["count"] = len(recs)
	if node.Scope == "" {
		node.Scope = props.Noun
	}
	if props.Surface == mtmconfig.TreeSurfaceMarkdown {
		return pageTreeMarkdown(node, props)
	}
	return node
}

// pageTreeRecords are a bound tree's records: a query's matches (with each
// one's group values), or the noun's records in the sort prop's order.
func (a *App) pageTreeRecords(treeID string, pt *pageTree, props mtmconfig.PageTreeProps) ([]data.Record, []map[string]any) {
	if props.QuerySourced() {
		return a.sourcedTreeRecords(treeID, pt, props)
	}
	recs := slices.Clone(a.tableCandidates(props.Noun))
	if props.Sort != "" {
		slices.SortStableFunc(recs, func(x, y data.Record) int {
			c := strings.Compare(expandRecordTemplate(props.Sort, x), expandRecordTemplate(props.Sort, y))
			if props.SortDesc {
				return -c
			}
			return c
		})
	}
	return recs, nil
}

// foldNew folds each record row the tree has not shown before (once, so
// the user's unfold stays).
func (pt *pageTree) foldNew(ids []string) {
	if pt.model.Folded == nil {
		pt.model.Folded = map[string]bool{}
	}
	for _, id := range ids {
		if !pt.seen[id] {
			pt.seen[id] = true
			pt.model.Folded[id] = true
		}
	}
}

// applyPageTreeLook hands the tree widget the bound tree's look props: the
// guide style, a tone and a glyph per depth for rows with children, a blank
// row between sections, and whether listed groups with no rows are drawn.
// Each is written only when it changed (a change resets the render cache).
func applyPageTreeLook(tm *tree.Model, props mtmconfig.PageTreeProps) {
	if tm.GuideStyle != props.GuideStyle {
		tm.GuideStyle = props.GuideStyle
	}
	if !slices.Equal(tm.BranchTones, props.BranchTones) {
		tm.BranchTones = slices.Clone(props.BranchTones)
	}
	if !slices.Equal(tm.BranchGlyphs, props.BranchGlyphs) {
		tm.BranchGlyphs = slices.Clone(props.BranchGlyphs)
	}
	tm.GapBranches = props.GapBranches
	if show := props.EmptyGroups == mtmconfig.TreeEmptyGroupsShow; tm.ShowEmptyGroups != show {
		tm.SetShowEmptyGroups(show)
	}
}

// pageTreeNodes builds the rows: group rows (when props.Group is set), each
// holding one row per record whose children are its non-empty details. A
// record's query values (values[i], when given) become its row's Fields, so
// the tree groups it by a query's group levels.
func pageTreeNodes(schemaOf func(string) data.Schema, recs []data.Record, values []map[string]any, props mtmconfig.PageTreeProps, opts views.StyleOptions) []tree.Node {
	var out []tree.Node
	groups := map[string]int{}
	for i, rec := range recs {
		row := pageTreeRecordNode(schemaOf(rec.Kind), rec, props, opts)
		if i < len(values) {
			row.Fields = values[i]
		}
		if props.Group == "" {
			out = append(out, row)
			continue
		}
		key := expandRecordTemplate(props.Group, rec)
		idx, ok := groups[key]
		if !ok {
			idx = len(out)
			groups[key] = idx
			out = append(out, tree.Node{ID: "group:" + key, Label: key, LabelRuns: ui.MarkdownInlineRuns(key), Tone: "accent"})
		}
		out[idx].Children = append(out[idx].Children, row)
	}
	return out
}

// pageTreeRecordIDs are the IDs of the record rows among nodes: the top
// rows, or the rows inside each group row.
func pageTreeRecordIDs(nodes []tree.Node) []string {
	var ids []string
	for _, nd := range nodes {
		if nd.Ref != nil {
			ids = append(ids, nd.ID)
			continue
		}
		for _, ch := range nd.Children {
			ids = append(ids, ch.ID)
		}
	}
	return ids
}

// pageTreeRecordNode is one record's row. Its ID is the record's ID on a
// tree of one noun and its ref (kind:id) on a tree of every noun, where two
// nouns may share an ID.
func pageTreeRecordNode(schema data.Schema, rec data.Record, props mtmconfig.PageTreeProps, opts views.StyleOptions) tree.Node {
	ref := rec.Ref()
	id := rec.ID
	if props.Noun == "" {
		id = data.RefText(ref)
	}
	title := props.Title
	if title == "" {
		title = "{" + firstNonEmptyString(schema.SummaryField, "title") + "}"
	}
	label := expandRecordTemplate(title, rec)
	if strings.TrimSpace(label) == "" {
		label = rec.ID
	}
	st := views.ResolveRecordStyle(schema, rec, opts)
	nd := tree.Node{
		ID: id, Label: label, LabelRuns: ui.MarkdownInlineRuns(label), Ref: &ref, Scope: schema.Kind,
		RowToken: st.RowTone, Icon: st.Icon, IconTone: st.IconTone, Badges: views.RowBadges(views.StatusBadges(schema, rec), opts),
	}
	views.AppendFlagGutter(&nd, opts.RowFlagsOf(rec, time.Now()), opts, false)
	for _, d := range props.Details {
		value := detailValue(rec, d)
		if value == "" {
			continue
		}
		text := "**" + firstNonEmptyString(d.Title, d.Key) + "** " + value
		nd.Children = append(nd.Children, tree.Node{ID: id + "/" + d.Key, Label: text, LabelRuns: ui.MarkdownInlineRuns(text), Ref: &ref})
	}
	return nd
}

// detailValue is the Markdown of a record's value for one detail, "" when
// the record has none.
func detailValue(rec data.Record, d mtmconfig.PageTreeDetail) string {
	v, ok := recordTemplateValue(rec, d.Key)
	if !ok {
		return ""
	}
	var text string
	switch x := v.(type) {
	case []any:
		parts := make([]string, 0, len(x))
		for _, item := range x {
			if s := strings.TrimSpace(fmt.Sprint(item)); s != "" {
				parts = append(parts, s)
			}
		}
		text = strings.Join(parts, firstNonEmptyString(d.Join, ", "))
	case map[string]any:
		if len(x) == 0 {
			return ""
		}
		raw, _ := json.Marshal(x)
		text = string(raw)
	default:
		text = strings.TrimSpace(fmt.Sprint(x))
		if text == "0" && d.Format != "code" {
			return ""
		}
	}
	if text == "" {
		return ""
	}
	if d.Format == "code" {
		return "`" + strings.ReplaceAll(text, "`", "'") + "`"
	}
	return text
}

var recordTemplateRe = regexp.MustCompile(`\{([A-Za-z0-9_.]+)(?::(day|time))?\}`)

// expandRecordTemplate replaces each {field} in tmpl with the record's value
// ({field:day} and {field:time} format a time).
func expandRecordTemplate(tmpl string, rec data.Record) string {
	out := recordTemplateRe.ReplaceAllStringFunc(tmpl, func(m string) string {
		parts := recordTemplateRe.FindStringSubmatch(m)
		v, ok := recordTemplateValue(rec, parts[1])
		if !ok {
			return ""
		}
		if t, isTime := v.(time.Time); isTime {
			switch parts[2] {
			case "day":
				return t.Local().Format("2006-01-02 Mon")
			case "time":
				return t.Local().Format("15:04:05")
			}
			return t.UTC().Format(time.RFC3339Nano)
		}
		return strings.TrimSpace(fmt.Sprint(v))
	})
	return strings.Join(strings.Fields(strings.ReplaceAll(out, "``", "")), " ")
}

func recordTemplateValue(rec data.Record, field string) (any, bool) {
	switch field {
	case "id":
		return rec.ID, rec.ID != ""
	case "createdAt":
		return rec.CreatedAt, !rec.CreatedAt.IsZero()
	case "updatedAt":
		return rec.UpdatedAt, !rec.UpdatedAt.IsZero()
	}
	v, ok := rec.Value(field)
	if !ok || v == nil {
		return nil, false
	}
	return v, true
}

func firstNonEmptyString(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
