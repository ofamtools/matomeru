package app

import (
	"fmt"
	"hash/fnv"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/layout"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/hints"
)

// focusHintFrame captures one level in the outside-in focus hints stack.
// At Level 1 (panelID == ""), targets represent space tabs and top-level
// panels; picking a multi-child panel pushes a Level 2 frame whose targets are
// solely that panel's focusable children.
type focusHintFrame struct {
	session         *hints.Session
	panelID         string
	panelTitle      string
	childrenByPanel map[string][]hints.Target
	tabSpaceByID    map[string]string
}

func (a *App) focusHintsActive() bool {
	return a != nil && a.panes != nil && a.panes.hints != nil &&
		a.panes.hints.focusJump && a.panes.hints.session != nil && a.panes.hints.session.Active()
}

func (a *App) focusHintsStyle() string {
	if a == nil || a.cfg == nil || a.cfg.Settings == nil {
		return FocusHintsInline
	}
	switch v := a.cfg.Settings.String(SetFocusHintsStyle, FocusHintsInline); v {
	case FocusHintsInline, FocusHintsOverlay, FocusHintsBoth:
		return v
	default:
		return FocusHintsInline
	}
}

func (a *App) focusHintsDrilldown() bool {
	if a == nil || a.cfg == nil || a.cfg.Settings == nil {
		return false
	}
	return a.cfg.Settings.Bool(SetFocusHintsDrilldown, false)
}

// focusHintsScope is hints.focusScope; the older hints.focusDrilldown=true
// still selects the two-step layout scope.
func (a *App) focusHintsScope() string {
	if a.focusHintsDrilldown() {
		return FocusHintsScopeLayout
	}
	if a == nil || a.cfg == nil || a.cfg.Settings == nil {
		return FocusHintsScopeAll
	}
	switch v := a.cfg.Settings.String(SetFocusHintsScope, FocusHintsScopeAll); v {
	case FocusHintsScopeLayout, FocusHintsScopeStops:
		return v
	}
	return FocusHintsScopeAll
}

func isTitledContainer(n *ui.ViewNode) bool {
	if n == nil || strings.TrimSpace(n.Title) == "" {
		return false
	}
	return n.Kind == ui.KindPanel || n.Kind == ui.KindCard || n.Kind == ui.KindOverlay || n.Border
}

func isLeadingHintGlyph(r rune) bool {
	switch r {
	case '◆', '●', '▣', '≡', '?', '★', '▪', '◈', '▸', '▾', '•', '·', '⌖':
		return true
	}
	return false
}

// cleanFocusHintText strips leading TOC/status marker and icon glyphs plus
// surrounding whitespace from a KindText row so its display name matches the
// rendered item title (e.g. "◆ ▣ Screen" -> "Screen").
func cleanFocusHintText(s string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	trimmed := strings.TrimSpace(first)
	if trimmed == "" {
		return ""
	}
	cur := trimmed
	for cur != "" {
		r, sz := utf8.DecodeRuneInString(cur)
		if unicode.IsSpace(r) || isLeadingHintGlyph(r) {
			cur = cur[sz:]
			continue
		}
		break
	}
	cur = strings.TrimSpace(cur)
	if cur == "" {
		return trimmed
	}
	return cur
}

func nodeOwnFocusLabel(n *ui.ViewNode) string {
	if n == nil {
		return ""
	}
	if t := strings.TrimSpace(n.Title); t != "" {
		// A card title may lead with the flag gutter (a TOC card).
		return cleanFocusHintText(t)
	}
	if n.Kind == ui.KindText && n.Props != nil {
		if raw, ok := n.Props["text"].(string); ok && strings.TrimSpace(raw) != "" {
			return cleanFocusHintText(raw)
		}
		if raw, ok := n.Props["focusedText"].(string); ok && strings.TrimSpace(raw) != "" {
			return cleanFocusHintText(raw)
		}
	}
	return ""
}

func findTargetPath(root *ui.ViewNode, id string) []*ui.ViewNode {
	if root == nil || id == "" {
		return nil
	}
	var path []*ui.ViewNode
	var walk func(n *ui.ViewNode) bool
	walk = func(n *ui.ViewNode) bool {
		if n.Kind == ui.KindOverlay && n.ID == "focus.hints.overlay" {
			return false
		}
		path = append(path, n)
		if n.ID == id {
			return true
		}
		for i := range n.Children {
			if walk(&n.Children[i]) {
				return true
			}
		}
		path = path[:len(path)-1]
		return false
	}
	if walk(root) {
		return path
	}
	return nil
}

