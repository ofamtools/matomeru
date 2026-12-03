package app

import (
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// SetPanesOrder is the tiers the lists of panes draw first, in order
// (defaults/settings/panes.json): the Panes rail, the Project Portal nav's
// Panes section, the portal's Panes section body, its by-pane nav, the
// Project Home panes group and the pane cycle's nav and rail order. An
// empty list keeps each list's own order.
const SetPanesOrder = "panes.order"

// recordInState reports whether rec is in state: a flag its row shows
// (starred, pinned, archived, snoozed; RowFlags.Has), else a value of one of
// the record's enum properties (needs_you, idle, done, exited on a pane).
func (a *App) recordInState(rec data.Record, state string) bool {
	state = strings.TrimSpace(state)
	if state == "" {
		return false
	}
	if set, ok := data.RecordRowFlags(rec, a.isPinnedRef(rec.Ref()), a.now()).Has(state); ok {
		return set
	}
	for _, f := range a.schema(rec.Kind).Fields {
		if len(f.Enum) > 0 && rec.Text(f.Name) == state {
			return true
		}
	}
	return false
}

// orderTiers is the list of tiers setting names.
func (a *App) orderTiers(setting string) []string {
	if a == nil || a.cfg == nil || a.cfg.Settings == nil {
		return nil
	}
	return a.cfg.Settings.Strings(setting, nil)
}

// orderTiersKey is what a memoized list ordered by setting's tiers depends
// on beyond its records.
func (a *App) orderTiersKey(setting string) string {
	return "|tiers:" + strings.Join(a.orderTiers(setting), ",")
}

// tierRanks ranks recs by the tiers setting names, each record as the owner
// sees it now (its live state; effectivePaneRecord), a parent as well as its
// best descendant (the kind's hierarchy). Nil when the setting is empty.
func (a *App) tierRanks(recs []data.Record, setting string) map[core.Ref]int {
	tiers := a.orderTiers(setting)
	if len(tiers) == 0 || len(recs) == 0 {
		return nil
	}
	parentField := ""
	if h := a.schema(recs[0].Kind).EffectiveHierarchy(); h != nil {
		parentField = h.ParentField
	}
	return data.TierRanks(recs, parentField, func(rec data.Record) int {
		live := a.effectivePaneRecord(rec)
		return data.TierOf(tiers, func(tier string) bool { return a.recordInState(live, tier) })
	})
}

// orderByTiers is recs ordered by the tiers setting names: each tier in turn,
// then the records in none, each keeping the order recs has. An empty
// setting returns recs as they are.
func (a *App) orderByTiers(recs []data.Record, setting string) []data.Record {
	ranks := a.tierRanks(recs, setting)
	if ranks == nil {
		return recs
	}
	return data.OrderByRanks(recs, ranks)
}
