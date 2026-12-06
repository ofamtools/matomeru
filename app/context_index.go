package app

import (
	"cmp"
	"context"
	"fmt"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"ofam.dev/matomeru/contextitems"
	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/handlers"
	"ofam.dev/matomeru/mcpui"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/modal"
	"ofam.dev/ochazuke/widgets/picker"
)

// CollectedContextItem is one deduplicated high-signal context item harvested
// from final agent responses, pages, documents, or shell terminal text,
// or curated as official project context.
type CollectedContextItem struct {
	RecordID  string
	Key       string
	CanonKey  string
	Kind      string
	Value     string
	Path      string
	Line      int
	Col       int
	Label     string
	Language  string
	Source    string
	PaneID    string
	PaneTitle string
	ProjectID string
	Project   string
	Starred   bool
	Official  bool
	Pinned    bool
	Notes     string
	SeenAt    time.Time
	// Occurrences counts the sightings of the item in its pane (its record's
	// occurrences field); Total, set when a list is ordered, counts them
	// across every pane. FirstSeenAt and LastSeenAt bound the sightings.
	Occurrences int
	Total       int
	FirstSeenAt time.Time
	LastSeenAt  time.Time
}

// contextHarvestActor persists automatically harvested context items to SQLite
// without entering the owner's undo stack.
var contextHarvestActor = core.Actor{Kind: "system", ID: "mtm.context", Label: "context"}

// ContextController owns the deduplicated high-signal context index harvested
// from final agent responses, agent pages, documents, and shell terminal text.
type ContextController struct {
	mu              sync.RWMutex
	items           map[string]*CollectedContextItem // paneID\x00canonKey -> item
	starred         map[string]bool                  // canonKey -> starred
	persisted       map[string]bool                  // paneID\x00canonKey -> persisted in SQLite
	loadedStored    bool
	storedRev       int64
	syncedStored    bool
	syncing         bool // a syncStoredContext pass is running (UI goroutine or background)
	syncRev         int64
	syncShowArch    bool
	gen             uint64
	compRev         int64
	compTaskID      string
	compLoaded      bool
	compItems       []composerCompletion
	pageRevs        map[string]int64
	docRevs         map[string]int64
	screenRevs      map[string]uint64
	screenHarvestAt map[string]time.Time
	// sightings is what each capture scope held at its last capture
	// (context_occurrences.go): scope -> canonKey set.
	sightings map[core.Ref]map[string]bool
	// counts is each value's sightings (canonKey -> the context record's
	// cached tally plus the sightings since it was read): every pane's item
	// of one value shows the same count.
	counts map[string]int
	perf   *projectPerfCache
	// paneTitles and tasks are what the stored-record merge needs of the other
	// kinds, kept from the last full load so a delta merge reads only what changed.
	paneTitles map[string]string
	tasks      map[string]contextTaskShape
	rules      contextRulesCache // the extraction rules (context_rules.go)
}

func newContextController() *ContextController {
	return &ContextController{
		items: map[string]*CollectedContextItem{}, starred: map[string]bool{}, persisted: map[string]bool{},
		pageRevs: map[string]int64{}, docRevs: map[string]int64{}, screenRevs: map[string]uint64{}, screenHarvestAt: map[string]time.Time{},
		counts: map[string]int{},
	}
}

func (a *App) ensureContextIndex() *ContextController {
	if a.ctx == nil {
		a.ctx = newContextController()
	}
	return a.ctx
}

func (a *App) contextExtractOptions(source string, wrapWidth int) contextitems.Options {
	return contextitems.Options{
		Source:            source,
		WrapWidth:         wrapWidth,
		DisableCodeBlocks: !a.extractCodeBlocksEnabled(),
		Rules:             a.contextRules(),
	}
}

func mapContextRecordSource(src string) string {
	switch src {
	case contextitems.SourcePrompt:
		return "prompt"
	case contextitems.SourceResponse:
		return "response"
	case contextitems.SourceScreen:
		return "screen"
	default:
		return "tool"
	}
}

func (a *App) contextIndexGen() uint64 {
	if a == nil || a.ctx == nil {
		return 0
	}
	a.ctx.mu.RLock()
	g := a.ctx.gen
	a.ctx.mu.RUnlock()
	return g
}

// bumpContextIndexGen marks the context index changed without reloading it,
// so views keyed on its generation build again.
func (a *App) bumpContextIndexGen() {
	if a == nil || a.ctx == nil {
		return
	}
	a.ctx.mu.Lock()
	a.ctx.gen++
	a.ctx.mu.Unlock()
}

