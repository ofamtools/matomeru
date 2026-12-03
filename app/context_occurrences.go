package app

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"ofam.dev/matomeru/contextitems"
	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/panesearch"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/table"
)

// Context occurrences: how often each context item is seen. Every capture
// (indexContextSightings) counts a sighting of each item it finds; a capture
// scope (a pane's screen, a response page, a document) counts an item again
// only when it reappears there, so a URL that stays on screen across
// redraws is one sighting, and a URL that scrolls away and comes back is
// two. A prompt has no scope: every prompt that names an item counts.

// sightingScope names where a capture looked: the record whose text it read
// (a pane's screen, a response page, a document). The zero scope counts
// every item of the capture; otherwise an item counts only when the scope's
// previous capture did not hold it. Replace says the capture saw the whole
// scope (a screen harvest, a page re-read), so items it lacks have left;
// otherwise (hint matches on part of a screen) items are added to what the
// scope holds.
type sightingScope struct {
	of      core.Ref
	replace bool
}

func screenSighting(pane data.Record, whole bool) sightingScope {
	return sightingScope{of: pane.Ref(), replace: whole}
}

// countSightings returns, of the canonKeys one capture found (in order),
// those that are a new sighting, and updates the scope's held set. The
// caller holds idx.mu.
func (idx *ContextController) countSightings(sc sightingScope, canons []string) map[string]bool {
	counted := make(map[string]bool, len(canons))
	if sc.of == (core.Ref{}) {
		for _, c := range canons {
			counted[c] = true
		}
		return counted
	}
	if idx.sightings == nil {
		idx.sightings = map[core.Ref]map[string]bool{}
	}
	prev, seen := idx.sightings[sc.of]
	next := make(map[string]bool, len(canons)+len(prev))
	if !sc.replace {
		for c := range prev {
			next[c] = true
		}
	}
	for _, c := range canons {
		// The first capture of a scope in a session (a page or document
		// read again at start) is the baseline, not a sighting: what it
		// holds was counted when it first appeared. Items with no record
		// yet are still recorded (at one sighting) by the caller.
		if seen && !prev[c] {
			counted[c] = true
		}
		next[c] = true
	}
	idx.sightings[sc.of] = next
	return counted
}

// emptySighting records a capture that found nothing: a whole-scope
// capture empties the scope, so its items count again when they reappear.
func (idx *ContextController) emptySighting(sc sightingScope) {
	idx.mu.Lock()
	idx.countSightings(sc, nil)
	idx.mu.Unlock()
}

// sightOccurrence counts one more sighting of an indexed item at now and
// returns the patch that writes it, when the item has a record.
func sightOccurrence(cur *CollectedContextItem, now time.Time) (data.PatchInput, bool) {
	cur.Occurrences = max(cur.Occurrences, 1) + 1
	cur.LastSeenAt = now
	fields := map[string]any{
		data.ContextOccurrencesField: cur.Occurrences,
		data.ContextLastSeenField:    now.UTC().Format(data.TimeFormat),
	}
	if cur.FirstSeenAt.IsZero() {
		cur.FirstSeenAt = now
		fields[data.ContextFirstSeenField] = fields[data.ContextLastSeenField]
	}
	if cur.RecordID == "" {
		return data.PatchInput{}, false
	}
	return data.PatchInput{Ref: core.Ref{Kind: data.KindContext, ID: cur.RecordID}, Fields: fields}, true
}

// SetContextSightingFlushSeconds is how long sighting counts wait in memory
// before they are written: all the sightings of that window go to the store
// as one change set. 0 writes each capture's sightings at once.
const SetContextSightingFlushSeconds = "context.sightingFlushSeconds"

const defaultSightingFlushSeconds = 60

// writeSightings queues the sighting patches of one capture and writes what
// is queued as one change set when the flush window ends (at once when the
// window is 0 or the app is not live). The index holds the new counts
// already, so lists built from it show them before the write.
func (a *App) writeSightings(idx *ContextController, patches []data.PatchInput) {
	if a.Store == nil || len(patches) == 0 {
		return
	}
	window := time.Duration(a.cfg.Settings.Int(SetContextSightingFlushSeconds, defaultSightingFlushSeconds)) * time.Second
	idx.mu.Lock()
	if idx.pending == nil {
		idx.pending = map[core.Ref]data.PatchInput{}
	}
	for _, p := range patches {
		queueSighting(idx.pending, p)
	}
	now := !a.opts.Live || window <= 0
	if !now && idx.pendingTimer == nil {
		idx.pendingTimer = time.AfterFunc(window, func() { a.flushSightings(idx) })
	}
	idx.mu.Unlock()
	if now {
		a.flushSightings(idx)
	}
}

