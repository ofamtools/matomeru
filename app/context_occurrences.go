package app

import (
	"context"
	"fmt"
	"maps"
	"path"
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
	// from is the record whose text the capture read, when it is a prompt
	// or response record (a response page, a document): an occurrence's of.
	from core.Ref
}

func screenSighting(pane data.Record, whole bool) sightingScope {
	return sightingScope{of: pane.Ref(), replace: whole}
}

// countSightings returns, of the canonKeys one capture found (in order),
// those that are a new sighting, and updates the scope's held set. baseline
// says the capture is the scope's first of the session. The caller holds
// idx.mu.
func (idx *ContextController) countSightings(sc sightingScope, canons []string) (counted map[string]bool, baseline bool) {
	counted = make(map[string]bool, len(canons))
	if sc.of == (core.Ref{}) {
		for _, c := range canons {
			counted[c] = true
		}
		return counted, false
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
	return counted, !seen
}

// SetContextDedupeBaseline keeps a scope's first capture of a session (a
// page, document or screen read again after a start) from writing an
// occurrence for a value the store already counted there: one read from the
// same page or document, or seen in the same pane. Off, every start counts
// such values once more (the behaviour before 1.129).
const SetContextDedupeBaseline = "context.dedupeBaselineOccurrences"

// dropCountedBefore removes, from the first sightings of a scope's baseline
// capture, the items the store already counted there: an occurrence read
// from the same record (sc.from), else a seenIn relation to the same pane.
// An item whose record was just made has neither and stays.
func (a *App) dropCountedBefore(first []CollectedContextItem, pane *data.Record, sc sightingScope) []CollectedContextItem {
	if len(first) == 0 || !a.settingBool(SetContextDedupeBaseline) {
		return first
	}
	var before map[string]bool
	var err error
	switch {
	case sc.from != (core.Ref{}):
		before, err = a.Store.OccurrenceContextsOf(sc.from)
	case pane != nil:
		before, err = a.Store.ContextsSeenIn(pane.Ref())
	}
	if err != nil || len(before) == 0 {
		return first
	}
	return slices.DeleteFunc(first, func(it CollectedContextItem) bool { return before[it.RecordID] })
}

// emptySighting records a capture that found nothing: a whole-scope
// capture empties the scope, so its items count again when they reappear.
func (idx *ContextController) emptySighting(sc sightingScope) {
	idx.mu.Lock()
	_, _ = idx.countSightings(sc, nil)
	idx.mu.Unlock()
}

// sight counts one more sighting of an indexed item's value at now, in the
// index (the store's count is the context record's cached tally, which
// recordOccurrences adds to). The caller holds idx.mu.
func (idx *ContextController) sight(cur *CollectedContextItem, now time.Time) {
	if idx.counts == nil {
		idx.counts = map[string]int{}
	}
	n := max(idx.counts[cur.CanonKey], cur.Occurrences, 1) + 1
	idx.counts[cur.CanonKey] = n
	cur.Occurrences = n
	cur.LastSeenAt = now
	if cur.FirstSeenAt.IsZero() {
		cur.FirstSeenAt = now
	}
}

// noteCount keeps the highest count of a value the index has seen. The
// caller holds idx.mu.
func (idx *ContextController) noteCount(canon string, n int) {
	if idx.counts == nil {
		idx.counts = map[string]int{}
	}
	idx.counts[canon] = max(idx.counts[canon], n)
}

// persistNewContext gives each item new to the index its context record:
// the one record of its value when there is one (context is one record per
// value; pane and task say only where it was first seen), else a new record
// with no sightings yet (its first occurrence counts it).
func (a *App) persistNewContext(idx *ContextController, items []CollectedContextItem, pane *data.Record, taskRef *core.Ref) {
	if len(items) == 0 {
		return
	}
	beforeRev := a.storeRev()
	created := 0
	for _, item := range items {
		id, made := a.contextRecordFor(item, pane, taskRef)
		if made {
			created++
		}
		idx.mu.Lock()
		if cur, ok := idx.items[item.Key]; ok && cur.RecordID == "" {
			cur.RecordID = id
		}
		idx.mu.Unlock()
	}
	if created == 0 {
		return
	}
	afterRev := a.storeRev()
	idx.mu.Lock()
	if idx.loadedStored && idx.storedRev == beforeRev && afterRev == beforeRev+int64(created) {
		idx.storedRev = afterRev // the index already holds what was written
	}
	idx.compLoaded = false
	idx.gen++
	idx.mu.Unlock()
}

// contextRecordFor is the ID of item's value's context record, creating it
// when the value has none (made).
func (a *App) contextRecordFor(item CollectedContextItem, pane *data.Record, taskRef *core.Ref) (id string, made bool) {
	if recs, err := a.Store.FindContextByCanonKey(item.CanonKey); err == nil && len(recs) > 0 {
		return recs[0].ID, false
	}
	rec, _, err := a.Store.Create(data.CreateInput{Kind: data.KindContext, Fields: newContextFields(item, pane, taskRef)}, contextHarvestActor)
	if err != nil || rec == nil {
		return "", false
	}
	return rec.ID, true
}

// newContextFields are the fields of a new context record for item.
func newContextFields(item CollectedContextItem, pane *data.Record, taskRef *core.Ref) map[string]any {
	title := strings.TrimSpace(item.Label)
	if title == "" {
		title = item.Value
		if item.Kind == contextitems.KindCode {
			title = data.CodeContextTitle(item.Value, item.Language)
		}
	}
	fields := map[string]any{
		"title": title, "value": item.Value, "contextKind": item.Kind,
		"source": mapContextRecordSource(item.Source), "canonKey": item.CanonKey,
		data.ContextOccurrencesField: 0, // the first occurrence counts it
	}
	optional := map[string]any{"language": item.Language, "line": item.Line, "col": item.Col}
	for k, v := range optional {
		if v != "" && v != 0 {
			fields[k] = v
		}
	}
	if pane != nil {
		fields["pane"] = pane.Ref()
	}
	if taskRef != nil {
		fields["task"] = *taskRef
	}
	return fields
}

// recordOccurrences writes one occurrence record per sighted item (with the
// pane, task and the prompt or response record the capture read), adding to
// each context record's cached tally. It is bookkeeping: no change set, no
// store revision move.
func (a *App) recordOccurrences(idx *ContextController, sighted []CollectedContextItem, pane *data.Record, sc sightingScope) {
	var ins []data.OccurrenceInput
	for _, it := range sighted {
		if it.RecordID == "" {
			continue
		}
		in := data.OccurrenceInput{Context: core.Ref{Kind: data.KindContext, ID: it.RecordID}, Title: it.Value,
			Source: mapContextRecordSource(it.Source), At: it.LastSeenAt, Line: it.Line, Col: it.Col}
		if pane != nil {
			in.Pane = pane.Ref()
		}
		in.Of = sc.from // the response page or document it was read from, if any
		ins = append(ins, in)
	}
	if len(ins) == 0 {
		return
	}
	if err := a.Store.RecordOccurrences(ins); err != nil {
		return
	}
	idx.mu.Lock()
	idx.compLoaded = false
	idx.gen++
	idx.mu.Unlock()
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
// item's Total: its value's sightings (one record per value).
func (a *App) sortCollectedContext(items []CollectedContextItem) {
	if a == nil || a.Store == nil || len(items) == 0 {
		return
	}
	recs := make([]data.Record, len(items))
	for i, it := range items {
		recs[i] = it.orderedContextRecord()
		items[i].Total = max(it.Occurrences, 1) // one record per value: its tally is the total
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
	ignore := a.cfg.Settings.Strings(SetContextIgnoreValues, nil)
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
		canon := it.Canon
		if canon == "" {
			canon = a.contextCanonKey(it.Kind, it.Value)
		}
		if canon == "" || ignoredContextValue(it.Value, ignore) {
			continue
		}
		captured = append(captured, contextCapture{it: it, canon: canon})
		canons = append(canons, canon)
	}
	return captured, canons
}

// SetContextIgnoreValues lists context values a capture leaves out: each
// entry is an exact value or a glob (path.Match: "/dev/*", "~/hub"), so
// trivial values are neither recorded nor counted. Default empty.
const SetContextIgnoreValues = "context.ignoreValues"

// ignoredContextValue reports whether value matches an entry of ignore.
func ignoredContextValue(value string, ignore []string) bool {
	value = strings.TrimSpace(value)
	for _, pat := range ignore {
		if pat == value {
			return true
		}
		if ok, err := path.Match(pat, value); err == nil && ok {
			return true
		}
	}
	return false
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

// SetDatabaseOptimizeOnStart refreshes the store's planner statistics in
// the background of a live session (data.Store.Optimize). Default off: the
// first run on a large store holds the write lock for seconds.
const SetDatabaseOptimizeOnStart = "database.optimizeOnStart"

// optimizeStoreAsync runs Store.Optimize off the UI goroutine, once per
// live start, and reports whether it started.
func (a *App) optimizeStoreAsync() bool {
	if a.Store == nil || !a.opts.Live || !a.settingBoolOr(SetDatabaseOptimizeOnStart, false) {
		return false
	}
	a.background(func(context.Context) func(core.State) core.State {
		_ = a.Store.Optimize()
		return nil
	})
	return true
}