func (a *App) invalidateContextIndex() {
	if a.ctx == nil {
		return
	}
	a.ctx.mu.Lock()
	a.ctx.loadedStored, a.ctx.syncedStored, a.ctx.compLoaded = false, false, false
	a.ctx.gen++
	a.ctx.mu.Unlock()
}

// indexContextItems indexes the items one capture found, records the new
// ones, and counts a sighting of each item the capture scope sc did not
// already hold (context_occurrences.go; the zero scope counts every item).
func (a *App) indexContextItems(pane *data.Record, projID, projTitle string, extracted []contextitems.Item, sc sightingScope) {
	if len(extracted) == 0 {
		a.ensureContextIndex().emptySighting(sc)
		return
	}
	idx := a.ensureContextIndex()
	a.loadPersistedContextIndex(idx)
	paneID, paneTitle := "", ""
	var taskRef *core.Ref
	if pane != nil {
		paneID = pane.ID
		paneTitle = views.Title(a.schema(data.KindPane), *pane)
		if tRef, hasTask := pane.RefField("task"); hasTask && tRef.Kind == data.KindTask && tRef.ID != "" {
			r := tRef
			taskRef = &r
		}
		if projTitle == "" {
			var ref *core.Ref
			projTitle, ref = a.resolvePaneProject(*pane)
			if ref != nil {
				projID = ref.ID
			}
		}
	} else if projID != "" {
		r := core.Ref{Kind: data.KindTask, ID: projID}
		taskRef = &r
	}
	if projTitle == "" {
		projTitle = unassignedProjectLabel
	}
	now := a.now()

	var toPersist []CollectedContextItem

	changed := false
	var sighted []CollectedContextItem // existing items seen again: one occurrence each
	captured, canons := a.contextCaptures(extracted)
	idx.mu.Lock()
	counted, baseline := idx.countSightings(sc, canons)
	for _, c := range captured {
		it, canon := c.it, c.canon
		key := paneID + "\x00" + canon
		if cur, exists := idx.items[key]; exists {
			if counted[canon] {
				delete(counted, canon) // one sighting per capture
				idx.sight(cur, now)
				sighted = append(sighted, *cur)
				changed = true
			}
			if mergeCapturedContext(cur, it, paneTitle, projID, projTitle, idx.starred[canon]) {
				changed = true
			}
			cur.SeenAt = now
			continue
		}
		p := it.Path
		if p == "" && it.Kind == contextitems.KindFile {
			p, _, _ = splitContextFileLoc(it.Value)
		}
		collected := CollectedContextItem{
			Key: key, CanonKey: canon, Kind: it.Kind, Value: it.Value, Path: p,
			Line: it.Line, Col: it.Col, Label: it.Label, Language: it.Language, Source: it.Source,
			PaneID: paneID, PaneTitle: paneTitle, ProjectID: projID, Project: projTitle,
			Starred: idx.starred[canon], SeenAt: now,
			Occurrences: idx.counts[canon] + 1, FirstSeenAt: now, LastSeenAt: now,
		}
		delete(counted, canon)
		idx.counts[canon] = collected.Occurrences
		idx.items[key] = &collected
		changed = true
		if !idx.persisted[key] {
			idx.persisted[key] = true
			toPersist = append(toPersist, collected)
		}
	}
	if changed {
		idx.gen++
	}
	idx.mu.Unlock()

	if a.Store == nil {
		return
	}
	a.persistNewContext(idx, toPersist, pane, taskRef)
	var first []CollectedContextItem // items new to the index: a first sighting each
	idx.mu.RLock()
	for _, item := range toPersist {
		if cur, ok := idx.items[item.Key]; ok {
			first = append(first, *cur)
		}
	}
	idx.mu.RUnlock()
	if baseline {
		// Read again at a start: what the store counted there already is
		// no new sighting.
		first = a.dropCountedBefore(first, pane, sc)
	}
	a.recordOccurrences(idx, append(sighted, first...), pane, sc)
}

