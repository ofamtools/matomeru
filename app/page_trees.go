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

// pageTree is the live state of a data page's tree bound to a noun: the
// widget model (focus, folds, filter) and the record rows it has shown, so
// defaultFolded folds each record row once, when it first appears.
type pageTree struct {
	model *tree.Model
	kind  string
	seen  map[string]bool
}

// pageTreeFor returns the bound tree drawn as node id, if any.
func (a *App) pageTreeFor(id string) (*pageTree, bool) {
	if a.pageData == nil || id == "" {
		return nil, false
	}
	pt := a.pageData.trees[id]
	return pt, pt != nil
}

// bindPageTrees replaces every tree bound to a noun under node with the
// noun's records as rows.
func (a *App) bindPageTrees(node *ui.ViewNode) {
	if props, bound, _ := mtmconfig.BoundPageTree(*node); bound {
		*node = a.pageTreeView(*node, props)
		return
	}
	for i := range node.Children {
		a.bindPageTrees(&node.Children[i])
	}
}

func (a *App) pageTreeView(node ui.ViewNode, props mtmconfig.PageTreeProps) ui.ViewNode {
	if a.pageData.trees == nil {
		a.pageData.trees = map[string]*pageTree{}
	}
	pt := a.pageData.trees[node.ID]
	if pt == nil || pt.kind != props.Noun {
		pt = &pageTree{model: tree.New(nil), kind: props.Noun, seen: map[string]bool{}}
		a.pageData.trees[node.ID] = pt
	}
	schema := a.schema(props.Noun)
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
	styleOpts := a.styleOptions()
	nodes := pageTreeNodes(schema, recs, props, styleOpts)
	// Record rows draw the flag gutter; group and detail rows pad to it.
	pt.model.ShowGutter = styleOpts.FlagGutterOn()
	views.AlignGutterColumns(nodes, len(flagGutterOf(styleOpts)))
	if props.DefaultFolded {
		if pt.model.Folded == nil {
			pt.model.Folded = map[string]bool{}
		}
		for _, rec := range recs {
			if !pt.seen[rec.ID] {
				pt.seen[rec.ID] = true
				pt.model.Folded[rec.ID] = true
			}
		}
	}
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
	return node
}

// pageTreeNodes builds the rows: group rows (when props.Group is set), each
// holding one row per record whose children are its non-empty details.
func pageTreeNodes(schema data.Schema, recs []data.Record, props mtmconfig.PageTreeProps, opts views.StyleOptions) []tree.Node {
	var out []tree.Node
	groups := map[string]int{}
	for _, rec := range recs {
		row := pageTreeRecordNode(schema, rec, props, opts)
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

func pageTreeRecordNode(schema data.Schema, rec data.Record, props mtmconfig.PageTreeProps, opts views.StyleOptions) tree.Node {
	ref := rec.Ref()
	title := props.Title
	if title == "" {
		title = "{" + firstNonEmptyString(schema.SummaryField, "title") + "}"
	}
	label := expandRecordTemplate(title, rec)
	st := views.ResolveRecordStyle(schema, rec, opts)
	nd := tree.Node{
		ID: rec.ID, Label: label, LabelRuns: ui.MarkdownInlineRuns(label), Ref: &ref, Scope: schema.Kind,
		RowToken: st.RowTone, Icon: st.Icon, IconTone: st.IconTone, Badges: views.RowBadges(views.StatusBadges(schema, rec), opts),
	}
	views.AppendFlagGutter(&nd, opts.RowFlagsOf(rec, time.Now()), opts, false)
	for _, d := range props.Details {
		value := detailValue(rec, d)
		if value == "" {
			continue
		}
		text := "**" + firstNonEmptyString(d.Title, d.Key) + "** " + value
		nd.Children = append(nd.Children, tree.Node{ID: rec.ID + "/" + d.Key, Label: text, LabelRuns: ui.MarkdownInlineRuns(text), Ref: &ref})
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
