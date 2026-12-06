package serving

import "ofam.dev/matomeru/subsystems/values"

// projectValue converts sealed subsystem aggregates to their public wire
// properties and keeps ordinary JSON-compatible values as they are.
func projectValue(value any) any {
	switch v := value.(type) {
	case values.Record:
		return projectRecord(v)
	case values.RecordSet:
		return projectRecordSet(v)
	case values.PagedSet:
		return projectPagedSet(v)
	case values.Screen:
		return projectScreen(v)
	case values.Instance:
		return projectInstance(v)
	case []values.Record:
		return projectRecords(v)
	case []values.Instance:
		return projectInstances(v)
	default:
		return value
	}
}

func projectRecord(record values.Record) values.Map {
	return values.Map{"ref": record.Ref(), "kind": record.Kind(), "title": record.Title(), "fields": record.Raw()}
}

func projectInstance(instance values.Instance) values.Map {
	if record, ok := instance.(values.Record); ok {
		return projectRecord(record)
	}
	return values.Map{"ref": instance.Ref(), "kind": instance.NounKind(), "title": instance.Title()}
}

func projectRecords(records []values.Record) []values.Map {
	items := make([]values.Map, 0, len(records))
	for _, record := range records {
		items = append(items, projectRecord(record))
	}
	return items
}

func projectInstances(instances []values.Instance) []values.Map {
	items := make([]values.Map, 0, len(instances))
	for _, instance := range instances {
		items = append(items, projectInstance(instance))
	}
	return items
}

func projectRecordSet(set values.RecordSet) values.Map {
	return values.Map{"items": projectRecords(set.Items()), "page": set.PageNumber(),
		"size": set.PageSize(), "total": set.TotalItems(), "pages": set.TotalPages()}
}

func projectPagedSet(set values.PagedSet) values.Map {
	return values.Map{"kind": set.Kind(), "items": projectInstances(set.Items()), "page": set.PageNumber(),
		"size": set.PageSize(), "total": set.TotalItems(), "pages": set.TotalPages()}
}

func projectScreen(screen values.Screen) values.Map {
	return values.Map{"route": screen.ActiveRoute(), "storeRev": screen.StoreRev(),
		"focusID": screen.Top().Page().FocusID(), "notifications": screen.Notifications()}
}
