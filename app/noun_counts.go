package app

import (
	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/routes"
)

// SetExplorerGnOpens picks what g n opens (the binding rows read it): page,
// the Explorer (the nouns page), or picker, the noun picker modal.
const SetExplorerGnOpens = "explorer.gnOpens"

// SetExplorerCountArchived turns the explorer's archived column on: a noun
// record then carries how many archived records the noun has (one more count
// per noun each time the nouns are listed); off, it carries none.
const SetExplorerCountArchived = "explorer.countArchived"

// nounTally is how many active and archived records a noun has, whatever
// the global archived toggle says: the one count every list of nouns shows
// (the noun picker `g n`, the Pages picker `'`, the Explorer's records and
// archived columns). A sourced noun counts the records of its source; any
// other counts the store's. ok is false for a noun whose own registry is
// being listed (the nouns page counting itself): the caller knows the answer.
func (a *App) nounTally(kind string) (active, archived int, ok bool) {
	if _, src := a.recordSourceFor(kind); src != nil {
		if def, isDef := src.(*definitionSource); isDef {
			n, ok := def.count(kind)
			return n, 0, ok
		}
	}
	if recs, served := a.externalRecordsAll(kind); served {
		for _, rec := range recs {
			if rec.IsArchived() {
				archived++
			} else {
				active++
			}
		}
		return active, archived, true
	}
	count := func(includeArchived bool) int {
		res, err := a.Store.Query(data.Query{Kind: kind, IncludeArchived: includeArchived, Limit: 1})
		if err != nil {
			a.fail("count "+kind, err)
		}
		return res.Total
	}
	active = count(false)
	return active, count(true) - active, true
}

// nounCount is how many records the kind's <scheme> page lists: archived
// ones for archived, else the active ones (index:<kind> lists active records
// only, whatever the global archived toggle says).
func (a *App) nounCount(kind, scheme string) int {
	active, archived, _ := a.nounTally(kind)
	if scheme == routes.ArchivedName {
		return archived
	}
	return active
}

// servedGeneration moves when a sourced noun's records were read again: the
// part of the nouns' stamp that follows served counts. A registry's source
// (every definition source but the nouns' own) is asked for its revision,
// so a registry that follows the screen (nodes, scopes) or the session
// (registers) moves the nouns' counts with it.
func (a *App) servedGeneration() (sum uint64) {
	if a.Store == nil {
		return 0
	}
	own := a.ext.recordSources[definitionSourcePrefix+"nouns"]
	for _, schema := range a.Store.Registry().List() {
		_, src := a.recordSourceFor(schema.Kind)
		switch def, isDef := src.(*definitionSource); {
		case src == nil || src == own:
		case isDef:
			sum += uint64(def.Revision(schema.Kind))
		case a.ext.readCache != nil:
			sum += a.ext.readCache.Generation(schema.Kind)
		}
	}
	return sum
}
