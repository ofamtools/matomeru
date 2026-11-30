package app

import (
	"fmt"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/modal"
	"ofam.dev/ochazuke/widgets/picker"
)

const CmdWorkLegend = "work.legend"

// workLegendEntry is one row of the legend: a glyph, its tone and what it
// means, under the part of the row it is drawn in.
type workLegendEntry struct {
	ID, Where, Label, Meaning string
	Glyph, Tone               string
}

func (e workLegendEntry) title() string {
	return e.Where + " · " + e.Label + " — " + e.Meaning
}

// workRowBadgeLegend lists the badges and counts a Work outline row carries
// beside its title, which no gutter column or status icon explains.
var workRowBadgeLegend = []workLegendEntry{
	{ID: "badge.unreviewed", Label: "Not reviewed", Meaning: "Finished work you have not reviewed (g x marks it reviewed)", Glyph: data.WorkUnreviewedGlyph, Tone: "work.mark.done"},
	{ID: "badge.lanes", Label: "Lanes", Meaning: "Lanes working on the item (t opens them)", Glyph: "⎇N", Tone: "info"},
	{ID: "badge.sources", Label: "Sources", Meaning: "Raw items this one was refined from (t opens them)", Glyph: "⤶N", Tone: "muted"},
	{ID: "badge.notes", Label: "Notes", Meaning: "Notes on the item; a leading ● means an agent note is unread", Glyph: "💬 N", Tone: "muted"},
	{ID: "badge.attachments", Label: "Attachments", Meaning: "Files attached to the item or its notes", Glyph: "📎 N", Tone: "info"},
	{ID: "badge.folded", Label: "Folded rows", Meaning: "Rows hidden under a folded item", Glyph: "(+N)", Tone: "muted"},
	{ID: "badge.alias", Label: "Also here", Meaning: "The item is listed again under another of its features", Glyph: "also here", Tone: "muted"},
	{ID: "badge.marked", Label: "Marked", Meaning: "The row is marked for a batch action", Glyph: "●", Tone: "accent"},
}

// workLegendEntries is the whole legend in reading order: the gutter columns
// left to right as they are configured, each with its glyphs in precedence
// order, then the status icons, then the row badges. Columns and glyphs come
// from the rules that draw them, and status icons from the task schema.
func (a *App) workLegendEntries() []workLegendEntry {
	var out []workLegendEntry
	names := a.workGutterColumns()
	if names == nil {
		names = data.WorkGutterColumnNames()
	}
	for i, col := range data.WorkGutterColumns(names) {
		where := fmt.Sprintf("Gutter %d %s", i+1, strings.ToLower(col.Label))
		for _, cell := range col.Cells() {
			out = append(out, workLegendEntry{
				ID: "gutter." + col.Name + "." + cell.Key, Where: where, Label: cell.Label, Meaning: cell.Meaning,
				Glyph: cell.LegendGlyph(), Tone: cell.LegendTone(),
			})
		}
	}
	if col, ok := a.schema(data.KindTask).StatusColumn("workStatus"); ok {
		for _, v := range col.Values {
			if v.Icon == "" {
				continue
			}
			out = append(out, workLegendEntry{
				ID: "status." + v.Name, Where: "Status icon", Label: v.Label, Meaning: "Work status " + v.Name,
				Glyph: v.Icon, Tone: v.IconTone,
			})
		}
	}
	for _, e := range workRowBadgeLegend {
		e.Where = "Badge"
		out = append(out, e)
	}
	return out
}

// workLegendOpen is available even when the self-hosted Features page is not.
func (a *App) workLegendOpen(s core.State, _ core.Command) core.StepResult {
	entries := a.workLegendEntries()
	items := make([]picker.Item, 0, len(entries))
	for _, e := range entries {
		items = append(items, picker.Item{ID: e.ID, Title: e.title(), Badges: []ui.Badge{{Text: e.Glyph, Tone: e.Tone}}})
	}
	pm := picker.New("Work legend", items)
	pm.Placeholder = "gutter columns left to right, then status icons and badges · / filters · q closes"
	m := a.newPickerModal(pm, modal.PickerOptions{ID: CmdWorkLegend, PageSize: len(items)})
	return core.Next(a.pushModal(s, m))
}

// workLegendIndicators makes the mark catalog discoverable in Indicators and
// in the related indicators for each outline. Glyphs, tones and meanings all
// come from the same rows that derive the marks.
func workLegendIndicators() []views.DomainOccurrence {
	marks := data.WorkMarkCatalog()
	rows := make([]views.DomainOccurrence, 0, len(marks))
	for _, mark := range marks {
		rows = append(rows, domOcc("ind.work.mark."+mark.Key, DomainIndicatorsKey,
			mark.Label, mark.Glyph, mark.Tone, mark.Meaning,
			"data/work_mark.go", 1, 1, "WorkMarkCatalog",
			[]string{SpaceWork, "outline", "project_pages"},
			[]string{data.KindTask, "project.tasks", "work.tasks"},
			[]string{"indicator", "work", "gutter", "legend"}))
	}
	return rows
}

func workLegendTokens() []views.FeaturesPropRow {
	marks := data.WorkMarkCatalog()
	rows := make([]views.FeaturesPropRow, 0, len(marks))
	for _, mark := range marks {
		rows = append(rows, propToken(mark.Tone, mark.Label+": "+mark.Meaning))
	}
	return rows
}
