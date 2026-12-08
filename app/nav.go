package app

import (
	"slices"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/traits"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/bindings"
	"ofam.dev/ochazuke/widgets/commandline"
	"ofam.dev/ochazuke/widgets/input"
	"ofam.dev/ochazuke/widgets/modal"
	"ofam.dev/ochazuke/widgets/table"
)

type historyEntry struct {
	ref   core.Ref
	focus string // focus to restore when coming back to this page
}

type jumpEntry struct {
	page    string
	focus   string
	ref     core.Ref // non-empty when showing a Work Show page
	histPos int      // -1 when not on a Work Show page
}

const maxJumpHistory = 100

// NavController owns tables, presets, archived visibility, browsing state,
// Work history, global jump history, focus tracking, filtering, command line,
// registers, and macros.
type NavController struct {
	flags         flagGutterCache // the record flags the row gutters read (flag_gutter.go)
	tables        map[string]*table.Model
	tableRecs     map[string][]data.Record
	recCacheKeys  map[string]string
	tableDeps     map[string]tableDeps // table ID -> what its rows read (table_deps.go)
	commandWrites uint64               // commands the user ran that wrote to the store
	customColumns map[string][]string  // noun kind -> the user's ordered column keys
	baseColumns   map[string][]string  // table ID -> its column keys before the user's choice
	knownProps    knownPropsCache      // noun kind -> the props its stored records hold (column_candidates.go)
	presets       *table.PresetStore
	activePreset  map[string]string
	showEmptyMode string          // the session's show-empty mode (show.fold.toggle); "" follows the show.empty setting
	relationFolds map[string]bool // the unfolded relation rows of record pages, by relationFoldKey (show_relation_folds.go)
	cellCol       int             // the record page cell column j and k keep (views.CellColValue to start)
	showArchived  bool
	history       []historyEntry
	histPos       int
	viewTabs      []*viewTab
	openPages     openPageList // pages the user opened, kept in the list until closed (open_pages.go)
	// recordPageRef is the record the open record page modal draws; a
	// re-key or retype moves it (followRecord).
	recordPageRef    *core.Ref
	showScrollRef    core.Ref
	showRelatedOff   *int // explicit offset while the user scrolls show.related; nil: the renderer follows focus
	showPropsOff     *int // explicit offset while the user scrolls show.props.scroll; nil: the renderer follows focus
	jumps            []jumpEntry
	jumpPos          int
	jumping          bool
	indexFocus       string
	lastFocus        map[string]string
	splitRatios      map[string]float64
	focusRegion      string
	dynamicFilterIDs map[string]bool
	filters          *traits.FilterRegistry
	motionTargets    *traits.TargetRegistry  // the last view build's motion targets (motion_targets.go)
	nodeTargets      *ui.NodeTargets         // cursors and viewports of nodes drawn without a model
	viewports        map[any]viewportApplied // last margin and height per viewport (viewports.go)
	filterModes      traits.ModeStack
	modalModes       map[modal.Modal]string // modes the app set on a modal's frame over the modal's own (modal_modes.go)
	filterTarget     string
	filterSpec       *ui.FilterSpec
	filterPreview    *filterPreview // the filter typed but not applied (filter.previewOnType)
	help             *bindings.Help // the open bindings help (bindings_help.go)
	filterLine       input.Line
	pageSearch       *pageSearchState
	cmdline          *commandline.Model
	lastFDSearch     map[string]any
	Registers        core.Registers
	Macros           core.MacroRecorder
	replaying        int
	syncPathRef      core.Ref
	syncPathRev      int64
	syncPathVal      string
	syncPathValid    bool
	routing          routeState
}

func newNavController() *NavController {
	return &NavController{
		tables:           map[string]*table.Model{},
		tableRecs:        map[string][]data.Record{},
		recCacheKeys:     map[string]string{},
		tableDeps:        map[string]tableDeps{},
		customColumns:    map[string][]string{},
		baseColumns:      map[string][]string{},
		activePreset:     map[string]string{},
		lastFocus:        map[string]string{},
		splitRatios:      map[string]float64{},
		dynamicFilterIDs: map[string]bool{},
		filters:          traits.NewFilterRegistry(),
		histPos:          -1,
		jumpPos:          -1,
		cellCol:          views.CellColValue,
		indexFocus:       workTable,
	}
}

