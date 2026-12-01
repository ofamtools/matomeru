package app

import (
	"slices"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// refArgID reads a noun-typed argument the way every caller may send it: a
// core.Ref (forms, pickers), a {kind, id} map (MCP JSON), "kind:id" text
// when kind is one of kinds, or plain text (CLI). It returns the record ID,
// or the text itself when the text is not a reference (a pane title, a queue
// name), so handlers that resolve by name keep working.
func refArgID(c core.Command, name string, kinds ...string) string {
	raw, ok := c.Args[name]
	if !ok || raw == nil {
		return ""
	}
	if ref, ok := data.AsRef(raw); ok {
		return ref.ID
	}
	text := strings.TrimSpace(data.Text(raw))
	if kind, id, ok := strings.Cut(text, ":"); ok && id != "" && slices.Contains(kinds, kind) {
		return strings.TrimSpace(id)
	}
	return text
}

// refArgName is refArgID for a param whose handler works by a record's
// name (a queue): a reference reads the record's title, text is the name.
func (a *App) refArgName(c core.Command, name, kind string) string {
	raw := c.Args[name]
	ref, isRef := data.AsRef(raw)
	if !isRef {
		if text := strings.TrimSpace(data.Text(raw)); strings.HasPrefix(text, kind+":") {
			ref, isRef = core.Ref{Kind: kind, ID: strings.TrimPrefix(text, kind+":")}, true
		}
	}
	if isRef && a.Store != nil {
		if rec, err := a.Store.Get(ref); err == nil && rec != nil {
			if title := strings.TrimSpace(rec.Text("title")); title != "" {
				return title
			}
		}
		return ref.ID
	}
	return refArgID(c, name, kind)
}
