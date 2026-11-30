package views

import (
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/table"
)

// A presenter names the theme token of a row or of a border as a fact; the
// helpers here carry that fact to where the renderer reads it. Which facts
// earn which token is data (the ui.paneStyleRules setting), and what a token
// looks like is the theme's.
const (
	// FactRowToken names the theme token a nav or table row is drawn in.
	FactRowToken = "rowToken"
	// FactBorderToken names the theme token a bordered node's frame is drawn in.
	FactBorderToken = "borderToken"
	// The ViewNode props of the same names are the ones Ochazuke's renderers
	// resolve through Theme.Tones.
	propRowToken    = "rowToken"
	propBorderToken = "borderToken"
)

func factToken(facts map[string]any, key string) string {
	s, _ := facts[key].(string)
	return s
}

// applyNodeRowToken styles a row node by its FactRowToken, if it has one.
func applyNodeRowToken(n *ui.ViewNode) {
	setNodeToken(n, propRowToken, factToken(n.Facts, FactRowToken))
}

// applyBorderToken styles a bordered node by its FactBorderToken, if it has one.
func applyBorderToken(n *ui.ViewNode) {
	setNodeToken(n, propBorderToken, factToken(n.Facts, FactBorderToken))
}

// setNodeToken names token in the node's prop, and as its Tone: the tone is
// what a renderer without semantic token props draws the row or frame in.
func setNodeToken(n *ui.ViewNode, prop, token string) {
	if token == "" {
		return
	}
	if n.Props == nil {
		n.Props = map[string]any{}
	}
	n.Props[prop] = token
	n.Tone = token
}

// ApplyRowToken styles a table row by its FactRowToken, if it has one: the
// row's RowToken carries the whole-row style, and its Tone stays the
// fallback a renderer without row tokens draws the row in.
func ApplyRowToken(row *table.Row) {
	if token := factToken(row.Facts, FactRowToken); token != "" {
		row.RowToken = token
		row.Tone = token
	}
}