// queueSighting merges one sighting patch into pending. A reload of the
// index from the store while counts wait there starts from the stored
// (lower) count, so the higher count is kept.
func queueSighting(pending map[core.Ref]data.PatchInput, p data.PatchInput) {
	prev, ok := pending[p.Ref]
	if !ok {
		pending[p.Ref] = data.PatchInput{Ref: p.Ref, Fields: maps.Clone(p.Fields)}
		return
	}
	kept, _ := prev.Fields[data.ContextOccurrencesField].(int)
	maps.Copy(prev.Fields, p.Fields)
	if n, _ := p.Fields[data.ContextOccurrencesField].(int); kept > n {
		prev.Fields[data.ContextOccurrencesField] = kept
	}
}

// flushSightings writes the queued sighting patches as one change set.
func (a *App) flushSightings(idx *ContextController) {
	if a.Store == nil || idx == nil {
		return
	}
	idx.mu.Lock()
	if idx.pendingTimer != nil {
		idx.pendingTimer.Stop()
		idx.pendingTimer = nil
	}
	pending := idx.pending
	idx.pending = nil
	idx.mu.Unlock()
	if len(pending) == 0 {
		return
	}
	patches := make([]data.PatchInput, 0, len(pending))
	for _, ref := range slices.SortedFunc(maps.Keys(pending), func(x, y core.Ref) int { return strings.Compare(x.ID, y.ID) }) {
		patches = append(patches, pending[ref])
	}
	beforeRev := a.storeRev()
	if _, err := a.Store.PatchMany(patches, "context.sighting", fmt.Sprintf("count %d context sightings", len(patches)), contextHarvestActor); err != nil {
		return
	}
	afterRev := a.storeRev()
	idx.mu.Lock()
	// The index already holds what was written: skip re-reading it.
	if idx.loadedStored && idx.storedRev == beforeRev && afterRev == beforeRev+1 {
		idx.storedRev = afterRev
	}
	idx.compLoaded = false
	idx.gen++
	idx.mu.Unlock()
}

// sightingFields are the sighting fields a newly recorded item starts with.
func sightingFields(now time.Time) map[string]any {
	stamp := now.UTC().Format(data.TimeFormat)
	return map[string]any{data.ContextOccurrencesField: 1, data.ContextFirstSeenField: stamp, data.ContextLastSeenField: stamp}
}

// syncStoreOrderings hands the "<kind>.sort" setting of every noun that
// declares orderings to the store, which orders those nouns' lists by it.
func (a *App) syncStoreOrderings() {
	if a.Store == nil || a.Store.Registry() == nil {
		return
	}
	choices, before, after := map[string]string{}, map[string]string{}, map[string]string{}
	for _, schema := range a.Store.Registry().List() {
		if len(schema.Orderings) == 0 {
			continue
		}
		before[schema.Kind] = a.Store.OrderingName(schema.Kind)
		if v := a.cfg.Settings.String(data.OrderingSettingKey(schema.Kind), ""); v != "" {
			choices[schema.Kind] = v
		}
	}
	a.Store.SetOrderingChoices(choices)
	for kind := range before {
		after[kind] = a.Store.OrderingName(kind)
	}
	if !maps.Equal(before, after) && a.ctx != nil {
		// Lists built from the context index re-sort on its next generation.
		a.ctx.mu.Lock()
		a.ctx.gen++
		a.ctx.mu.Unlock()
	}
}

// backfillContextOccurrences gives the context records made before sighting
// counts their counts, once, in the background of a live session (the
// backfill writes only missing fields, so later starts write nothing).
func (a *App) backfillContextOccurrences() {
	if a.Store == nil || !a.opts.Live {
		return
	}
	a.background(func(context.Context) func(core.State) core.State {
		if rep, err := a.Store.BackfillContextOccurrences(false, contextHarvestActor); err == nil && rep.Updated > 0 {
			a.invalidateContextIndex()
		}
		return nil
	})
}