// --- focus ----------------------------------------------------------------------

// regionRoots are the nodes whose focusable descendants form one column: h
// and l move between regions, j and k walk every focusable in drawing order.
var regionRoots = []string{views.LaneBarsID, "panes.rail", "projects.dir", "projects.preview", "project.nav", "project.content", "project.overview", "features.nav", "features.content", "features.capture", "site.toc", "site.content", "site.side.panel", showHeader, "show.props", "show.related",
	SpaceWork, SpaceRuns, SpaceExtensions, "runs.detail", "extensions.detail"}

// focusables are the focusable nodes the focus can reach now, in drawing
// order: ui.Focusables traps them inside the topmost overlay, so nothing
// behind an open modal can take the focus.
func (a *App) focusables(s core.State) []ui.FocusNode {
	return ui.Focusables(a.View(s), regionRoots)
}

func (a *App) defaultFocus(s core.State) string {
	if isViewTabID(s.ActivePage) {
		return showHeader
	}
	if s.ActivePage == SpaceWork && a.nav.histPos >= 0 {
		return showHeader
	}
	if s.ActivePage == SpaceProjects {
		return projectsDirTable
	}
	if s.ActivePage == SpaceJobs {
		return views.JobsListID
	}
	if s.ActivePage == SpaceFeatures {
		return views.FeaturesNavTreeID
	}
	if isProjectTab(s.ActivePage) {
		pid := projectIDFromTab(s.ActivePage)
		return projectNavPrefix + a.projectCtrl().activeSection(pid)
	}
	if page, ok := standalonePages[s.ActivePage]; ok {
		return page.focus
	}
	for _, sp := range a.spaceDefs() {
		if sp.id == s.ActivePage {
			return firstNonEmpty(sp.focus, sp.table)
		}
	}
	return ""
}

// settle keeps the focus on a node that exists after a command changed what
// is shown, and remembers each region's last focus.
func (a *App) settle(s core.State) core.State {
	if len(s.Modals) > 0 {
		return a.settleModal(s)
	}
	if s.ActivePage != SpaceJobs && !a.canStartOnSpace(s.ActivePage) {
		s.ActivePage = a.defaultStartSpace()
		a.viewMemo.gen++
	}
	a.keepPageOpen(s.ActivePage)
	nodes := a.focusables(s)
	cur := s.Pages[s.ActivePage].FocusID
	if i := slices.IndexFunc(nodes, func(n ui.FocusNode) bool { return n.ID == cur }); i >= 0 {
		a.nav.focusRegion, a.nav.lastFocus[nodes[i].Region] = nodes[i].Region, cur
		return s
	}
	pick := ""
	for _, n := range nodes {
		if n.Region == a.nav.focusRegion {
			pick = n.ID
			break
		}
	}
	if def := a.defaultFocus(s); pick == "" && slices.ContainsFunc(nodes, func(n ui.FocusNode) bool { return n.ID == def }) {
		pick = def
	}
	if pick == "" && len(nodes) > 0 {
		pick = nodes[0].ID
	}
	a.viewMemo.gen++
	return withPage(s, s.ActivePage, pick, "")
}

// settleModal keeps the top modal's focus valid when the modal draws
// changing content (it implements SettleFocus), then makes the modal stack
// the one source of truth for every modal frame (modal.Stack.Sync): order,
// mode and focus come from the modals after every command, whatever wrote
// the frames during it.
func (a *App) settleModal(s core.State) core.State {
	if a.modals == nil {
		return s
	}
	if m, ok := a.modals.Top().(interface{ SettleFocus() bool }); ok {
		m.SettleFocus()
	}
	return a.applyModalModes(a.modals.Sync(s))
}