func nearestTitledAncestor(path []*ui.ViewNode) *ui.ViewNode {
	for i := len(path) - 2; i >= 0; i-- {
		if isTitledContainer(path[i]) {
			return path[i]
		}
	}
	return nil
}

func isLayoutContainerKind(kind string) bool {
	switch kind {
	case ui.KindScroll, ui.KindVStack, ui.KindHStack, ui.KindSplit, ui.KindPanel:
		return true
	}
	return false
}

func hasFocusableDescendant(n *ui.ViewNode, focusSet map[string]bool) bool {
	if n == nil {
		return false
	}
	for i := range n.Children {
		ch := &n.Children[i]
		if ch.Kind == ui.KindOverlay {
			continue
		}
		if focusSet[ch.ID] || hasFocusableDescendant(ch, focusSet) {
			return true
		}
	}
	return false
}

func isRedundantFocusContainer(node *ui.ViewNode, focusSet map[string]bool) bool {
	return node != nil && isLayoutContainerKind(node.Kind) && hasFocusableDescendant(node, focusSet)
}

func assignFocusTargetName(t *hints.Target, node, anc *ui.ViewNode) {
	own := nodeOwnFocusLabel(node)
	parentTitle := ""
	if anc != nil {
		parentTitle = strings.TrimSpace(anc.Title)
	}
	switch {
	case own == "" && parentTitle != "":
		t.Place, t.Value = "", parentTitle
	case own != "" && parentTitle != "":
		if strings.EqualFold(own, parentTitle) {
			t.Place, t.Value = "", own
		} else {
			t.Place, t.Value = parentTitle, own
		}
	case own != "":
		t.Place, t.Value = "", own
	default:
		t.Place, t.Value = "", t.ID
	}
}

// focusTargetsAll is every focusable thing on screen, from ochazuke's one
// walk over the view tree and its drawn items (hints.TargetsFromView):
// titled panels, focus stops, and the rows and fields drawn inside them.
// Names get the same glyph cleaning as the stops-only set.
func focusTargetsAll(tree ui.ViewNode, solved layout.Solved, focusID string) []hints.Target {
	out := hints.TargetsFromView(tree, solved, focusID)
	for i := range out {
		t := &out[i]
		switch t.Kind {
		case hints.KindFocus:
			if own := nodeOwnFocusLabel(tree.Find(t.ID)); own != "" {
				t.Value = own
			}
		case hints.KindItem:
			if v := cleanFocusHintText(t.Value); v != "" {
				t.Value = v
			}
		}
		if strings.EqualFold(strings.TrimSpace(t.Value), t.Place) {
			t.Place = ""
		}
	}
	return out
}

// focusHintTargets is the target set hints.focusScope asks for: the stops
// scope keeps the focus-stops-only set (no panels, no rows).
func (a *App) focusHintTargets(tree ui.ViewNode, solved layout.Solved, focusID string) []hints.Target {
	if a.focusHintsScope() == FocusHintsScopeStops {
		return focusTargetsFromView(tree, solved)
	}
	return focusTargetsAll(tree, solved, focusID)
}

// focusTargetsFromView enriches hints.TargetsFromFocusOrder(solved) with real
// rendered names derived generically from tree (panel titles, card titles, and
// cleaned KindText rows) rather than raw internal node IDs. Redundant focusable
// layout containers that already have focusable descendants are skipped so hints
// land directly on interactive content components.
func focusTargetsFromView(tree ui.ViewNode, solved layout.Solved) []hints.Target {
	raw := hints.TargetsFromFocusOrder(solved)
	if len(raw) == 0 {
		return nil
	}
	focusSet := make(map[string]bool, len(raw))
	for _, t := range raw {
		focusSet[t.ID] = true
	}
	out := make([]hints.Target, 0, len(raw))
	for _, t := range raw {
		path := findTargetPath(&tree, t.ID)
		if len(path) == 0 {
			t.Kind, t.Value = "", t.ID
			out = append(out, t)
			continue
		}
		node := path[len(path)-1]
		if isRedundantFocusContainer(node, focusSet) {
			continue
		}
		assignFocusTargetName(&t, node, nearestTitledAncestor(path))
		out = append(out, t)
	}
	return out
}

