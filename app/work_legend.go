package app

import (
	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/modal"
	"ofam.dev/ochazuke/widgets/picker"
)

const CmdWorkLegend = "work.legend"

// workLegendOpen is available even when the self-hosted Features page is not.
func (a *App) workLegendOpen(s core.State, _ core.Command) core.StepResult {
	marks := data.WorkMarkCatalog()
	items := make([]picker.Item, 0, len(marks))
	for _, mark := range marks {
		items = append(items, picker.Item{ID: mark.Key,
			Title:  mark.Label + " — " + mark.Meaning,
			Badges: []ui.Badge{{Text: mark.Glyph, Tone: mark.Tone}},
		})
	}
	pm := picker.New("Work mark legend", items)
	pm.Placeholder = "marks in priority order · / filters · q closes"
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