// mergeCapturedContext fills what cur lacks from a new capture it of the same
// item and moves it to the capture's pane and project; it reports whether
// cur changed.
func mergeCapturedContext(cur *CollectedContextItem, it contextitems.Item, paneTitle, projID, projTitle string, starred bool) bool {
	before := mergedContextFields(cur)
	cur.Label = cmp.Or(cur.Label, it.Label)
	cur.Language = cmp.Or(cur.Language, it.Language)
	if cur.Line == 0 && it.Line > 0 {
		cur.Line, cur.Col, cur.Value = it.Line, it.Col, it.Value
	}
	cur.Path = cmp.Or(cur.Path, it.Path)
	cur.PaneTitle, cur.ProjectID, cur.Project = paneTitle, projID, projTitle
	cur.Starred = cur.Starred || starred
	return mergedContextFields(cur) != before
}

// contextMergeFields are the fields mergeCapturedContext may change.
type contextMergeFields struct {
	label, language, path, paneTitle, projectID, project string
	line                                                 int
	starred                                              bool
}

func mergedContextFields(it *CollectedContextItem) contextMergeFields {
	return contextMergeFields{it.Label, it.Language, it.Path, it.PaneTitle, it.ProjectID, it.Project, it.Line, it.Starred}
}

func stripInjectedPromptSections(text string) string {
	for _, marker := range []string{"\n\n" + data.PromptContextHeading + "\n", "\n" + data.PromptContextHeading + "\n", "\n\n## Official Project Context\n", "\n## Official Project Context\n", "\n\n[Attachments]\n"} {
		if idx := strings.Index(text, marker); idx >= 0 {
			text = text[:idx]
		}
	}
	return text
}

// Agent panes publish verified answers through their hooks. Raw terminal text
// cannot distinguish those answers from progress, reasoning, or tool output.
func (a *App) canHarvestTerminalContext(pane data.Record) bool {
	name := strings.TrimSpace(pane.Text("harness"))
	entry, ok := a.lookupHarness(name)
	return name == "" || ok && entry.Shell
}

func (a *App) harvestPrompt(pane data.Record, text string) {
	if !a.canHarvestTerminalContext(pane) {
		return
	}
	text = stripInjectedPromptSections(text)
	if strings.TrimSpace(text) == "" {
		return
	}
	items := contextitems.Extract(text, a.contextExtractOptions(contextitems.SourcePrompt, 0))
	a.indexContextItems(&pane, "", "", items, sightingScope{})
}

const liveScreenHarvestInterval = 2 * time.Second

// harvestScreenLines extracts and indexes high-signal context items from
// visible terminal screen lines (deduplicated per pane revision when rev > 0).
// In live mode, harvesting is throttled per pane and executed asynchronously so
// interactive typing and high-FPS terminal output never block on regex scans or
// SQLite writes on the UI goroutine.
func (a *App) harvestScreenLines(pane data.Record, lines []string, wrapWidth int, rev uint64) {
	if len(lines) == 0 {
		return
	}
	idx := a.ensureContextIndex()
	now := a.now()
	idx.mu.RLock()
	lastRev := idx.screenRevs[pane.ID]
	lastAt := idx.screenHarvestAt[pane.ID]
	idx.mu.RUnlock()
	if rev > 0 && lastRev == rev {
		return
	}
	if a.opts.Live && !lastAt.IsZero() && now.Sub(lastAt) < liveScreenHarvestInterval {
		return
	}
	idx.mu.Lock()
	if rev > 0 {
		idx.screenRevs[pane.ID] = rev
	}
	idx.screenHarvestAt[pane.ID] = now
	idx.mu.Unlock()

	if !a.canHarvestTerminalContext(pane) {
		return
	}

	extractOpts := a.contextExtractOptions(contextitems.SourceScreen, wrapWidth)
	if a.opts.Live {
		paneCopy := pane
		linesCopy := slices.Clone(lines)
		a.background(func(_ context.Context) func(core.State) core.State {
			// An empty capture still counts: what left the screen can reappear.
			a.indexContextItems(&paneCopy, "", "", contextitems.ExtractLines(linesCopy, extractOpts), screenSighting(paneCopy, true))
			return nil
		})
		return
	}

	items := contextitems.ExtractLines(lines, extractOpts)
	a.indexContextItems(&pane, "", "", items, screenSighting(pane, true))
}

