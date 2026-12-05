package views

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/modal"
)

// Scope and node IDs of the unified Zero-Field Filter/Group/Sort overlay.
const (
	ScopeZeroField = "zero.field"
	ZeroFieldID    = "zero.field.stage"
	// ZeroFieldValuesID is the value search (input and suggestions) of a
	// field with more values than chips; ZeroFieldFooterID the rows under it.
	ZeroFieldValuesID = "zero.field.values"
	ZeroFieldFooterID = "zero.field.footer"
	ZeroFieldModalID  = "modal.zero.field"

	zeroFieldMaxWidth = 112
	zeroFieldChrome   = 4 // border and padding, left and right
	zeroFieldLabelW   = 8 // the row label column ("FIELDS  ")

	// ZeroFieldSearchRows is how many suggestions the value search draws
	// at once; the highlight scrolls through the rest.
	ZeroFieldSearchRows    = 8
	zeroFieldSearchMinRows = 2
)

// ZeroFieldChip is one hint-labeled, color-coded chip.
type ZeroFieldChip struct {
	Hint         string
	Label        string
	Active       bool
	HasClause    bool
	ActiveTone   string
	ActiveBg     string
	InactiveTone string
}

// ZeroFieldSettingPill is one active or implicit setting of the CURRENT
// strip (Filter, Group or Sort).
type ZeroFieldSettingPill struct {
	ModeLabel    string
	ValueLabel   string
	RemoveHint   string
	Implicit     bool
	ActiveTone   string
	InactiveTone string
}

// ZeroFieldExprPill is one token of the live filter expression strip.
type ZeroFieldExprPill struct {
	Kind       string // "clause" | "op" | "lparen" | "rparen"
	Label      string
	RemoveHint string
	Invert     bool
}

// ZeroFieldViewSpec is the pure input of ZeroFieldModalView. Every label
// is already human (references resolved by the caller); every hint is a
// row of the caller's action table.
type ZeroFieldViewSpec struct {
	Title           string
	Mode            string // "filter" | "group" | "sort"
	ModeTone        string
	PendingHint     string
	SelectedField   string
	ActiveSettings  []ZeroFieldSettingPill
	ExprPills       []ZeroFieldExprPill
	ModeChips       []ZeroFieldChip
	CombinatorChips []ZeroFieldChip
	TargetChips     []ZeroFieldChip // Sort mode: records or groups
	LevelChips      []ZeroFieldChip // Group mode: move the focused level
	FieldChips      []ZeroFieldChip
	ValueChips      []ZeroFieldChip
	PresetChips     []ZeroFieldChip
	ActionChips     []ZeroFieldChip
	MatchedCount    int
	TotalCount      int
	StatusHint      string
	ScreenWidth     int
	ScreenHeight    int
	// ValueSearch replaces the value chips of a field with more values than
	// chips: the caller's input and suggestion list, drawn under the field's
	// row with ValueSearchInfo (its count line) beside the field name.
	ValueSearch     *ui.ViewNode
	ValueSearchInfo string
	// Typing says the value search has the keys: no hint key runs, so every
	// hint but the action row's is drawn dim.
	Typing bool
}

// ZeroFieldOverlayWidth is the overlay's fixed width on a screen w wide.
func ZeroFieldOverlayWidth(w int) int {
	return max(min(w-4, zeroFieldMaxWidth), 24)
}