// step moves the focus by delta nodes in drawing order. Entering a list from
// above lands on its first row, from below on its last.
func (a *App) step(s core.State, delta int) core.State {
	nodes := a.focusables(s)
	if len(nodes) == 0 {
		return s
	}
	cur := slices.IndexFunc(nodes, func(n ui.FocusNode) bool { return n.ID == s.ActiveFrame().FocusID })
	to := min(max(cur+delta, 0), len(nodes)-1)
	if cur < 0 {
		to = 0
	}
	if to == cur {
		return s
	}
	if tbl := a.nav.tables[nodes[to].ID]; tbl != nil {
		tbl.SelectedIdx, tbl.Offset = 0, 0
		if delta < 0 {
			tbl.SelectedIdx = len(tbl.Items()) - 1
		}
		tbl.Focused()
	}
	return withFocus(s, nodes[to].ID)
}

// focusStep is focus.next and focus.prev: an open modal moves its own focus
// (or ignores the command), so the focus never steps onto the page behind it.
func (a *App) focusStep(s core.State, c core.Command, delta int) core.StepResult {
	if len(s.Modals) > 0 {
		return a.handleModal(s, c)
	}
	return core.Next(a.step(s, delta))
}

func nodeHasFact(n *ui.ViewNode, key string) bool {
	return n != nil && n.Facts != nil && n.Facts[key] == true
}

func hasNodeWithScope(n ui.ViewNode, scope string) bool {
	if n.Scope == scope {
		return true
	}
	for _, ch := range n.Children {
		if hasNodeWithScope(ch, scope) {
			return true
		}
	}
	return false
}

func recordChildPaneReturnFocus(pc *ProjectController, projKey, curID string, overwrite bool) {
	if pc.childPaneReturnFocus == nil {
		pc.childPaneReturnFocus = map[string]string{}
	}
	if overwrite || pc.childPaneReturnFocus[projKey] == "" {
		pc.childPaneReturnFocus[projKey] = curID
	}
}

// commitProjectNavColumnStep commits any live-previewed pane node as the open
// child pane when stepping right from Project Nav into a pane site, and records
// the originating nav node so stepping back left returns cleanly.
func (a *App) commitProjectNavColumnStep(s core.State, curID string) bool {
	if !a.projectChildPaneViewEnabled() {
		return false
	}
	projKey := a.activeProjectWorkspaceKey(s)
	if projKey == "" {
		return false
	}
	pc := a.projectCtrl()
	if strings.HasPrefix(curID, projectNavNodePrefix) {
		target, ok := pc.navTarget(projKey, curID)
		if !ok || target.Section != "panes" || target.Ref == nil || target.Ref.ID == "" {
			return false
		}
		if pc.childPaneByProject == nil {
			pc.childPaneByProject = map[string]string{}
		}
		pc.childPaneByProject[projKey] = target.Ref.ID
		recordChildPaneReturnFocus(pc, projKey, curID, true)
		pc.setActiveNavItem(projKey, nil)
		a.viewMemo.gen++
		return true
	}
	if pc.childPaneByProject[projKey] != "" {
		recordChildPaneReturnFocus(pc, projKey, curID, false)
	}
	return false
}

func previewableTOCPageID(curID string) (string, bool) {
	pageID, ok := strings.CutPrefix(curID, tocPrefix)
	if !ok || pageID == "" {
		return "", false
	}
	if strings.HasPrefix(curID, views.TOCGroupPrefix) || strings.HasPrefix(curID, views.LaneTOCPrefix) {
		return "", false
	}
	return pageID, true
}

// commitTOCColumnStep commits a live-previewed TOC canvas when stepping right
// into pane content, or enters live terminal mode when Screen is focused.
func (a *App) commitTOCColumnStep(s core.State, curID string) (core.State, bool, bool) {
	pane, hasPane := a.activePane(s)
	if !hasPane || pane == nil {
		return s, false, false
	}
	if curID == tocPrefix+views.ScreenPageID {
		a.panes.activePage[pane.ID] = views.ScreenPageID
		return a.enterScreen(withFocus(s, siteScreen), *pane), true, false
	}
	if a.cfg != nil && a.cfg.Settings != nil && !a.cfg.Settings.Bool(SetTOCLivePreview, true) {
		return s, false, false
	}
	if pageID, ok := previewableTOCPageID(curID); ok {
		a.panes.activePage[pane.ID] = pageID
		a.viewMemo.gen++
		return s, false, true
	}
	return s, false, false
}

