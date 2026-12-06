package values

import (
	"maps"
	"strconv"
	"time"
)

// FollowDebounced is the FollowMode of a Region that previews the records
// of the noun its sibling has selected, loading them only once the
// selection has rested.
const FollowDebounced = "debounced"

// EffectPreviewSettle is the Effect asking the host to deliver a
// SettleEvent after the Effect's Delay.
const EffectPreviewSettle = "previewSettle"

// previewState is a debounced follower's preview: what it shows, what it
// is waiting to load, and the first pages it has loaded before.
type previewState struct {
	kind    string               // the noun kind whose records the Nav shows ("" = none)
	pending bool                 // a load of wantKind is waiting on token
	want    string               // the noun kind waiting to load
	count   int                  // how many records want has (already known, cheap)
	token   uint64               // monotonic: the latest request's token
	rev     int64                // the store revision cache was loaded at
	cache   map[string]RecordSet // first pages by noun kind
}

// PreviewKind returns the noun kind whose records this Region shows.
func (r Region) PreviewKind() string { return r.preview.kind }

// CachedPreview returns the first page loaded earlier for kind.
func (r Region) CachedPreview(kind string) (RecordSet, bool) {
	set, ok := r.preview.cache[kind]
	return set, ok
}

// StorePreview keeps set as kind's first page.
func (r Region) StorePreview(kind string, set RecordSet) Region {
	cache := make(map[string]RecordSet, len(r.preview.cache)+1)
	maps.Copy(cache, r.preview.cache)
	cache[kind] = set
	r.preview.cache = cache
	return r
}

// PendingPreview returns the load this Region is waiting on: the noun
// kind, its record count, and the token a SettleEvent must carry.
func (r Region) PendingPreview() (kind string, count int, token uint64, ok bool) {
	if !r.preview.pending {
		return "", 0, 0, false
	}
	return r.preview.want, r.preview.count, r.preview.token, true
}

// RequestPreview marks kind (count records) as waiting to load, under a
// new token that outdates every earlier request. Nothing is shown
// meanwhile.
func (r Region) RequestPreview(kind string, count int) Region {
	r.preview.pending, r.preview.want, r.preview.count = true, kind, count
	r.preview.token++
	r.preview.kind = ""
	r.nav = NewNav(kind, NewRecordSet(nil, nil))
	return r
}

// ShowPreview shows kind's cached first page at once, dropping any pending
// load. It reports false, changing nothing, when kind is not cached.
func (r Region) ShowPreview(kind string) (Region, bool) {
	set, ok := r.preview.cache[kind]
	if !ok {
		return r, false
	}
	r.preview.pending = false
	r.preview.kind = kind
	r.nav = NewNav(kind, set)
	return r, true
}

// SettlePreview completes the pending load of kind with set, caching and
// showing it. A kind or token that is not the pending one is stale: the
// Region is returned unchanged and false.
func (r Region) SettlePreview(kind string, token uint64, set RecordSet) (Region, bool) {
	if !r.preview.pending || r.preview.want != kind || r.preview.token != token {
		return r, false
	}
	return r.StorePreview(kind, set).ShowPreview(kind)
}

// ClearPreview shows nothing and waits on nothing; the cache is kept.
func (r Region) ClearPreview() Region {
	r.preview.pending, r.preview.kind = false, ""
	r.nav = NewNav(r.title, NewRecordSet(nil, nil))
	return r
}

// followPreview brings a debounced follower in line with sel, its
// sibling's selection, without reading any records: a cached first page
// shows at once; any other noun becomes pending and the returned Effect
// asks for a SettleEvent after delay. rev is the store revision; a new one
// empties the cache.
func (r Region) followPreview(sel Record, selected bool, rev int64, delay time.Duration) (Region, *Effect) {
	if !selected {
		return r.ClearPreview(), nil
	}
	if rev != r.preview.rev {
		r.preview.rev, r.preview.cache = rev, nil
		if !r.preview.pending {
			r.preview.kind = ""
		}
	}
	kind := sel.NamedKind()
	if r.preview.pending && r.preview.want == kind || !r.preview.pending && r.preview.kind == kind {
		return r, nil
	}
	if shown, ok := r.ShowPreview(kind); ok {
		return shown, nil
	}
	r = r.RequestPreview(kind, Args(sel.raw).Int("count", 0))
	return r, &Effect{Kind: EffectPreviewSettle, NodeID: r.id, Delay: delay, Token: r.preview.token, Ref: Ref{Kind: kind}}
}

// SyncPreviews brings every debounced follower on the Page in line with
// its sibling's selection (see Region.followPreview).
func (p Page) SyncPreviews(rev int64, delay time.Duration) (Page, []Effect) {
	var effects []Effect
	for _, r := range p.regions {
		if r.followMode != FollowDebounced {
			continue
		}
		src, ok := p.RegionByID(r.follows)
		var sel Record
		if ok {
			sel, ok = src.Selected()
		}
		next, fx := r.followPreview(sel, ok, rev, delay)
		p = p.UpdateRegion(r.id, func(Region) Region { return next })
		if fx != nil {
			effects = append(effects, *fx)
		}
	}
	return p, effects
}

// SyncPreviews syncs the debounced followers of the top layer's Page.
func (s Screen) SyncPreviews(delay time.Duration) (Screen, []Effect) {
	page, effects := s.Top().Page().SyncPreviews(s.storeRev, delay)
	return s.withTop(page), effects
}

// FormatCount writes n with thousands separators (10000 -> "10,000").
func FormatCount(n int) string {
	digits := strconv.Itoa(n)
	sign := ""
	if n < 0 {
		sign, digits = "-", digits[1:]
	}
	out := make([]byte, 0, len(digits)+len(digits)/3)
	for i := range len(digits) {
		if i > 0 && (len(digits)-i)%3 == 0 {
			out = append(out, ',')
		}
		out = append(out, digits[i])
	}
	return sign + string(out)
}