// recordVisibleMatches records matches returned by contextitems.ExtractVisibleMatches
// directly into the pane's context index.
func (a *App) recordVisibleMatches(pane data.Record, matches []contextitems.Match) {
	if len(matches) == 0 {
		return
	}
	items := make([]contextitems.Item, 0, len(matches))
	for _, m := range matches {
		it := contextitems.Item{
			Kind:   m.Kind,
			Value:  m.Value,
			Label:  m.Label,
			Source: contextitems.SourceScreen,
		}
		if m.Kind == contextitems.KindFile {
			it.Path, it.Line, it.Col = splitContextFileLoc(m.Value)
		}
		items = append(items, it)
	}
	a.indexContextItems(&pane, "", "", items, screenSighting(pane, false))
}

// collectViewNodeText walks a ui.page ViewNode tree and gathers its readable
// text for high-signal context item extraction.
func collectViewNodeText(n *ui.ViewNode, out *strings.Builder) {
	if n == nil {
		return
	}
	if n.Title != "" {
		out.WriteString(n.Title)
		out.WriteByte('\n')
	}
	if n.Props != nil {
		for _, k := range []string{"markdown", "text", "summary", "url", "filePath", "path"} {
			if s, ok := n.Props[k].(string); ok && s != "" {
				out.WriteString(s)
				out.WriteByte('\n')
			}
		}
	}
	for i := range n.Children {
		collectViewNodeText(&n.Children[i], out)
	}
}

// SetContextSyncInBackground hydrates the context index off the UI goroutine
// in a live TUI: the first load of the stored context records and every
// harvest of stored pages and documents (syncStoredContext). A frame draws
// at once from what the index holds, and what the hydration adds shows when
// it lands. Off, both run inside the frame that asks for context (the
// behaviour before 1.129).
const SetContextSyncInBackground = "context.syncInBackground"

// syncContextItems harvests context items from stored ui.page records (including
// Response pages), created documents, and current live terminal frames, caching
// by record ChangeSetNumber / frame Revision so repeated calls are fast.
func (a *App) syncContextItems() {
	if a.Store == nil {
		return
	}
	idx := a.ensureContextIndex()
	async := a.opts.Live && a.settingBool(SetContextSyncInBackground)
	idx.mu.RLock()
	loaded := idx.loadedStored
	idx.mu.RUnlock()
	if loaded || !async {
		// After the first load this merges only what changed since.
		a.loadPersistedContextIndex(idx)
	}

	rev, showArchived := a.storeRev(), a.nav.showArchived
	idx.mu.Lock()
	// An index invalidated while a pass ran is not loaded: hydrate it again.
	start := !(idx.loadedStored && idx.syncedStored && idx.syncRev == rev && idx.syncShowArch == showArchived) && !idx.syncing
	idx.syncing = idx.syncing || start
	gen := idx.gen
	idx.mu.Unlock()
	if start {
		opts := a.contextExtractOptions(contextitems.SourceResponse, 0)
		if async {
			a.background(func(context.Context) func(core.State) core.State {
				a.loadPersistedContextIndex(idx)
				a.syncStoredContext(idx, showArchived, opts)
				if a.contextIndexGen() == gen {
					return nil
				}
				return func(s core.State) core.State { return s } // wake: draw what the hydration added
			})
		} else {
			a.syncStoredContext(idx, showArchived, opts)
		}
	}

	// Cached live terminal screen frames (skip SQLite Get when frame already harvested).
	now := a.now()
	for paneID, frame := range a.rt.live.frames {
		if len(frame.Lines) == 0 {
			continue
		}
		idx.mu.RLock()
		lastRev, lastAt := idx.screenRevs[paneID], idx.screenHarvestAt[paneID]
		idx.mu.RUnlock()
		if (frame.Revision > 0 && lastRev == frame.Revision) || (a.opts.Live && !lastAt.IsZero() && now.Sub(lastAt) < liveScreenHarvestInterval) {
			continue
		}
		if pane, err := a.Store.Get(core.Ref{Kind: data.KindPane, ID: paneID}); err == nil {
			a.harvestScreenLines(*pane, frame.Lines, frame.Cols, frame.Revision)
		}
	}
}

// syncStoredContext harvests the stored pages and documents that changed
// since they were last read (one pass; idx.syncing guards it). It runs on
// the UI goroutine or, in a live TUI with context.syncInBackground, off it:
// it reads the store and the index only, like a live screen harvest.
func (a *App) syncStoredContext(idx *ContextController, showArchived bool, opts contextitems.Options) {
	// 1. Agent response / UI pages.
	if pages, err := a.Store.Query(data.Query{Kind: data.KindPage, IncludeArchived: showArchived}); err == nil {
		for _, page := range pages.Items {
			a.syncStoredPage(idx, page, opts)
		}
	}
	// 2. Documents with filePath / path.
	if docs, err := a.Store.Query(data.Query{Kind: data.KindDocument, IncludeArchived: showArchived}); err == nil {
		for _, doc := range docs.Items {
			a.syncStoredDocument(idx, doc)
		}
	}
	postRev := a.storeRev()
	idx.mu.Lock()
	idx.syncRev, idx.syncShowArch, idx.syncedStored, idx.syncing = postRev, showArchived, true, false
	idx.mu.Unlock()
}

