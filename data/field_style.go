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