func collectFocusHintTabs(root *ui.ViewNode, solved layout.Solved, tabSpaceByID map[string]string) []hints.Target {
	var out []hints.Target
	var walk func(n *ui.ViewNode)
	walk = func(n *ui.ViewNode) {
		if n.Kind == ui.KindOverlay {
			return
		}
		if n.Kind == ui.KindTabs {
			for i := range n.Children {
				tab := &n.Children[i]
				title := strings.TrimSpace(tab.Title)
				if tab.ID == "" || tab.Scope == "" || title == "" {
					continue
				}
				out = append(out, hints.Target{
					ID:    tab.ID,
					Rect:  solved.Rects[tab.ID],
					Value: title,
				})
				tabSpaceByID[tab.ID] = tab.Scope
			}
			return
		}
		for i := range n.Children {
			walk(&n.Children[i])
		}
	}
	walk(root)
	return out
}

// buildFocusHintFlatFrame builds a single-step focus-hints frame covering space
// tabs (when no modal is open) and every target in targets.
func buildFocusHintFlatFrame(tree ui.ViewNode, solved layout.Solved, includeTabs bool, targets []hints.Target) focusHintFrame {
	frame := focusHintFrame{
		tabSpaceByID: map[string]string{},
	}
	var all []hints.Target
	if includeTabs {
		all = append(all, collectFocusHintTabs(&tree, solved, frame.tabSpaceByID)...)
	}
	all = append(all, targets...)
	for i := range all {
		all[i].Label = ""
	}
	frame.session = hints.NewSession(all)
	return frame
}

// buildFocusHintRootFrame builds Level 1 of outside-in focus hints (the
// layout scope): space tabs (when no modal is open), each outermost titled
// container, and the targets outside every container. Picking a container
// opens Level 2 with every target inside it at once: nested panels, focus
// stops, rows and fields (hints.Target.Container).
func buildFocusHintRootFrame(tree ui.ViewNode, solved layout.Solved, includeTabs bool, targets []hints.Target) focusHintFrame {
	frame := focusHintFrame{
		childrenByPanel: map[string][]hints.Target{},
		tabSpaceByID:    map[string]string{},
	}
	var level1 []hints.Target
	if includeTabs {
		level1 = append(level1, collectFocusHintTabs(&tree, solved, frame.tabSpaceByID)...)
	}
	for _, t := range targets {
		if t.Container == "" {
			level1 = append(level1, t)
			continue
		}
		frame.childrenByPanel[t.Container] = append(frame.childrenByPanel[t.Container], t)
	}
	for i := range level1 {
		level1[i].Label = ""
	}
	frame.session = hints.NewSession(level1)
	return frame
}

// focusHintPick moves the focus onto t by running the commands it names
// (hints.Target.Steps): focus.to its focus stop, then the stop's own motion
// that moves its cursor onto the row or field. A capital label
// (hints.ActionSecondary) then presses enter on it.
func (a *App) focusHintPick(s core.State, t hints.Target, action hints.Action) core.StepResult {
	s = a.exitHints(s)
	for _, c := range t.Steps() {
		if c.ID == core.CmdFocusTo {
			s = withFocus(s, c.Arg("id"))
			continue
		}
		s = a.motion(s, c).State
	}
	a.viewMemo.gen++
	a.say("focused %s", focusTargetDisplayName(t))
	res := core.Next(s)
	if action == hints.ActionSecondary {
		press := tea.Cmd(func() tea.Msg { return tea.KeyPressMsg{Code: tea.KeyEnter} })
		res.Effects = append(res.Effects, core.CustomEffect{Kind: effectTeaCmd, Data: press})
	}
	return res
}