// storedRevSeen reports whether revs already holds rev for id.
func storedRevSeen(idx *ContextController, revs map[string]int64, id string, rev int64) bool {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	seen, ok := revs[id]
	return ok && seen == rev
}

// markStoredRev records that id was harvested at rev.
func markStoredRev(idx *ContextController, revs map[string]int64, id string, rev int64) {
	idx.mu.Lock()
	revs[id] = rev
	idx.mu.Unlock()
}

// storedTaskProject is the root project of rec's task, or unassigned when
// it has none.
func (a *App) storedTaskProject(rec data.Record, unassigned string) (string, string) {
	taskRef, hasTask := rec.RefField("task")
	if !hasTask {
		return "", unassigned
	}
	task, err := a.Store.Get(taskRef)
	if err != nil {
		return "", unassigned
	}
	title, root := a.resolveTaskRoot(*task)
	return root.ID, title
}

// syncStoredPage harvests one agent response or UI page when it changed
// since it was last read.
func (a *App) syncStoredPage(idx *ContextController, page data.Record, opts contextitems.Options) {
	if storedRevSeen(idx, idx.pageRevs, page.ID, page.ChangeSetNumber) {
		return
	}
	var sb strings.Builder
	if root, err := mcpui.PageRoot(page); err == nil {
		collectViewNodeText(&root, &sb)
	}
	var pane *data.Record
	if paneRef, hasPane := page.RefField("pane"); hasPane {
		if rec, err := a.Store.Get(paneRef); err == nil {
			pane = rec
		}
	}
	projID, projTitle := "", ""
	if pane == nil {
		projID, projTitle = a.storedTaskProject(page, "")
	}
	if text := sb.String(); text != "" {
		a.indexContextItems(pane, projID, projTitle, contextitems.Extract(text, opts), sightingScope{of: page.Ref(), replace: true, from: page.Ref()})
	}
	markStoredRev(idx, idx.pageRevs, page.ID, page.ChangeSetNumber)
}

// syncStoredDocument harvests one document's file path when it changed
// since it was last read; a document a tool hook registered is skipped.
func (a *App) syncStoredDocument(idx *ContextController, doc data.Record) {
	if doc.Text("source") == data.DocumentSourceTool {
		return // The file was registered as a document by a tool hook.
	}
	if storedRevSeen(idx, idx.docRevs, doc.ID, doc.ChangeSetNumber) {
		return
	}
	fp := strings.TrimSpace(doc.Text("filePath"))
	if fp == "" {
		fp = strings.TrimSpace(doc.Text("path"))
	}
	if fp != "" {
		projID, projTitle := a.storedTaskProject(doc, unassignedProjectLabel)
		a.indexContextItems(nil, projID, projTitle, []contextitems.Item{{
			Kind: contextitems.KindFile, Value: fp, Path: fp,
			Label: views.Title(a.schema(data.KindDocument), doc), Source: contextitems.SourceCreatedFile,
		}}, sightingScope{of: doc.Ref(), replace: true, from: doc.Ref()})
	}
	markStoredRev(idx, idx.docRevs, doc.ID, doc.ChangeSetNumber)
}

func (a *App) resolveTaskRoot(task data.Record) (string, core.Ref) {
	cur := &task
	seen := map[string]bool{cur.ID: true}
	for range 32 {
		parentRef, hasParent := cur.RefField("parent")
		if !hasParent || parentRef.Kind != data.KindTask || parentRef.ID == "" || seen[parentRef.ID] {
			break
		}
		parent, err := a.Store.Get(parentRef)
		if err != nil || parent == nil {
			break
		}
		seen[parent.ID] = true
		cur = parent
	}
	return views.Title(a.schema(data.KindTask), *cur), cur.Ref()
}