// ZeroFieldModalView renders the Zero-Field query as a centered overlay of
// fixed width whose height fits its content: the CURRENT strip, a rule,
// then Mode, Combine, Target, Field, Value, Preset and action chips, each
// row wrapped to the overlay's inner width.
func ZeroFieldModalView(spec ZeroFieldViewSpec) ui.ViewNode {
	overlayW := ZeroFieldOverlayWidth(spec.ScreenWidth)
	w := &zfChipWriter{width: overlayW - zeroFieldChrome, pending: spec.PendingHint, dim: spec.Typing}

	w.settings(spec.ActiveSettings)
	w.expr(spec.ExprPills)
	w.rule()
	w.row("MODE", spec.ModeChips)
	w.row("COMBINE", spec.CombinatorChips)
	w.row("TARGET", spec.TargetChips)
	w.row("LEVEL", spec.LevelChips)
	w.grid("FIELDS", spec.FieldChips)
	valueLabel := clipText(nonEmptyStr(spec.SelectedField, "VALUES"), zeroFieldLabelW-1)
	w.grid(valueLabel, spec.ValueChips)
	var head []ui.InlineRun
	if spec.ValueSearch != nil {
		w.text(fmt.Sprintf("%-*s", zeroFieldLabelW, valueLabel), "muted")
		w.text(spec.ValueSearchInfo, "info")
		head, w.runs, w.col = w.runs, nil, 0
	}
	w.row("PRESETS", spec.PresetChips)
	w.rule()
	w.dim = false
	w.row("", spec.ActionChips)
	if spec.StatusHint != "" {
		w.text(spec.StatusHint, "muted")
		w.nl()
	}

	stage := ui.ViewNode{
		ID:        ZeroFieldID,
		Kind:      ui.KindText,
		Scope:     ScopeZeroField,
		Focusable: true,
		Facts:     zeroFieldFacts(spec),
		Props:     map[string]any{"runs": w.trimmed()},
	}
	if spec.ValueSearch == nil {
		return zeroFieldOverlay(spec, stage, overlayW)
	}
	// The suggestion list gives up rows when the overlay would pass the
	// screen; the highlight still scrolls through every value.
	ov := zeroFieldOverlay(spec, zeroFieldSearchBody(spec, stage, head, ZeroFieldSearchRows), overlayW)
	if room := spec.ScreenHeight - 2; spec.ScreenHeight > 0 {
		solved := ui.Measure(ov, ui.Theme{}, "", max(spec.ScreenWidth, overlayW), spec.ScreenHeight+len(w.runs)+len(head))
		if r, ok := solved.Rects[ov.ID]; ok && r.H > room {
			rows := max(zeroFieldSearchMinRows, ZeroFieldSearchRows-(r.H-room))
			ov = zeroFieldOverlay(spec, zeroFieldSearchBody(spec, stage, head, rows), overlayW)
		}
	}
	return ov
}

func zeroFieldOverlay(spec ZeroFieldViewSpec, body ui.ViewNode, width int) ui.ViewNode {
	ov := modal.FitHeightOverlay(modal.Frame{
		ID:     strings.TrimPrefix(ZeroFieldModalID, "modal."),
		Scope:  ScopeZeroField,
		Title:  nonEmptyStr(spec.Title, "Query · Filter / Group / Sort"),
		Tone:   spec.ModeTone,
		Badges: zeroFieldBadges(spec),
		Facts:  zeroFieldFacts(spec),
	}, body, 0, 0)
	ov.Box.FixedW = width
	return ov
}

// zeroFieldSearchBody stacks the overlay around the value search: the rows
// down to the field's count line (head, the stage), the search drawing at
// most maxRows suggestions, and the rows under it (footer's runs).
func zeroFieldSearchBody(spec ZeroFieldViewSpec, footer ui.ViewNode, head []ui.InlineRun, maxRows int) ui.ViewNode {
	search := *spec.ValueSearch
	rows, _ := search.Props["items"].([]any)
	search.Box.FixedH = 1 + min(max(len(rows), 1), maxRows)
	stage := footer
	stage.Props = map[string]any{"runs": head}
	footer.ID, footer.Focusable = ZeroFieldFooterID, false
	return ui.ViewNode{ID: ZeroFieldID + ".body", Kind: ui.KindVStack, Children: []ui.ViewNode{stage, search, footer}}
}

func zeroFieldFacts(spec ZeroFieldViewSpec) map[string]any {
	return map[string]any{
		"valueSearch":   spec.ValueSearch != nil,
		"typing":        spec.Typing,
		"zeroField":     true,
		"queryMode":     spec.Mode,
		"pendingHint":   spec.PendingHint != "",
		"selectedField": spec.SelectedField,
		"matchedCount":  spec.MatchedCount,
	}
}

