package values

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
)

// IsCollectionFollower identifies a region whose own collection derives from
// a sibling's selected record.
func (r Region) IsCollectionFollower() bool {
	return r.Follows() != "" && (r.source.From == SourceRelated || r.source.From == SourceProperty)
}

// SyncCollections updates declared collection followers before projection.
func (p Page) SyncCollections() (Page, error) {
	if p.reader == nil {
		return p, nil
	}
	rev := p.reader.Rev()
	for _, follower := range p.regions {
		if !follower.IsCollectionFollower() {
			continue
		}
		source, _ := p.RegionByID(follower.Follows())
		selected, _ := source.Selected()
		if follower.followRef == selected.Ref() && follower.followRev == rev {
			continue
		}
		next, err := follower.followCollection(selected, p.route, p.reader, rev)
		if err != nil {
			return p, err
		}
		p = p.UpdateRegion(follower.ID(), func(Region) Region { return next })
	}
	return p, nil
}

// SyncCollections keeps the mounted page's dependent collections in step.
func (s Screen) SyncCollections() (Screen, error) {
	top := s.Top().Page()
	if !slices.ContainsFunc(top.regions, Region.IsCollectionFollower) {
		return s, nil
	}
	page, err := top.SyncCollections()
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
	if r.followRef == ref {
		nav = r.nav.refresh(nav)
	}
	r.nav, r.followRef, r.followRev = nav, ref, rev
	return r, nil
}

func (r Region) collectionFor(record Record, route Route, reader GraphReader) (Nav, error) {
	if record.Ref().IsZero() {
		return NewNav(r.title, NewRecordSet(nil, reader)), nil
	}
	if r.source.From == SourceProperty {
		rows, err := r.source.PropertyRows(record, route, reader, nil)
		return NewNav(r.title, NewRecordSet(rows, reader)), err
	}
	return r.relatedCollection(record, reader), nil
}

func (r Region) relatedCollection(record Record, reader GraphReader) Nav {
	scope := NewRecordSet(r.source.scopeRecords(record, reader), reader)
	if len(r.source.Groups) == 0 {
		return NewNav(r.title, r.source.Refine(scope.Related(r.source.Kind)))
	}
	groups := make([]Group, 0, len(r.source.Groups))
	for _, group := range r.source.Groups {
		rows := r.source.Refine(scope.Related(group.Related...))
		if !rows.Empty() {
			groups = append(groups, NewGroup(group.Label, rows))
		}
	}
	return NewGroupedNav(r.title, groups...)
}

func (s SourceConfig) scopeRecords(record Record, reader GraphReader) []Record {
	records := []Record{record}
	seen := map[Ref]bool{record.Ref(): true}
	for i := 0; i < len(records); i++ {
		for _, name := range s.ScopeFields {
			ref, ok := records[i].Field(name).AsRef()
			if !ok || seen[ref] {
				continue
			}
			related, err := reader.Load(ref)
			if err != nil {
				continue
			}
			seen[ref] = true
			records = append(records, related)
		}
	}
	return records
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