func (a *App) paneContextItems(paneID string) []CollectedContextItem {
	a.syncContextItems()
	idx := a.ensureContextIndex()
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	var out []CollectedContextItem
	for _, it := range idx.items {
		if it.PaneID == paneID {
			cp := *it
			cp.Starred = idx.starred[cp.CanonKey]
			out = append(out, cp)
		}
	}
	a.sortCollectedContext(out)
	return out
}

func (a *App) projectContextItems(groupName string, projRef *core.Ref, paneSet map[string]bool) []CollectedContextItem {
	a.syncContextItems()
	idx := a.ensureContextIndex()
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	byCanon := map[string]CollectedContextItem{}
	for _, it := range idx.items {
		if !((it.PaneID != "" && paneSet[it.PaneID]) || (projRef != nil && it.ProjectID == projRef.ID) || (projRef == nil && it.Project == groupName)) {
			continue
		}
		cp := *it
		cp.Starred = cp.Starred || idx.starred[cp.CanonKey]
		mergeCollectedByCanon(byCanon, cp)
	}
	out := make([]CollectedContextItem, 0, len(byCanon))
	for _, it := range byCanon {
		out = append(out, it)
	}
	a.sortCollectedContext(out)
	return out
}

func (a *App) allContextItems() []CollectedContextItem {
	a.syncContextItems()
	idx := a.ensureContextIndex()
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	byCanon := map[string]CollectedContextItem{}
	for _, it := range idx.items {
		cp := *it
		cp.Starred = cp.Starred || idx.starred[cp.CanonKey]
		mergeCollectedByCanon(byCanon, cp)
	}
	out := make([]CollectedContextItem, 0, len(byCanon))
	for _, it := range byCanon {
		out = append(out, it)
	}
	a.sortCollectedContext(out)
	return out
}

func (a *App) isContextStarred(canon string) bool {
	if canon == "" || a == nil || a.ctx == nil {
		return false
	}
	a.ctx.mu.RLock()
	defer a.ctx.mu.RUnlock()
	return a.ctx.starred[canon]
}

func (a *App) setContextStar(itemCanon, kind, value string, next bool) bool {
	idx := a.ensureContextIndex()
	computed := a.contextCanonKey(kind, value)
	if itemCanon == "" {
		itemCanon = computed
	}
	if itemCanon == "" && computed == "" {
		return false
	}
	idx.mu.Lock()
	defer idx.mu.Unlock()
	keys := []string{}
	if itemCanon != "" {
		keys = append(keys, itemCanon)
	}
	if computed != "" && computed != itemCanon {
		keys = append(keys, computed)
	}
	for _, k := range keys {
		if next {
			idx.starred[k] = true
		} else {
			delete(idx.starred, k)
		}
	}
	for _, it := range idx.items {
		itComputed := a.contextCanonKey(it.Kind, it.Value)
		for _, k := range keys {
			if it.CanonKey == k || (itComputed != "" && itComputed == k) {
				it.Starred = next
				break
			}
		}
	}
	idx.gen++
	return next
}

func (a *App) toggleContextStar(kind, value string) bool {
	idx := a.ensureContextIndex()
	canon := a.contextCanonKey(kind, value)
	if canon == "" {
		return false
	}
	idx.mu.RLock()
	cur := idx.starred[canon]
	idx.mu.RUnlock()
	return a.setContextStar(canon, kind, value, !cur)
}

// contextTargetPath converts a harvested context item value into the path or
// URL understood by handlers.Registry. Code snippets have no filesystem path
// or URL and return "".
func contextTargetPath(kind, value string, pane *data.Record) string {
	if kind == contextitems.KindCode {
		return ""
	}
	val := strings.TrimSpace(value)
	switch kind {
	case contextitems.KindPR:
		// owner/repo#123 -> https://github.com/owner/repo/pull/123
		if repo, num, ok := strings.Cut(val, "#"); ok && repo != "" && num != "" {
			return "https://github.com/" + repo + "/pull/" + num
		}
		return val
	case contextitems.KindURL, contextitems.KindOSC8:
		return val
	default:
		if handlers.IsURL(val) {
			return val
		}
		// A local path of any kind (file, image, dir, a user's kind): its
		// :line:col dropped, a relative one under the pane's directory.
		base, _, _ := splitContextFileLoc(val)
		p := cleanLocalTargetPath(base)
		if !filepath.IsAbs(p) && pane != nil {
			if cwd := expandHome(pane.Text("cwd")); cwd != "" {
				p = filepath.Join(cwd, p)
			}
		}
		return p
	}
}