func (a *App) pickColumnTarget(nodes []ui.FocusNode, targetRegion string) (string, bool) {
	target := a.nav.lastFocus[targetRegion]
	if slices.ContainsFunc(nodes, func(n ui.FocusNode) bool { return n.ID == target && n.Region == targetRegion }) {
		return target, true
	}
	idx := slices.IndexFunc(nodes, func(n ui.FocusNode) bool {
		return n.Region == targetRegion && n.ID != views.PageScrollID
	})
	if idx < 0 {
		idx = slices.IndexFunc(nodes, func(n ui.FocusNode) bool { return n.Region == targetRegion })
	}
	if idx < 0 {
		return "", false
	}
	return nodes[idx].ID, true
}

// column moves the focus to the next or previous region.
func (a *App) column(s core.State, delta int) core.State {
	root := a.View(s)
	nodes := ui.Focusables(root, regionRoots)
	cur := slices.IndexFunc(nodes, func(n ui.FocusNode) bool { return n.ID == s.ActiveFrame().FocusID })
	var regions []string
	for _, n := range nodes {
		// A skipped region is a column only while the focus is inside it.
		if slices.Contains(columnSkippedRegions, n.Region) && (cur < 0 || nodes[cur].Region != n.Region) {
			continue
		}
		if !slices.Contains(regions, n.Region) {
			regions = append(regions, n.Region)
		}
	}
	if cur < 0 || len(regions) < 2 {
		return s
	}
	at := slices.Index(regions, nodes[cur].Region)
	to := min(max(at+delta, 0), len(regions)-1)
	if to == at {
		return s
	}
	curNode := nodes[cur]
	targetRegion := regions[to]
	fromRoot := root.ByID(curNode.Region)
	toRoot := root.ByID(targetRegion)
	committed := false
	if fromRoot != nil && fromRoot.Scope == views.ScopeProjectNav && (nodeHasFact(toRoot, "siteTOC") || nodeHasFact(toRoot, "siteContent")) {
		committed = a.commitProjectNavColumnStep(s, curNode.ID)
	}
	if fromRoot != nil && fromRoot.Scope == views.ScopeTOC && nodeHasFact(toRoot, "siteContent") {
		next, returned, didCommit := a.commitTOCColumnStep(s, curNode.ID)
		if returned {
			return next
		}
		committed = committed || didCommit
	}
	if committed {
		// Re-collect post-commit focusables from the rendered post-commit tree
		// (using targetRegion as probe focus so renderProjectWorkspace keeps
		// the freshly committed child pane rather than treating focus as still
		// hovering on a project.nav.node.* preview).
		nodes = a.focusables(withFocus(s, targetRegion))
	}
	target, ok := a.pickColumnTarget(nodes, targetRegion)
	if !ok {
		return s
	}
	a.nav.focusRegion, a.nav.lastFocus[targetRegion] = targetRegion, target
	return withFocus(s, target)
}

// edge moves the focus to the first or last node of its region.
func (a *App) edge(s core.State, last bool) core.State {
	nodes := a.focusables(s)
	cur := slices.IndexFunc(nodes, func(n ui.FocusNode) bool { return n.ID == s.ActiveFrame().FocusID })
	if cur < 0 {
		return s
	}
	target := ""
	for _, n := range nodes {
		if n.Region == nodes[cur].Region && (target == "" || last) {
			target = n.ID
		}
	}
	return withFocus(s, target)
}

func (a *App) edgeFocusSpillEnabled() bool {
	if a == nil || a.cfg == nil || a.cfg.Settings == nil {
		return false
	}
	return a.cfg.Settings.Bool(SetEdgeFocusSpill, false)
}

func samePaneRegion(a, b string) bool {
	if a == b {
		return true
	}
	// On Work Show pages, showHeader / show.props / show.related form one vertical document.
	isShow := func(r string) bool {
		return r == showHeader || r == "show.props" || r == "show.related"
	}
	return isShow(a) && isShow(b)
}

