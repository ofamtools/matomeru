package views

import (
	"fmt"

	"ofam.dev/ochazuke/layout"
	"ofam.dev/ochazuke/ui"
)

// ProjectNavSectionScrollPrefix prefixes the ID of the scroll viewport that
// holds the child rows of one capped Project left-nav section.
const ProjectNavSectionScrollPrefix = "project.nav.section.scroll."

// ProjectNavSectionMorePrefix prefixes the ID of the indicator row drawn under
// a capped Project left-nav section.
const ProjectNavSectionMorePrefix = "project.nav.section.more."

// markProjectNavSectionEdges records the truthful atTop / atBottom facts on a
// section's child rows: the first row is the section's top edge and the last
// row its bottom edge, whether or not the section is capped.
func markProjectNavSectionEdges(rows []ui.ViewNode) {
	// A row's sub-line (a task's lane strip) is not a row to stop on.
	first, last := -1, -1
	for i := range rows {
		if rows[i].Facts["navSubLine"] == true {
			continue
		}
		if first < 0 {
			first = i
		}
		last = i
	}
	for i := range rows {
		rows[i].Facts["atTop"] = i == first
		rows[i].Facts["atBottom"] = i == last
	}
}

// capProjectNavSectionRows returns the child rows of one section as they are
// placed in the nav list. With maxItems <= 0, or no more rows than maxItems,
// the rows are returned unchanged. Otherwise they are placed in a scroll
// viewport maxItems rows high, followed by a one-row indicator of how many
// rows the section holds. The viewport follows the focus through the shared
// ui.KindScroll mechanism, and every row stays in the drawing order, so j / k
// walk all of them before leaving the section.
func capProjectNavSectionRows(projectID, secKey string, rows []ui.ViewNode, maxItems int) []ui.ViewNode {
	markProjectNavSectionEdges(rows)
	total := len(rows)
	if maxItems <= 0 || total <= maxItems {
		return rows
	}
	return []ui.ViewNode{
		{
			ID:    ProjectNavSectionScrollPrefix + secKey,
			Kind:  ui.KindScroll,
			Scope: ScopeProjectNav,
			Box:   layout.Constraints{FixedH: maxItems},
			Props: map[string]any{"scrollKey": projectID + "/" + secKey},
			Facts: map[string]any{"section": secKey, "navSectionCapped": true, "count": total, "maxItems": maxItems},
			Children: []ui.ViewNode{{
				ID:       ProjectNavSectionScrollPrefix + secKey + ".list",
				Kind:     ui.KindVStack,
				Children: rows,
			}},
		},
		{
			ID:    ProjectNavSectionMorePrefix + secKey,
			Kind:  ui.KindText,
			Tone:  "muted",
			Box:   layout.Constraints{FixedH: 1},
			Props: map[string]any{"text": fmt.Sprintf("      ↕ %d of %d shown", maxItems, total)},
			Facts: map[string]any{"section": secKey, "navSectionMore": true, "count": total, "hidden": total - maxItems},
		},
	}
}

// revealProjectNavCurrentRow scrolls a capped section so the row marked
// navCurrent (the record the content panel shows) is inside the viewport,
// through the viewport's "offset" prop. It does nothing when the section is
// not capped, holds no current row, or holds the focused row: the viewport
// then follows the focus as before.
func revealProjectNavCurrentRow(placed, rows []ui.ViewNode, focusID string) {
	if len(placed) == 0 || placed[0].Kind != ui.KindScroll || placed[0].Facts["navSectionCapped"] != true {
		return
	}
	current := -1
	for i, r := range rows {
		if focusID != "" && r.ID == focusID {
			return
		}
		if current < 0 && r.Facts["navCurrent"] == true {
			current = i
		}
	}
	if current < 0 {
		return
	}
	view := placed[0].Box.FixedH
	offset := min(max(current-view/2, 0), max(len(rows)-view, 0))
	placed[0].Props["offset"] = offset
	placed[0].Facts["navRevealedOffset"] = offset
}