func (a *App) openCodeContext(s core.State, title, code, language string, from *core.Ref) core.StepResult {
	if strings.TrimSpace(code) == "" {
		a.say("empty code snippet")
		return core.Next(s)
	}
	if strings.TrimSpace(title) == "" {
		title = data.CodeContextTitle(code, language)
	}
	return core.Next(a.openReader(s, openTarget{
		title: title,
		body:  data.FormatCodeMarkdownBlock(code, language),
		from:  from,
	}))
}

func (a *App) openCollectedContextItem(s core.State, it CollectedContextItem, pane *data.Record) core.StepResult {
	var from *core.Ref
	if it.RecordID != "" {
		r := core.Ref{Kind: data.KindContext, ID: it.RecordID}
		from = &r
	} else if pane != nil {
		r := pane.Ref()
		from = &r
	}
	if lang, ok := a.contextInline(it.Kind, it.Language); ok {
		return a.openCodeContext(s, it.Label, it.Value, lang, from)
	}
	if it.RecordID != "" {
		line := ""
		if it.Line > 0 {
			line = fmt.Sprint(it.Line)
		}
		if verb, args := a.contextKindVerb(it.Kind, it.Value, contextTargetPath(it.Kind, it.Value, pane), line, *from); verb != "" {
			return core.Next(a.dispatchVerb(s, verb, args, from))
		}
	}
	return a.openContextValue(s, it.Kind, it.Value, pane)
}

// systemOpenTarget opens target directly via the OS opener (`open` on macOS,
// `xdg-open` elsewhere).
func (a *App) systemOpenTarget(s core.State, target string) core.StepResult {
	target = strings.TrimSpace(target)
	if target == "" {
		a.say("empty context target")
		return core.Next(s)
	}
	return core.Next(a.startShell(s, "open "+target, systemOpener()+" "+handlers.Quote(target), ""))
}

// revealContextValue reveals a local path in the OS file manager (`open -R` on
// macOS, opening the parent directory elsewhere), falling back to opening URLs.
// A kind whose row shows its value (code, errors) opens inline in the reader
// instead of calling the OS opener.
func (a *App) revealContextValue(s core.State, kind, value string, pane *data.Record) core.StepResult {
	if lang, ok := a.contextInline(kind, ""); ok {
		var from *core.Ref
		if pane != nil {
			r := pane.Ref()
			from = &r
		}
		return a.openCodeContext(s, "", value, lang, from)
	}
	target := contextTargetPath(kind, value, pane)
	if target == "" {
		a.say("empty context target")
		return core.Next(s)
	}
	if handlers.IsURL(target) {
		return a.systemOpenTarget(s, target)
	}
	cmd := systemOpener() + " " + handlers.Quote(filepath.Dir(target))
	if runtime.GOOS == "darwin" {
		cmd = "open -R " + handlers.Quote(target)
	}
	return core.Next(a.startShell(s, "reveal "+target, cmd, ""))
}

// openContextValue opens a context item target through App.Handlers, falling
// back to the OS opener when no explicit handler rule matches. A kind whose
// row shows its value (code, errors) opens inline in the built-in reader.
func (a *App) openContextValue(s core.State, kind, value string, pane *data.Record) core.StepResult {
	if lang, ok := a.contextInline(kind, ""); ok {
		var from *core.Ref
		if pane != nil {
			r := pane.Ref()
			from = &r
		}
		return a.openCodeContext(s, "", value, lang, from)
	}
	target := contextTargetPath(kind, value, pane)
	if target == "" {
		a.say("empty context target")
		return core.Next(s)
	}
	rules := a.cfg.Handlers.Match(target)
	if len(rules) == 0 {
		return a.systemOpenTarget(s, target)
	}
	var from *core.Ref
	if pane != nil {
		r := pane.Ref()
		from = &r
	}
	return core.Next(a.runHandler(s, rules[0], openTarget{
		path:  target,
		title: value,
		from:  from,
		rules: rules,
	}))
}

// attachContextItem attaches item to target via data.RelContext.
func (a *App) attachContextItem(s core.State, item CollectedContextItem, target *core.Ref) core.State {
	if target == nil || target.ID == "" {
		a.say("no focused task or pane to attach context to")
		return s
	}
	ctxRef := core.Ref{Kind: "context." + item.Kind, ID: item.Value}
	meta := map[string]any{"kind": item.Kind, "source": item.Source}
	if item.Label != "" {
		meta["label"] = item.Label
	}
	_, cs, err := a.Store.Relate(data.RelateInput{
		From: *target,
		Kind: data.RelContext,
		To:   ctxRef,
		Meta: meta,
	}, User)
	a.wrote(fmt.Sprintf("attached %s to %s", clip(item.Value, 36), a.title(*target)), cs, err)
	return s
}

