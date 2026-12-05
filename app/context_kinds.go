package app

import (
	"strings"

	"ofam.dev/matomeru/contextitems"
	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// How an item of each context kind opens is data: the kind rows of the
// extraction rules (contextitems kinds.go: rules.json "kinds", laid under
// the user's context_rules.json). open.target, the context picker (g c) and
// the Portal's context rows read the row of the item's kind; nothing here
// names a kind.

// contextKindBody is the reader body of a value whose kind's row shows the
// value itself: a code block in the item's language (show code) or in plain
// text (show text). ok is false for a kind that opens its target.
func contextKindBody(show, value, language string) (string, bool) {
	if lang, ok := contextShowLanguage(show, language); ok {
		return data.FormatCodeMarkdownBlock(value, lang), true
	}
	return "", false
}

// contextShowLanguage is the language a kind row's show draws the value in
// the reader with, false for a row that opens the item's target.
func contextShowLanguage(show, language string) (string, bool) {
	switch show {
	case contextitems.ShowCode:
		return language, true
	case contextitems.ShowText:
		return "text", true
	}
	return "", false
}

// contextInline is the language the value of an item of kind shows in the
// reader with, false when the kind's row opens its target instead.
func (a *App) contextInline(kind, language string) (string, bool) {
	return contextShowLanguage(a.contextRules().KindSpec(kind).Show, language)
}

// contextKindVerb is the verb (and its args) the kind's row opens a stored
// context item with, "" when the row opens its target with a handler.
func (a *App) contextKindVerb(kind, value, path, line string, ref core.Ref) (string, map[string]any) {
	spec := a.contextRules().KindSpec(kind)
	if spec.Open == nil || spec.Open.Command == "" {
		return "", nil
	}
	return spec.Open.Command, spec.Open.ExpandArgs(map[string]string{
		"value": strings.TrimSpace(value), "path": path, "line": line, "ref": data.RefText(ref),
	})
}