// decorateFocusHints paints the labels of rows, fields and the focus stops
// with nothing to stamp a badge on (focusHintPainted) over the rendered
// frame, where the frame draws them now. Panels, text rows and tabs keep
// their stamped badges.
func (a *App) decorateFocusHints(fr ui.Frame, solved layout.Solved) ui.Frame {
	if !a.focusHintsActive() || a.Shell == nil {
		return fr
	}
	if st := a.focusHintsStyle(); st != FocusHintsInline && st != FocusHintsBoth {
		return fr
	}
	painted := a.panes.hints.painted
	if len(painted) == 0 {
		return fr
	}
	keep := func(t hints.Target) bool { return painted[t.ID] }
	fr.ANSI = hints.RenderLocated(fr.ANSI, a.Shell.W, a.Shell.H, a.panes.hints.session, solved, keep, hints.OverlayStyleFromTheme(a.theme()))
	return fr
}

// focusHintPainted is the set of targets whose label is painted over the
// frame: rows and fields, and focus stops that draw neither a text line nor
// a frame to stamp a badge on (a table, a tree, a terminal).
func focusHintPainted(tree ui.ViewNode, targets []hints.Target) map[string]bool {
	out := map[string]bool{}
	for _, t := range targets {
		switch t.Kind {
		case hints.KindItem:
			out[t.ID] = true
		case hints.KindFocus:
			n := tree.Find(t.ID)
			if n == nil || !(n.Kind == ui.KindText || n.Kind == ui.KindPanel || n.Kind == ui.KindCard || n.Kind == ui.KindOverlay || n.Border) {
				out[t.ID] = true
			}
		}
	}
	return out
}

// focusTargetDisplayName formats a hint target's real rendered display name
// for status lines and legends.
func focusTargetDisplayName(t hints.Target) string {
	val := strings.TrimSpace(t.Value)
	place := strings.TrimSpace(t.Place)
	if val == "" {
		return t.ID
	}
	if place == "" {
		return val
	}
	return place + ": " + val
}

// focusHintsLegend builds a concise status line listing the active focus hint
// labels and their real rendered target titles.
func focusHintsLegend(hs *hintsState) string {
	if hs == nil || hs.session == nil {
		return ""
	}
	sess := hs.session
	rem := sess.Remaining()
	panelTitle := ""
	drilled := len(hs.focusStack) > 1
	if len(hs.focusStack) > 0 {
		panelTitle = hs.focusStack[len(hs.focusStack)-1].panelTitle
	}

	const maxShown = 6
	items := make([]string, 0, min(len(rem), maxShown))
	for i, t := range rem {
		if i >= maxShown {
			items = append(items, fmt.Sprintf("+%d more", len(rem)-maxShown))
			break
		}
		name := focusTargetDisplayName(t)
		if drilled && panelTitle != "" && strings.EqualFold(t.Place, panelTitle) && strings.TrimSpace(t.Value) != "" {
			name = strings.TrimSpace(t.Value)
		}
		items = append(items, fmt.Sprintf("[%s] %s", t.Label, name))
	}

	head := "focus hints"
	if drilled && panelTitle != "" {
		head += " › " + panelTitle
	}
	if p := sess.Prefix(); p != "" {
		head += " " + p + "_"
	}
	tail := "esc/q cancels"
	if drilled {
		tail = "enter focuses · bksp back · esc cancels"
	}
	if len(items) == 0 {
		return fmt.Sprintf("%s (%d) · %s", head, len(rem), tail)
	}
	return fmt.Sprintf("%s (%d) · %s · %s", head, len(rem), strings.Join(items, " · "), tail)
}

func mixFocusHintCacheKey(base uint64, salt string) uint64 {
	if base == 0 {
		return 0
	}
	h := fnv.New64a()
	fmt.Fprintf(h, "%d|focus-hint|%s", base, salt)
	return h.Sum64() | 1
}

func bumpPathCacheKeys(path []*ui.ViewNode, salt string) {
	for _, n := range path {
		if n != nil && n.CacheKey != 0 {
			n.CacheKey = mixFocusHintCacheKey(n.CacheKey, salt)
		}
	}
}

func stampTabHint(n *ui.ViewNode, label string) {
	badge := "[" + label + "]"
	if strings.TrimSpace(n.Title) != "" {
		n.Title = badge + " " + n.Title
	} else {
		n.Title = badge
	}
}