// orderedContextRecord is the record shape an indexed item is ordered by:
// the fields the context orderings read (data/nouns/context.json).
func (it CollectedContextItem) orderedContextRecord() data.Record {
	title := it.Label
	if title == "" {
		title = it.Value
	}
	fields := map[string]any{
		"title": title, "value": it.Value, "canonKey": it.CanonKey,
		"official": it.Official, "pinned": it.Pinned,
		data.ContextOccurrencesField: max(it.Occurrences, 1),
	}
	if !it.LastSeenAt.IsZero() {
		fields[data.ContextLastSeenField] = it.LastSeenAt.UTC().Format(data.TimeFormat)
	} else if !it.SeenAt.IsZero() {
		fields[data.ContextLastSeenField] = it.SeenAt.UTC().Format(data.TimeFormat)
	}
	rec := data.Record{Kind: data.KindContext, ID: it.RecordID, Fields: fields, UpdatedAt: it.SeenAt, StarStatus: data.StarUnstarred}
	if it.Starred {
		rec.StarStatus = data.StarStarred
	}
	return rec
}

// sortCollectedContext orders indexed context items by the context ordering
// the context.sort setting picks (Store.OrderPermutation), and fills each
// item's Total: its sightings across every pane.
func (a *App) sortCollectedContext(items []CollectedContextItem) {
	if a == nil || a.Store == nil || len(items) == 0 {
		return
	}
	recs := make([]data.Record, len(items))
	keys := make([]string, len(items))
	for i, it := range items {
		recs[i], keys[i] = it.orderedContextRecord(), it.CanonKey
	}
	if totals, err := a.Store.SumFieldBy(data.KindContext, data.ContextOccurrencesField, "canonKey", keys); err == nil {
		for i := range items {
			items[i].Total = max(int(totals[keys[i]]), items[i].Occurrences, 1)
		}
	}
	_, ordering := a.Store.CurrentOrdering(data.KindContext)
	perm, err := a.Store.OrderPermutation(data.KindContext, ordering, recs)
	if err != nil || perm == nil {
		return
	}
	sorted := make([]CollectedContextItem, len(items))
	for i, j := range perm {
		sorted[i] = items[j]
	}
	copy(items, sorted)
}

// occurrenceBadgeText is how a row shows an item's sightings: "×12".
func occurrenceBadgeText(n int) string {
	return fmt.Sprintf("×%d", max(n, 1))
}

// contextOrderingName is the ordering context lists follow now (a cache key).
func (a *App) contextOrderingName() string {
	if a == nil || a.Store == nil {
		return ""
	}
	return a.Store.OrderingName(data.KindContext)
}

// orderTableRecords orders a table's records by the ordering its noun
// follows now (a noun without orderings keeps them as they are).
func (a *App) orderTableRecords(kind string, items []data.Record) {
	if err := a.Store.OrderRecords(kind, items); err != nil {
		a.fail("order "+kind, err)
	}
}

// contextCapture is one extracted item with its canonKey.
type contextCapture struct {
	it    contextitems.Item
	canon string
}

// contextCaptures readies extracted items for the index: code items only
// while code extraction is on, with secrets masked and a title; items
// without a canonKey are dropped.
func (a *App) contextCaptures(extracted []contextitems.Item) ([]contextCapture, []string) {
	allowCode := a.extractCodeBlocksEnabled()
	captured := make([]contextCapture, 0, len(extracted))
	canons := make([]string, 0, len(extracted))
	for _, it := range extracted {
		if it.Kind == contextitems.KindCode {
			if !allowCode {
				continue
			}
			it.Value = panesearch.MaskSecrets(it.Value)
			if strings.TrimSpace(it.Label) == "" {
				it.Label = data.CodeContextTitle(it.Value, it.Language)
			}
		}
		canon := contextCanonKey(it.Kind, it.Value)
		if canon == "" {
			continue
		}
		captured = append(captured, contextCapture{it: it, canon: canon})
		canons = append(canons, canon)
	}
	return captured, canons
}

// SetContextShowOccurrences shows each context item's sightings ("×12"):
// the Seen column of the Portal's context tables and a badge in the
// context picker.
const SetContextShowOccurrences = "context.showOccurrences"

// projectContextColumns are the Portal context tables' columns, with Seen
// while context.showOccurrences is on.
func (a *App) projectContextColumns() []table.Column {
	if !a.settingBool(SetContextShowOccurrences) {
		return projectContextColumns
	}
	return append(slices.Clone(projectContextColumns), table.Column{Key: "occurrences", Title: "Seen", Width: 4})
}

// occurrenceBadges is the picker badge of an item's sightings, while
// context.showOccurrences is on.
func (a *App) occurrenceBadges(it CollectedContextItem) []ui.Badge {
	if !a.settingBool(SetContextShowOccurrences) {
		return nil
	}
	return []ui.Badge{{Text: occurrenceBadgeText(max(it.Total, it.Occurrences)), Tone: "muted"}}
}