func zeroFieldBadges(spec ZeroFieldViewSpec) []ui.Badge {
	badges := []ui.Badge{
		{Text: strings.ToUpper(nonEmptyStr(spec.Mode, "filter")), Tone: "badge." + nonEmptyStr(spec.ModeTone, "accent")},
		{Text: fmt.Sprintf("%d/%d rows", spec.MatchedCount, spec.TotalCount), Tone: "info"},
	}
	if spec.PendingHint != "" {
		return append(badges, ui.Badge{Text: "CHORD " + spec.PendingHint + "_", Tone: "badge.warning"})
	}
	return badges
}

// zfChipWriter lays chips out as inline runs, wrapping each row at width.
type zfChipWriter struct {
	runs    []ui.InlineRun
	width   int
	col     int
	pending string
	dim     bool // every hint is drawn dim: the keys are typed text now
	hintW   int  // width every hint cap pads to; 0 pads nothing
}

func (w *zfChipWriter) text(s, tone string) {
	if s != "" {
		w.runs = append(w.runs, ui.InlineRun{Kind: "text", Text: s, Tone: tone})
		w.col += utf8.RuneCountInString(s)
	}
}

func (w *zfChipWriter) nl() {
	w.runs = append(w.runs, ui.InlineRun{Kind: "text", Text: "\n"})
	w.col = 0
}

// trimmed drops the final newline so the overlay's height is its content.
func (w *zfChipWriter) trimmed() []ui.InlineRun {
	runs := w.runs
	if n := len(runs); n > 0 && runs[n-1].Text == "\n" {
		runs = runs[:n-1]
	}
	return runs
}

// rule is a divider across the overlay's whole inner width.
func (w *zfChipWriter) rule() {
	w.text(strings.Repeat("─", w.width), "border")
	w.nl()
}

func (w *zfChipWriter) badge(label, tone, bg string) {
	if label != "" {
		w.runs = append(w.runs, ui.InlineRun{Kind: "badge", Label: label, Tone: tone, Bg: bg})
		w.col += utf8.RuneCountInString(label)
	}
}

// fit starts a new, indented line when the next item (n wide) would pass
// the width.
func (w *zfChipWriter) fit(n int) {
	if w.col > zeroFieldLabelW && w.col+n > w.width {
		w.nl()
		w.text(strings.Repeat(" ", zeroFieldLabelW), "")
	}
}

// hintCap draws a hint key; it reports whether the chip is dimmed because
// a pending chord rules it out.
func (w *zfChipWriter) hintCap(hint string) bool {
	if hint == "" {
		return false
	}
	hint = fmt.Sprintf("%-*s", w.hintW, hint)
	if w.dim {
		w.badge(" "+hint+" ", "dim", "surface")
		return true
	}
	if w.pending == "" {
		w.badge(" "+hint+" ", "match", "selected")
		return false
	}
	if rem, ok := strings.CutPrefix(hint, w.pending); ok {
		w.badge(" "+w.pending, "dim", "surface")
		w.badge(rem+" ", "badge.warning", "")
		return false
	}
	w.badge(" "+hint+" ", "dim", "surface")
	return true
}

func chipWidth(c ZeroFieldChip) int {
	n := utf8.RuneCountInString(c.Label) + 2
	if c.Hint != "" {
		n += utf8.RuneCountInString(c.Hint) + 2
	}
	if c.HasClause {
		n += 2
	}
	return n
}

func (w *zfChipWriter) chip(c ZeroFieldChip) {
	dimmed := w.hintCap(c.Hint)
	label := " " + c.Label + " "
	if c.HasClause && !c.Active {
		label = " " + c.Label + " ● "
	}
	switch {
	case dimmed:
		w.badge(label, "dim", "badge")
	case c.Active:
		w.badge(label, nonEmptyStr(c.ActiveTone, "badge.accent"), c.ActiveBg)
	default:
		tone := nonEmptyStr(c.InactiveTone, "badge")
		bg := "badge"
		if tone == "badge" {
			bg = ""
		}
		w.badge(label, tone, bg)
	}
}

// row draws a labeled, wrapped row of chips; an empty row draws nothing.
func (w *zfChipWriter) row(label string, chips []ZeroFieldChip) {
	if len(chips) == 0 {
		return
	}
	w.text(fmt.Sprintf("%-*s", zeroFieldLabelW, label), "muted")
	for i, c := range chips {
		if i > 0 {
			w.fit(chipWidth(c) + 2)
			if w.col > zeroFieldLabelW {
				w.text("  ", "")
			}
		}
		w.chip(c)
	}
	w.nl()
}

