package data

// FieldStyle is a field's presentation data, declared in the noun file
// ("style": {"display": "badge", "on": "done", "off": "todo"}). Display
// "badge" draws a bool field, or an enum field moved between On and Off, as
// a two-state badge that space or enter toggles; OnLabel and OffLabel
// replace the badge's text.
type FieldStyle struct {
	Display  string `json:"display,omitempty"`
	On       string `json:"on,omitempty"`
	Off      string `json:"off,omitempty"`
	OnLabel  string `json:"onLabel,omitempty"`
	OffLabel string `json:"offLabel,omitempty"`
}

// FieldDisplayBadge is the FieldStyle.Display of a two-state badge.
const FieldDisplayBadge = "badge"

// TwoStateColumn is a record column with two values, drawn as a badge on
// the record page and toggled in place.
type TwoStateColumn struct {
	Field, Off, On string
}

// TwoStateColumns are the record columns every record has that hold one of
// two values: star and archive (store columns), pin and mark (workspace
// relations, WorkspaceStatuses).
var TwoStateColumns = []TwoStateColumn{
	{Field: ColStarStatus, Off: StarUnstarred, On: StarStarred},
	{Field: ColArchiveStatus, Off: ArchiveActive, On: ArchiveArchived},
	{Field: ColPinStatus, Off: PinUnpinned, On: PinPinned},
	{Field: ColMarkStatus, Off: MarkUnmarked, On: MarkMarked},
}

// TwoStateColumnNamed returns the two-state column called name.
func TwoStateColumnNamed(name string) (TwoStateColumn, bool) {
	for _, c := range TwoStateColumns {
		if c.Field == name {
			return c, true
		}
	}
	return TwoStateColumn{}, false
}
