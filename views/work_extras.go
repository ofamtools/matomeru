package views

import (
	"fmt"
	"regexp"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/tree"
)

// WorkExtraIDPrefix starts the ID of every virtual Extras row.
const WorkExtraIDPrefix = "extra:"

// Extras row kinds, the workExtraKind fact.
const (
	WorkExtraKindHeader = "header"
	WorkExtraKindLane   = "lane"
	WorkExtraKindSource = "source"
)

// workExtraGroups is the order and label of the drawer's groups.
var workExtraGroups = []struct{ id, label string }{
	{"lanes", "Lanes"}, {"notes", "Notes"}, {"sources", "Sources"},
}

// WorkExtrasNodes lays out a work item's Extras drawer: virtual rows in up to
// three labelled groups (Lanes, Notes, Sources), each only when non-empty.
// noteNodes are the item's inline thread rows, kept unchanged; with no lanes
// or sources they are returned as they are.
func WorkExtrasNodes(taskID string, x data.WorkExtras, noteNodes []tree.Node) []tree.Node {
	if len(x.Lanes) == 0 && len(x.Sources) == 0 {
		return noteNodes // notes alone keep the plain thread, no group label
	}
	groups := map[string][]tree.Node{"notes": noteNodes}
	for _, l := range x.Lanes {
		groups["lanes"] = append(groups["lanes"], workExtraLaneNode(taskID, l))
	}
	for _, src := range x.Sources {
		groups["sources"] = append(groups["sources"], workExtraSourceNode(taskID, src))
	}
	var out []tree.Node
	for _, g := range workExtraGroups {
		rows := groups[g.id]
		if len(rows) == 0 {
			continue
		}
		out = append(out, tree.Node{
			ID: WorkExtraIDPrefix + taskID + ":" + g.id, Label: g.label, Tone: "muted", Gutter: "│", GutterTone: "muted",
			Facts: workExtraFacts(taskID, WorkExtraKindHeader, nil),
		})
		out = append(out, rows...)
	}
	return out
}

func workExtraFacts(taskID, kind string, extra map[string]any) map[string]any {
	f := map[string]any{"workExtra": true, "workExtraKind": kind, "parentTaskID": taskID}
	for k, v := range extra {
		f[k] = v
	}
	return f
}

func workExtraLaneNode(taskID string, l data.WorkExtraLane) tree.Node {
	mark := data.WorkMarkByKey(l.MarkKey)
	ref := l.Ref
	var meta []ui.TreeMeta
	for _, m := range []struct{ prefix, val, tone string }{
		{"⎇ ", l.Branch, "info"}, {"▣ ", shortID(l.Pane), "accent"}, {"PR ", l.PRURL, "info"},
	} {
		if strings.TrimSpace(m.val) != "" {
			meta = append(meta, ui.TreeMeta{Text: m.prefix + m.val, Tone: m.tone})
		}
	}
	nd := tree.Node{
		ID: WorkExtraIDPrefix + taskID + ":lane:" + l.ID, Scope: ref.Kind, Ref: &ref,
		Gutter: "│", GutterTone: "muted", Icon: mark.Glyph, IconTone: mark.Tone,
		Label: l.Title, Meta: meta, Badges: []ui.Badge{{Text: l.Status, Tone: mark.Tone}},
		Facts: workExtraFacts(taskID, WorkExtraKindLane, map[string]any{"laneID": l.ID, "paneID": l.Pane, "laneStatus": l.Status}),
	}
	for _, child := range l.Children {
		nd.Children = append(nd.Children, workExtraLaneNode(taskID, child))
	}
	return nd
}

func workExtraSourceNode(taskID string, src data.WorkExtraSource) tree.Node {
	ref := src.Ref
	badges := []ui.Badge{{Text: src.Lineage, Tone: "muted"}}
	if src.Archived {
		badges = append(badges, ui.Badge{Text: "archived", Tone: "muted"})
	}
	return tree.Node{
		ID: WorkExtraIDPrefix + taskID + ":source:" + src.ID, Scope: ref.Kind, Ref: &ref,
		Gutter: "│", GutterTone: "muted", Icon: "⤶", IconTone: "muted", Tone: "muted",
		Label: src.Title, Badges: badges,
		Facts: workExtraFacts(taskID, WorkExtraKindSource, map[string]any{"sourceID": src.ID, "lineage": src.Lineage}),
	}
}

func shortID(id string) string {
	if len(id) > 6 {
		return id[:6]
	}
	return id
}

var factPlaceholder = regexp.MustCompile(`\{([A-Za-z0-9_]+)\}`)

// ExpandFactText fills {fact} placeholders in a badge rule's text from facts.
func ExpandFactText(text string, facts map[string]any) string {
	return factPlaceholder.ReplaceAllStringFunc(text, func(m string) string {
		v, ok := facts[m[1:len(m)-1]]
		if !ok {
			return ""
		}
		return fmt.Sprint(v)
	})
}