// grid draws a long, data-driven list of chips (fields, values) in aligned
// columns: every cell is as wide as the widest chip and every hint cap as
// wide as the longest hint, so the hint caps start at the same screen
// columns row after row and the labels beside them line up too.
func (w *zfChipWriter) grid(label string, chips []ZeroFieldChip) {
	if len(chips) == 0 {
		return
	}
	body, hintW := 0, 0
	for _, c := range chips {
		n := utf8.RuneCountInString(c.Label) + 2
		if c.HasClause {
			n += 2
		}
		body = max(body, n)
		hintW = max(hintW, utf8.RuneCountInString(c.Hint))
	}
	cell := body
	if hintW > 0 {
		cell += hintW + 2
	}
	w.hintW = hintW
	defer func() { w.hintW = 0 }()
	cols := max((w.width-zeroFieldLabelW+2)/(cell+2), 1)
	w.text(fmt.Sprintf("%-*s", zeroFieldLabelW, label), "muted")
	for i, c := range chips {
		if i > 0 && i%cols == 0 {
			w.nl()
			w.text(strings.Repeat(" ", zeroFieldLabelW), "")
		}
		start := w.col
		w.chip(c)
		w.text(strings.Repeat(" ", max(start+cell-w.col, 0)), "")
		if (i+1)%cols != 0 {
			w.text("  ", "")
		}
	}
	w.nl()
}

func (w *zfChipWriter) settings(pills []ZeroFieldSettingPill) {
	w.text(fmt.Sprintf("%-*s", zeroFieldLabelW, "CURRENT"), "muted")
	for i, p := range pills {
		if i > 0 {
			w.fit(utf8.RuneCountInString(p.ModeLabel+p.ValueLabel+p.RemoveHint) + 8)
			if w.col > zeroFieldLabelW {
				w.text("  ", "")
			}
		}
		w.settingPill(p)
	}
	w.nl()
}

func (w *zfChipWriter) settingPill(p ZeroFieldSettingPill) {
	if w.hintCap(p.RemoveHint) {
		w.badge(" "+p.ModeLabel+" ", "dim", "badge")
		w.badge(" "+p.ValueLabel+" ", "dim", "surface")
		return
	}
	if p.Implicit {
		w.badge(" "+p.ModeLabel+" ", p.InactiveTone, "badge")
		w.badge(" "+p.ValueLabel+" ", "muted", "surface")
		return
	}
	w.badge(" "+p.ModeLabel+" ", p.ActiveTone, "")
	w.badge(" "+p.ValueLabel+" ", p.InactiveTone, "badge")
}

func (w *zfChipWriter) expr(pills []ZeroFieldExprPill) {
	if len(pills) == 0 {
		return
	}
	w.text(fmt.Sprintf("%-*s", zeroFieldLabelW, "EXPR"), "muted")
	for i, ep := range pills {
		if i > 0 {
			w.fit(utf8.RuneCountInString(ep.Label+ep.RemoveHint) + 7)
			if w.col > zeroFieldLabelW {
				w.text(" ", "")
			}
		}
		w.exprPill(ep)
	}
	w.nl()
}

// zfTokenTones are the tones of the expression's structural tokens; a
// clause (not listed) is a removable pill.
var zfTokenTones = map[string]string{"op": "muted", "lparen": "info", "rparen": "info"}

func (w *zfChipWriter) exprPill(ep ZeroFieldExprPill) {
	if tone, structural := zfTokenTones[ep.Kind]; structural {
		w.badge(" "+ep.Label+" ", tone, "surface")
		return
	}
	if w.hintCap(ep.RemoveHint) {
		w.badge(" "+ep.Label+" ", "dim", "badge")
		return
	}
	tone := "info"
	if ep.Invert {
		tone = "error"
	}
	w.badge(" "+ep.Label+" ", tone, "badge")
}

func nonEmptyStr(s, fallback string) string {
	if strings.TrimSpace(s) != "" {
		return s
	}
	return fallback
}

func clipText(s string, maxLen int) string {
	rs := []rune(s)
	if len(rs) <= maxLen {
		return s
	}
	return string(rs[:maxLen])
}