func (a *App) stepBounded(s core.State, delta int, allowSpill bool) core.State {
	if allowSpill {
		return a.step(s, delta)
	}
	nodes := a.focusables(s)
	if len(nodes) == 0 {
		return s
	}
	cur := slices.IndexFunc(nodes, func(n ui.FocusNode) bool { return n.ID == s.ActiveFrame().FocusID })
	if cur < 0 {
		return a.step(s, delta)
	}
	curRegion := nodes[cur].Region
	var scoped []ui.FocusNode
	curScoped := -1
	for _, n := range nodes {
		if samePaneRegion(n.Region, curRegion) {
			if n.ID == nodes[cur].ID {
				curScoped = len(scoped)
			}
			scoped = append(scoped, n)
		}
	}
	if len(scoped) == 0 || curScoped < 0 {
		return s
	}
	to := min(max(curScoped+delta, 0), len(scoped)-1)
	if to == curScoped {
		return s
	}
	if tbl := a.nav.tables[scoped[to].ID]; tbl != nil {
		tbl.SelectedIdx, tbl.Offset = 0, 0
		if delta < 0 {
			tbl.SelectedIdx = len(tbl.Items()) - 1
		}
		tbl.Focused()
	}
	return withFocus(s, scoped[to].ID)
}

func (a *App) activeShowRef(s core.State) (core.Ref, bool) {
	if vt := a.viewTabByID(s.ActivePage); vt != nil {
		return vt.currentRef(), true
	}
	if s.ActivePage == SpaceWork {
		return a.workShowing()
	}
	if isProjectTab(s.ActivePage) {
		focus := s.ActiveFrame().FocusID
		if focus == showHeader || strings.HasPrefix(focus, "show.") {
			if projKey := a.activeProjectWorkspaceKey(s); projKey != "" {
				if locked := a.projectCtrl().activeNavItem(projKey); locked != nil && locked.Ref != nil {
					return *locked.Ref, true
				}
			}
		}
	}
	return core.Ref{}, false
}

func (a *App) resetShowScroll(ref core.Ref) {
	if a.nav == nil {
		return
	}
	if cleared := a.clearShowScroll(); cleared || a.nav.showScrollRef != ref {
		a.nav.showScrollRef = ref
		a.viewMemo.gen++
	}
}

func (a *App) showScrollMotion(s core.State, c core.Command) (core.StepResult, bool) {
	ref, ok := a.activeShowRef(s)
	if !ok {
		return core.StepResult{}, false
	}
	focus := s.ActiveFrame().FocusID
	inProps := focus == "show.props" || focus == "show.props.scroll" || strings.HasPrefix(focus, "show.field.")
	scrollID := "show.related"
	if inProps {
		scrollID = "show.props.scroll"
	}
	slot := a.showScrollSlot(scrollID)
	if a.nav.showScrollRef != ref {
		a.nav.showScrollRef = ref
		a.clearShowScroll()
	}
	info, hasInfo := s.Layout.Scrolls[scrollID]
	explicitScroll := c.ID == "motion.scroll.down" || c.ID == "motion.scroll.up"
	pageScroll := c.ID == "motion.half.down" || c.ID == "motion.half.up" || c.ID == "motion.page.down" || c.ID == "motion.page.up"
	if !explicitScroll {
		if !pageScroll {
			return core.StepResult{}, false
		}
		if (!inProps && focus != showHeader) || !hasInfo || info.MaxOff <= 0 {
			return core.StepResult{}, false
		}
	}
	// Step from the explicit offset while scrolling, else from where the
	// renderer last drew the column.
	cur := 0
	if *slot != nil {
		cur = **slot
	} else if hasInfo {
		cur = info.Offset
	}
	next, _, _ := traits.ScrollStep(scrollStateFromInfo(cur, info, hasInfo), a.scrollConfig(), c)
	if *slot == nil || **slot != next.OffsetY {
		off := next.OffsetY
		*slot = &off
		a.viewMemo.gen++
	}
	return core.Next(s), true
}

var groupMotionAliases = map[string]string{
	"motion.group.next": "motion.block.next",
	"motion.group.prev": "motion.block.prev",
}

// groupMotionAlias maps a group motion to the block motion that implements
// it; any other id is returned as is.
func groupMotionAlias(id string) string {
	if alias, ok := groupMotionAliases[id]; ok {
		return alias
	}
	return id
}