// contextPick opens the searchable Context Picker over all collected context
// items (enter opens via handlers, y yanks, a attaches via RelContext).
func (a *App) contextPick(s core.State, c core.Command) core.StepResult {
	all := a.allContextItems()
	var target *core.Ref
	if ref, ok := a.subject(s, c); ok {
		r := ref
		target = &r
	} else if _, projRef, onProj := a.selectedRailProject(); onProj && projRef != nil {
		r := *projRef
		target = &r
	} else if pane, ok := a.SelectedPane(); ok {
		r := pane.Ref()
		target = &r
	}
	if len(all) == 0 {
		a.say("no context items collected yet")
		return core.Next(s)
	}
	items := make([]picker.Item, len(all))
	for i, it := range all {
		title := it.Value
		if it.Kind == contextitems.KindCode {
			title = strings.TrimSpace(it.Label)
			if title == "" {
				title = data.CodeContextTitle(it.Value, it.Language)
			}
			title = singleLineContextText(title)
		}
		var subParts []string
		for _, s := range []string{it.Label, it.PaneTitle, it.Project} {
			s = singleLineContextText(s)
			if s != "" && s != title && s != it.Value {
				subParts = append(subParts, s)
			}
		}
		badges := append([]ui.Badge{{Text: it.Kind, Tone: "accent"}}, a.occurrenceBadges(it)...)
		if it.Language != "" {
			badges = append(badges, ui.Badge{Text: it.Language, Tone: "info"})
		}
		if it.Source != "" {
			badges = append(badges, ui.Badge{Text: it.Source, Tone: "muted"})
		}
		if it.Starred {
			badges = append(badges, ui.Badge{Text: "★", Tone: "warning"})
		}
		items[i] = picker.Item{
			ID: it.Key, Title: title, Subtitle: strings.Join(subParts, " · "), Badges: badges,
			Keywords: []string{it.Kind, it.Language, it.Source, it.PaneTitle, it.Project, it.Label, it.Path, it.Value}, Data: it,
		}
	}
	pm := picker.New("Context Items", items)
	pm.Placeholder = "search URLs, files, PRs, code · enter open · y yank · a attach"
	m := a.newPickerModal(pm, modal.PickerOptions{
		ID:       "context",
		PageSize: 10,
		OnConfirm: func(picked picker.Item) modal.Result {
			if it, ok := picked.Data.(CollectedContextItem); ok {
				var pane *data.Record
				if it.PaneID != "" {
					if rec, err := a.Store.Get(core.Ref{Kind: data.KindPane, ID: it.PaneID}); err == nil {
						pane = rec
					}
				}
				a.afterModal(func(st core.State) core.State {
					return a.openCollectedContextItem(st, it, pane).State
				})
			}
			return modal.Result{Handled: true, Close: true, CloseReason: modal.CloseSubmit}
		},
		OnCommand: func(p *picker.Model, cmd core.Command) (modal.Result, bool) {
			if cmd.ID != CmdContextYank && cmd.ID != CmdContextAttach {
				return modal.Result{}, false
			}
			picked, ok := p.Focused()
			if !ok {
				return modal.Result{Handled: true, Status: "no context item matches", SetStatus: true}, true
			}
			it, ok := picked.Data.(CollectedContextItem)
			if !ok {
				return modal.Result{Handled: true}, true
			}
			switch cmd.ID {
			case CmdContextYank:
				a.yank(it.Value, it.Kind)
				return modal.Result{Handled: true, Close: true, CloseReason: modal.CloseSubmit}, true
			case CmdContextAttach:
				tgt := target
				if tgt == nil && it.PaneID != "" {
					r := core.Ref{Kind: data.KindPane, ID: it.PaneID}
					tgt = &r
				}
				a.afterModal(func(st core.State) core.State {
					return a.attachContextItem(st, it, tgt)
				})
				return modal.Result{Handled: true, Close: true, CloseReason: modal.CloseSubmit}, true
			}
			return modal.Result{}, false
		},
	})
	return core.Next(a.pushModal(s, m))
}
