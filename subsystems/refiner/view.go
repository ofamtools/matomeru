package refiner

import "ofam.dev/matomeru/subsystems/values"

// RefinementView is a pure projection of a set that includes both active
// records and archived records when the caller fetched them.
type RefinementView struct {
	set values.RecordSet
}

// NewView returns a view that shows current records by default.
func NewView(set values.RecordSet) RefinementView { return RefinementView{set: set} }

// HideOriginals returns the default projection, excluding archived and superseded records.
func (v RefinementView) HideOriginals() values.RecordSet {
	return v.set.Filter(values.FilterSpec{Mode: values.MatchRegex, Field: archiveStatus, Query: "^active$|^$"}).
		Filter(values.FilterSpec{Mode: values.MatchRegex, Field: supersededBy, Query: `^(?:\[\])?$`})
}

// ShowOriginals returns every input record, including archived originals.
func (v RefinementView) ShowOriginals() values.RecordSet { return v.set }

// OnlyOriginals returns originals with a recorded replacement.
func (v RefinementView) OnlyOriginals() values.RecordSet {
	return v.set.Filter(values.FilterSpec{Mode: values.MatchRegex, Field: supersededBy, Query: `[^\[\]]`})
}

// Visible returns the default projection of a set.
func Visible(set values.RecordSet) values.RecordSet { return NewView(set).HideOriginals() }

// WithOriginals explicitly includes originals in the projection.
func WithOriginals(set values.RecordSet) values.RecordSet { return NewView(set).ShowOriginals() }

// OnlyOriginals returns just the superseded originals in a set.
func OnlyOriginals(set values.RecordSet) values.RecordSet { return NewView(set).OnlyOriginals() }

func currentRecord(record values.Record) bool {
	status := record.Field(archiveStatus).DisplayText()
	replacement := record.Field(supersededBy).DisplayText()
	return (status == active || status == "") && (replacement == "" || replacement == "[]")
}