// motion runs a motion command: the focused target moves (dispatchMotion),
// and what no target handles steps the focus. With nav.edgeFocusSpill, j/k
// at a list's edge go to the next thing drawn instead.
func (a *App) motion(s core.State, c core.Command) core.StepResult {
	c.ID = groupMotionAlias(c.ID)
	root := a.View(s)
	focus := s.ActiveFrame().FocusID
	inModal := a.topModal() != nil
	spill := !inModal && a.edgeSpill(root, focus, c)
	if !spill {
		if res, ok := a.dispatchMotion(s, c, root); ok {
			return res
		}
	}
	if inModal {
		return core.Next(s) // the focus never steps out of a modal
	}
	spill = a.edgeFocusSpillEnabled()
	switch c.ID {
	case "motion.down":
		s = a.stepBounded(s, c.Times(), spill)
	case "motion.up":
		s = a.stepBounded(s, -c.Times(), spill)
	case "motion.half.down", "motion.block.next":
		s = a.stepBounded(s, 5*c.Times(), spill)
	case "motion.half.up", "motion.block.prev":
		s = a.stepBounded(s, -5*c.Times(), spill)
	case "motion.page.down":
		s = a.stepBounded(s, 10*c.Times(), spill)
	case "motion.page.up":
		s = a.stepBounded(s, -10*c.Times(), spill)
	case "motion.right":
		if next, handled := a.smartGroupHL(s, 1); handled {
			return core.Next(next)
		}
		s = a.column(s, 1)
	case "motion.left":
		if next, handled := a.smartGroupHL(s, -1); handled {
			return core.Next(next)
		}
		s = a.column(s, -1)
	case "motion.top":
		s = a.edge(s, false)
	case "motion.bottom":
		s = a.edge(s, true)
	}
	// A focus move ends explicit Show scrolling: the renderer continues from
	// the drawn offset and reveals the new focus with ui.scrolloff padding.
	if s.ActiveFrame().FocusID != focus && a.nav != nil && a.clearShowScroll() {
		a.viewMemo.gen++
	}
	return core.Next(s)
}

// --- spaces and history -----------------------------------------------------------

func (a *App) dropModals(s core.State) core.State {
	if a.modals != nil {
		s = a.modals.DropAll(s)
	}
	a.panes.hints = nil
	a.trees.clearEdit()
	return s
}

func sameJumpLocation(a, b jumpEntry) bool {
	return a.page == b.page && a.ref == b.ref
}

func (a *App) currentJump(s core.State) jumpEntry {
	page := s.ActivePage
	focus := s.Pages[page].FocusID
	var ref core.Ref
	histPos := -1
	if vt := a.viewTabByID(page); vt != nil {
		ref = vt.currentRef()
		histPos = vt.histPos
	} else if page == SpaceWork {
		if r, ok := a.workShowing(); ok {
			ref = r
			histPos = a.nav.histPos
		}
	}
	return jumpEntry{page: page, focus: focus, ref: ref, histPos: histPos}
}

func (a *App) recordJump(from, to jumpEntry) {
	if a.nav == nil || a.nav.jumping || sameJumpLocation(from, to) {
		return
	}
	if len(a.nav.jumps) == 0 || a.nav.jumpPos < 0 || a.nav.jumpPos >= len(a.nav.jumps) {
		a.nav.jumps = []jumpEntry{from, to}
		a.nav.jumpPos = 1
		return
	}
	a.nav.jumps[a.nav.jumpPos].focus = from.focus
	a.nav.jumps = append(a.nav.jumps[:a.nav.jumpPos+1], to)
	if len(a.nav.jumps) > maxJumpHistory {
		drop := len(a.nav.jumps) - maxJumpHistory
		a.nav.jumps = slices.Clone(a.nav.jumps[drop:])
	}
	a.nav.jumpPos = len(a.nav.jumps) - 1
}

