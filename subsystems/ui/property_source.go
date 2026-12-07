package ui

import (
	"fmt"

	"ofam.dev/matomeru/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

var propertyItemMetadata = map[string]func() map[string]values.Map{
	"ochazuke.focusPresets": focusPresetMetadata,
}

func focusPresetMetadata() map[string]values.Map {
	presets := ochazukeui.FocusColorPresets()
	rows := make(map[string]values.Map, len(presets))
	for _, preset := range presets {
		rows[preset.Name] = values.Map{"label": preset.Label, "description": preset.Description}
	}
	return rows
}

func (a *PageAssembler) propertySource(rc values.RegionConfig, title string) (values.Nav, error) {
	src := rc.Source
	if src.Record == "" {
		return a.emptySource(rc, title)
	}
	ref, ok := values.ParseRef(src.Record)
	if !ok {
		return values.Nav{}, fmt.Errorf("ui: region %q: invalid property source record %q", rc.ID, src.Record)
	}
	rec, err := a.reader.Load(ref)
	if err != nil {
		return values.Nav{}, err
	}
	var metadata map[string]values.Map
	if src.Metadata != "" {
		read, ok := propertyItemMetadata[src.Metadata]
		if !ok {
			return values.Nav{}, fmt.Errorf("ui: region %q: unknown property metadata %q", rc.ID, src.Metadata)
		}
		metadata = read()
	}
	items, err := src.PropertyRows(rec, a.route, a.reader, metadata)
	nav := values.NewNav(title, src.Refine(values.NewRecordSet(items, a.reader)))
	for i, item := range nav.Items().Items() {
		if selected, _ := item.Field("selected").Value.(bool); selected && i > 0 {
			nav, _ = nav.ApplyMotion(values.Motion{Direction: values.DirDown, Unit: values.UnitItem, Count: i})
			break
		}
	}
	return nav, err
}
