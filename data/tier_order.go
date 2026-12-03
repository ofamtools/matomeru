package data

import (
	"slices"

	"ofam.dev/ochazuke/core"
)

// TierOf is the index of the first of tiers that in reports a record is in,
// or len(tiers) when it is in none. A tier is a name the caller resolves: a
// flag (RowFlags.Has) or a value of one of the record's enum properties.
func TierOf(tiers []string, in func(tier string) bool) int {
	for i, tier := range tiers {
		if in(tier) {
			return i
		}
	}
	return len(tiers)
}

// TierRanks ranks each of recs by rank. With parentField set, a record also
// ranks as well as its best descendant among recs, so a parent rises with a
// child that ranks higher and the child, drawn under its parent, rises with
// it instead of being buried below a lower tier.
func TierRanks(recs []Record, parentField string, rank func(Record) int) map[core.Ref]int {
	ranks := make(map[core.Ref]int, len(recs))
	for _, rec := range recs {
		ranks[rec.Ref()] = rank(rec)
	}
	if parentField == "" {
		return ranks
	}
	parentOf := make(map[core.Ref]core.Ref, len(recs))
	for _, rec := range recs {
		if parent, ok := rec.RefField(parentField); ok && parent != rec.Ref() {
			if _, known := ranks[parent]; known {
				parentOf[rec.Ref()] = parent
			}
		}
	}
	own := make(map[core.Ref]int, len(ranks))
	for ref, r := range ranks {
		own[ref] = r
	}
	for ref, r := range own {
		seen := map[core.Ref]bool{ref: true}
		for parent, ok := parentOf[ref]; ok && !seen[parent]; parent, ok = parentOf[parent] {
			seen[parent] = true
			ranks[parent] = min(ranks[parent], r)
		}
	}
	return ranks
}

// OrderByRanks returns recs stably ordered by ranks (lower first): records of
// one rank keep the order they came in. recs itself is never reordered: it
// is returned as it is when already in order, else a sorted copy.
func OrderByRanks(recs []Record, ranks map[core.Ref]int) []Record {
	byRank := func(x, y Record) int { return ranks[x.Ref()] - ranks[y.Ref()] }
	if slices.IsSortedFunc(recs, byRank) {
		return recs
	}
	out := slices.Clone(recs)
	slices.SortStableFunc(out, byRank)
	return out
}