func (a *App) openSpace(s core.State, id string) core.State {
	switch {
	case id == SpaceJobs || slices.ContainsFunc(a.spaceDefs(), func(sp spaceDef) bool { return sp.id == id }), a.isStandaloneOrViewTab(id), a.isTemplatePage(id), a.isKeptPage(id):
	case id == SpaceProjects:
		if !a.projectsTopNavTabEnabled() {
			a.say("Projects tab is disabled (projects.topNavTab.enabled=false)")
			return s
		}
	case id == SpaceFeatures:
		if !a.featuresPageActive() {
			a.say("Features page is inactive (requires local Matomeru checkout or selfHosted.featuresPage.enabled=on)")
			return s
		}
	case isProjectTab(id):
		if !a.projectsDynamicTabsEnabled() {
			a.say("Project tabs are disabled (projects.dynamicTabs.enabled=false)")
			return s
		}
		pid := projectIDFromTab(id)
		if !a.canOpenProjectTab(pid) {
			return s
		}
		a.ensureProjectTabOpen(pid)
	default:
		a.say("no space %q", id)
		return s
	}
	from := a.currentJump(s)
	a.saveViewTabFocus(s)
	s = a.dropModals(s)
	s.ActivePage = id
	if isProjectTab(id) {
		s = a.focusProjectTabSection(s, id)
	}
	if id == SpaceFeatures && s.Pages[id].ID == "" {
		s = withPage(s, id, views.FeaturesNavTreeID, ModeNormal)
	}
	a.recordJump(from, a.currentJump(s))
	return s
}

func (a *App) cycleSpace(s core.State, delta int) core.State {
	tabs := a.topTabs()
	if len(tabs) == 0 {
		return s
	}
	i := slices.IndexFunc(tabs, func(tb topTabDef) bool { return tb.id == s.ActivePage })
	if i < 0 {
		i = 0
	}
	n := len(tabs)
	for step := 1; step <= n; step++ {
		// A locked project's tab is stepped over, not a dead end.
		id := tabs[((i+delta*step)%n+n)%n].id
		if !isProjectTab(id) || !a.focusAccess(projectIDFromTab(id)).Locked {
			return a.openSpace(s, id)
		}
	}
	return s
}

// leave remembers the Work space's focus on the page it is leaving.
func (a *App) leave(s core.State) {
	focus := s.Pages[SpaceWork].FocusID
	if a.nav.histPos >= 0 && a.nav.histPos < len(a.nav.history) {
		a.nav.history[a.nav.histPos].focus = focus
	} else {
		a.nav.indexFocus = focus
	}
}

func (a *App) arrive(s core.State) core.State {
	focus := a.nav.indexFocus
	if a.nav.histPos >= 0 {
		focus = a.nav.history[a.nav.histPos].focus
	}
	return withPage(s, SpaceWork, focus, ModeNormal)
}

// show opens a record's Show page: as a non-destructive closable top-chrome
// tab when ui.openShowInTab is enabled, or onto the legacy Work history stack
// when opted out.
func (a *App) show(s core.State, ref core.Ref) core.State {
	if _, err := a.Store.GetCurrent(ref); err != nil {
		a.fail("open "+data.RefText(ref), err)
		return s
	}
	if a.openShowInTabEnabled() {
		return a.openShowViewTab(s, ref)
	}
	from := a.currentJump(s)
	s = a.dropModals(s)
	if cur, ok := a.workShowing(); !ok || cur != ref {
		a.leave(s)
		a.nav.history = append(a.nav.history[:a.nav.histPos+1], historyEntry{ref: ref, focus: showHeader})
		a.nav.histPos = len(a.nav.history) - 1
		a.resetShowScroll(ref)
	}
	s.ActivePage = SpaceWork
	a.say("%s", a.title(ref))
	next := a.arrive(s)
	a.recordJump(from, a.currentJump(next))
	return next
}

func (a *App) historyTravel(s core.State, c core.Command, delta int) core.StepResult {
	delta *= c.Times() // a count steps that many entries
	if c.Arg("scope") == "work" {
		if vt := a.viewTabByID(s.ActivePage); vt != nil {
			return core.Next(a.viewTabTravel(s, vt, delta))
		}
		return core.Next(a.travel(s, delta))
	}
	return core.Next(a.jumpTravel(s, delta))
}