func stampChromeHint(n *ui.ViewNode, label string) {
	badge := "[" + label + "]"
	if strings.TrimSpace(n.Title) != "" {
		n.Title = badge + " " + n.Title
	} else {
		n.Title = badge
	}
	n.Badges = append([]ui.Badge{{Text: badge, Tone: "match"}}, slices.Clone(n.Badges)...)
}

func stampTextHint(n *ui.ViewNode, label string) {
	badge := "[" + label + "]"
	prefix := badge + " "
	shift := utf8.RuneCountInString(prefix)
	badgeLen := utf8.RuneCountInString(badge)

	props := maps.Clone(n.Props)
	if props == nil {
		props = map[string]any{}
	}
	rawText, _ := props["text"].(string)
	props["text"] = prefix + rawText
	if ft, ok := props["focusedText"].(string); ok && ft != "" {
		props["focusedText"] = prefix + ft
	}

	var spans []ui.ToneSpan
	if existing, ok := props["spans"].([]ui.ToneSpan); ok && len(existing) > 0 {
		spans = make([]ui.ToneSpan, 0, len(existing)+1)
		spans = append(spans, ui.ToneSpan{From: 0, To: badgeLen, Tone: "match"})
		for _, sp := range existing {
			shifted := sp
			shifted.From += shift
			if shifted.To > 0 {
				shifted.To += shift
			}
			spans = append(spans, shifted)
		}
	} else {
		spans = []ui.ToneSpan{{From: 0, To: badgeLen, Tone: "match"}}
	}
	props["spans"] = spans
	n.Props = props
}

func stampDefaultHintTarget(node *ui.ViewNode, label string) {
	if node.Kind == ui.KindVStack && !node.Border && len(node.Children) > 0 && node.Children[0].Kind == ui.KindText {
		stampTextHint(&node.Children[0], label)
		return
	}
	badge := "[" + label + "]"
	if strings.TrimSpace(node.Title) != "" {
		node.Title = badge + " " + node.Title
	}
	node.Badges = append([]ui.Badge{{Text: badge, Tone: "match"}}, slices.Clone(node.Badges)...)
}

// ownChildren gives every node under n its own Children slice, so stamping
// badges never writes into child slices a memoized view shares between
// frames (which stacked one more badge per redraw).
func ownChildren(n *ui.ViewNode) {
	n.Children = slices.Clone(n.Children)
	for i := range n.Children {
		ownChildren(&n.Children[i])
	}
}

// applyFocusHintBadges stamps [label] badges directly onto the rendered nodes
// in root corresponding to sess.Placements(). Typing a prefix automatically
// hides non-matching badges on screen in real time.
func applyFocusHintBadges(root *ui.ViewNode, sess *hints.Session, painted map[string]bool) {
	if root == nil || sess == nil || !sess.Active() {
		return
	}
	placements := slices.DeleteFunc(sess.Placements(), func(p hints.Placement) bool { return painted[p.Target.ID] })
	if len(placements) == 0 {
		return
	}
	ownChildren(root)
	prefix := sess.Prefix()
	stampedPanels := map[*ui.ViewNode]bool{}

	for _, p := range placements {
		path := findTargetPath(root, p.Target.ID)
		if len(path) == 0 {
			continue
		}
		node := path[len(path)-1]
		var parent *ui.ViewNode
		if len(path) >= 2 {
			parent = path[len(path)-2]
		}
		salt := p.Target.ID + ":" + p.Target.Label + ":" + prefix

		switch {
		case parent != nil && parent.Kind == ui.KindTabs:
			stampTabHint(node, p.Target.Label)
			bumpPathCacheKeys(path, salt)

		case node.Kind == ui.KindText:
			stampTextHint(node, p.Target.Label)
			bumpPathCacheKeys(path, salt)

		case node.Kind == ui.KindPanel || node.Kind == ui.KindCard || node.Kind == ui.KindOverlay || node.Border:
			stampChromeHint(node, p.Target.Label)
			stampedPanels[node] = true
			bumpPathCacheKeys(path, salt)

		default:
			if anc := nearestTitledAncestor(path); anc != nil && !stampedPanels[anc] {
				stampChromeHint(anc, p.Target.Label)
				stampedPanels[anc] = true
				bumpPathCacheKeys(path, salt)
			} else {
				stampDefaultHintTarget(node, p.Target.Label)
				bumpPathCacheKeys(path, salt)
			}
		}
	}
}
