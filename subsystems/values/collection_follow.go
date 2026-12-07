package values

import (
	"encoding/json"
	"fmt"
	"maps"
)

// IsCollectionFollower identifies a region whose own collection derives from
// a sibling's selected record.
func (r Region) IsCollectionFollower() bool {
	return (r.source.From == SourceRelated && r.source.ScopeFrom != "") ||
		(r.Follows() != "" && (r.source.From == SourceRelated || r.source.From == SourceProperty))
}

// ScopeForRegion returns the record scope supplied to a region by its source.
func (p Page) ScopeForRegion(region Region) Ref {
	source, _ := p.RegionByID(region.source.ScopeFrom)
	return source.ScopeRef()
}

// SyncCollections updates declared collection followers before projection.
func (p Page) SyncCollections() (Page, error) {
	if p.reader == nil {
		return p, nil
	}
	p, err := p.seedInnerTabs()
	if err != nil {
		return p, err
	}
	rev := p.reader.Rev()
	for _, follower := range p.regions {
		if !follower.IsCollectionFollower() {
			continue
		}
		p, err = p.syncCollectionFollower(follower, rev)
		if err != nil {
			return p, err
		}
	}
	return p.syncInnerCollections()
}

func (p Page) syncCollectionFollower(follower Region, rev int64) (Page, error) {
	sourceID := follower.Follows()
	if follower.source.ScopeFrom != "" {
		sourceID = follower.source.ScopeFrom
	}
	source, _ := p.RegionByID(sourceID)
	selected, _ := source.Selected()
	ref := selected.Ref()
	if follower.source.ScopeFrom != "" {
		ref = source.ScopeRef()
	}
	if follower.followRef == ref && follower.followRev == rev {
		return p, nil
	}
	if ref.IsZero() {
		selected = Record{}
	} else if ref != selected.Ref() {
		var err error
		selected, err = p.reader.Load(ref)
		if err != nil {
			return p, err
		}
	}
	next, err := follower.followCollection(selected, p.route, p.reader, rev)
	if err != nil {
		return p, err
	}
	return p.UpdateRegion(follower.ID(), func(Region) Region { return next }), nil
}

// SyncCollections keeps the mounted page's dependent collections in step.
func (s Screen) SyncCollections() (Screen, error) {
	page, err := s.Top().Page().SyncCollections()
	if err != nil {
		return s, err
	}
	return s.withTop(page), nil
}

func (r Region) followCollection(record Record, route Route, reader GraphReader, rev int64) (Region, error) {
	ref := record.Ref()
	nav, err := r.collectionFor(record, route, reader)
	if err != nil {
		return r, fmt.Errorf("region %s: %w", r.ID(), err)
	}
	if r.followRef == ref || r.source.ScopeFrom != "" {
		nav = r.nav.refresh(nav)
	}
	if r.source.ScopeFrom != "" && r.followRef != ref {
		nav = nav.restoreSelection(ref)
	}
	r.nav, r.followRef, r.followRev = nav, ref, rev
	return r, nil
}

func (r Region) collectionFor(record Record, route Route, reader GraphReader) (Nav, error) {
	if r.source.From == SourceProperty {
		if record.Ref().IsZero() {
			return NewNav(r.title, NewRecordSet(nil, reader)), nil
		}
		rows, err := r.source.PropertyRows(record, route, reader, nil)
		return NewNav(r.title, NewRecordSet(rows, reader)), err
	}
	return r.source.RelatedNav(r.title, record, route, reader)
}

// PropertyRows projects the items of a record property as collection rows.
// Optional metadata fills missing fields for items with matching IDs.
func (s SourceConfig) PropertyRows(record Record, route Route, reader GraphReader, metadata map[string]Map) ([]Record, error) {
	rows, err := propertyItems(record, s.Property)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 && s.Fallback != "" && route.Ref != nil {
		fallback, err := reader.Load(*route.Ref)
		if err != nil {
			return nil, err
		}
		rows, err = propertyItems(fallback, s.Fallback)
		if err != nil {
			return nil, err
		}
	}
	out := make([]Record, 0, len(rows))
	for i, item := range rows {
		id := Args(item).String("id", "")
		raw := Map{}
		maps.Copy(raw, metadata[id])
		maps.Copy(raw, item)
		raw["parentRecord"] = record.Ref()
		if s.Selection != "" {
			raw["selected"] = id != "" && id == record.Field(s.Selection).DisplayText()
		}
		if Args(raw).String("title", "") == "" {
			raw["title"] = Args(raw).String("label", "")
		}
		ref := Ref{Kind: s.Kind, ID: fmt.Sprintf("%s/%s/%d", record.Ref().ID, s.Property, i+1)}
		out = append(out, NewRecord(ref, Schema{}, raw, reader, nil))
	}
	return out, nil
}

func propertyItems(record Record, field string) ([]Map, error) {
	if field == "" {
		return nil, nil
	}
	value := record.Field(field).Value
	if value == nil || value == "" {
		return nil, nil
	}
	payload, ok := value.(string)
	if !ok {
		encoded, err := json.Marshal(value)
		if err != nil {
			return nil, err
		}
		payload = string(encoded)
	}
	var items []Map
	if err := json.Unmarshal([]byte(payload), &items); err == nil {
		return items, nil
	}
	var names []string
	if err := json.Unmarshal([]byte(payload), &names); err != nil {
		return nil, err
	}
	items = make([]Map, 0, len(names))
	for _, name := range names {
		items = append(items, Map{"id": name, "value": name})
	}
	return items, nil
}