func (a *App) jumpTravel(s core.State, delta int) core.State {
	if len(a.nav.jumps) == 0 || a.nav.jumpPos < 0 {
		if s.ActivePage == SpaceWork {
			return a.travel(s, delta)
		}
		if delta < 0 {
			a.say("this is the first page")
		} else {
			a.say("nothing to go forward to")
		}
		return s
	}
	to := a.nav.jumpPos + delta
	if to < 0 || to >= len(a.nav.jumps) {
		if delta < 0 {
			a.say("this is the first page")
		} else {
			a.say("nothing to go forward to")
		}
		return s
	}
	a.nav.jumps[a.nav.jumpPos].focus = s.Pages[s.ActivePage].FocusID
	a.saveViewTabFocus(s)
	if s.ActivePage == SpaceWork {
		a.leave(s)
	}
	a.nav.jumpPos = to
	entry := a.nav.jumps[to]

	a.nav.jumping = true
	defer func() { a.nav.jumping = false }()

	s = a.dropModals(s)
	targetPage := a.prepareJumpViewTab(entry)
	if targetPage == SpaceProjects && !a.projectsTopNavTabEnabled() {
		targetPage = SpacePanes
	} else if targetPage == SpaceFeatures && !a.featuresPageActive() {
		targetPage = SpacePanes
	} else if isProjectTab(targetPage) {
		pid := projectIDFromTab(targetPage)
		if !a.projectsDynamicTabsEnabled() {
			if a.projectsTopNavTabEnabled() {
				targetPage = SpaceProjects
			} else {
				targetPage = SpacePanes
			}
		} else if a.Store == nil {
			targetPage = SpacePanes
		} else if rec, err := a.Store.Get(core.Ref{Kind: data.KindTask, ID: pid}); err != nil || rec == nil {
			if a.projectsTopNavTabEnabled() {
				targetPage = SpaceProjects
			} else {
				targetPage = SpacePanes
			}
		} else if a.focusRefuseProject(pid) {
			// Jumping back into a locked project lands on the page that says why.
			targetPage = SpaceFocus
		} else {
			a.ensureProjectTabOpen(pid)
		}
	}
	s.ActivePage = targetPage
	if targetPage == SpaceWork {
		if entry.ref.ID != "" {
			if entry.histPos >= 0 && entry.histPos < len(a.nav.history) && a.nav.history[entry.histPos].ref == entry.ref {
				a.nav.histPos = entry.histPos
			} else if idx := slices.IndexFunc(a.nav.history, func(h historyEntry) bool { return h.ref == entry.ref }); idx >= 0 {
				a.nav.histPos = idx
			} else {
				a.nav.history = append(a.nav.history, historyEntry{ref: entry.ref, focus: showHeader})
				a.nav.histPos = len(a.nav.history) - 1
			}
			focus := entry.focus
			if focus == "" {
				focus = showHeader
			}
			a.nav.history[a.nav.histPos].focus = focus
			a.resetShowScroll(entry.ref)
			a.say("%s", a.title(entry.ref))
			return withPage(s, SpaceWork, focus, ModeNormal)
		}
		a.nav.histPos = -1
		focus := entry.focus
		if focus == "" {
			focus = workTable
		}
		a.nav.indexFocus = focus
		a.say("%s", strings.ToLower(a.schema(a.kindOfTable(workTable)).Plural))
		return withPage(s, SpaceWork, focus, ModeNormal)
	}
	focus := entry.focus
	if targetPage != entry.page || focus == "" {
		focus = a.defaultFocus(s)
	}
	mode := s.Pages[targetPage].Mode
	if mode == "" {
		mode = ModeNormal
	}
	if isProjectTab(targetPage) {
		a.say("%s", a.title(core.Ref{Kind: data.KindTask, ID: projectIDFromTab(targetPage)}))
	} else {
		a.say("%s", targetPage)
	}
	return withPage(s, targetPage, focus, mode)
}

func (a *App) travel(s core.State, delta int) core.State {
	to := a.nav.histPos + delta
	if to < -1 || to >= len(a.nav.history) {
		if delta < 0 {
			a.say("this is the first page")
		} else {
			a.say("nothing to go forward to")
		}
		return s
	}
	a.leave(s)
	a.nav.histPos = to
	if ref, ok := a.Showing(); ok {
		a.resetShowScroll(ref)
		a.say("%s", a.title(ref))
	} else {
		a.resetShowScroll(core.Ref{})
		a.say("%s", strings.ToLower(a.schema(a.kindOfTable(workTable)).Plural))
	}
	return a.arrive(s)
}
