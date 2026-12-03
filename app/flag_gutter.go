package app

import (
	"slices"
	"strings"
	"sync"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/picker"
	"ofam.dev/ochazuke/widgets/table"
)

// The left flag gutter (views/flag_gutter.go) draws a listed record's
// starred, pinned and archived flags in fixed columns on every row that
// shows a record. The app supplies what a row cannot read off its record:
// the settings that choose the columns, and the pins, which the store keeps
// as relations from the workspace (plus the focus config's pinned project).

// flagGutterCache holds, per store revision, the refs the workspace pins and
// the flags of the records rows have asked about by ref.
type flagGutterCache struct {
	mu     sync.Mutex
	rev    int64
	key    string
	pinned map[core.Ref]bool
	byRef  map[core.Ref]views.RowFlags
}

// flagGutterColumns are the flag gutter's columns (ui.flagGutterColumns):
// the names that are flag columns, in order, each once. Empty draws no
// gutter.
func (a *App) flagGutterColumns() []string {
	text := strings.Join(data.FlagGutterColumnNames(), ",")
	if a != nil && a.cfg != nil && a.cfg.Settings != nil {
		text = a.cfg.Settings.String(SetFlagGutterColumns, text)
	}
	var cols []string
	for _, name := range strings.Split(text, ",") {
		if name = strings.TrimSpace(name); data.IsFlagGutterColumn(name) && !slices.Contains(cols, name) {
			cols = append(cols, name)
		}
	}
	return cols
}

// flagCache is the cache at the current store revision, emptied when the
// store or the pinned project moved.
func (a *App) flagCache() *flagGutterCache {
	c := &flagGutterCache{}
	if a.nav != nil {
		c = &a.nav.flags
	}
	rev := a.storeRev()
	key := ""
	if a.focus != nil {
		key = strings.TrimSpace(a.focus.cfg.PinnedProjectID)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pinned == nil || c.rev != rev || c.key != key {
		c.rev, c.key, c.byRef = rev, key, map[core.Ref]views.RowFlags{}
		c.pinned = map[core.Ref]bool{}
		if a.Store != nil {
			if rels, err := a.Store.Related(data.WorkspaceRef, data.RelPinned, data.Outgoing); err == nil {
				for _, rel := range rels {
					c.pinned[rel.To] = true
				}
			}
		}
		if key != "" {
			c.pinned[core.Ref{Kind: data.KindTask, ID: key}] = true
		}
	}
	return c
}

// flagGutterCacheKey is what a memoized row build that draws the gutter
// depends on beyond the store revision: the columns and the pinned project.
func (a *App) flagGutterCacheKey(opts views.StyleOptions) string {
	key := "|flags:" + strings.Join(opts.FlagGutter, ",")
	if a != nil && a.focus != nil {
		key += "|pin:" + strings.TrimSpace(a.focus.cfg.PinnedProjectID)
	}
	return key
}

// flagGutterOf are the gutter columns a view draws under opts: none when
// the gutter is off.
func flagGutterOf(opts views.StyleOptions) []string {
	if !opts.FlagGutterOn() {
		return nil
	}
	return opts.FlagGutter
}

// flagProjectNav fills the flags of every Project Portal nav node that
// stands for a record (in both nav modes) and returns the gutter's columns,
// none when the gutter is off. A by-pane pane section carries its pane's
// flags from where it is built.
func (a *App) flagProjectNav(sections []views.ProjectNavSection) []string {
	opts := a.styleOptions()
	if !opts.FlagGutterOn() {
		return nil
	}
	var walk func(nodes []views.ProjectNavNode)
	walk = func(nodes []views.ProjectNavNode) {
		for i := range nodes {
			if nodes[i].Ref != nil {
				nodes[i].Flags = opts.RefFlags(*nodes[i].Ref)
			}
			walk(nodes[i].Children)
		}
	}
	for i := range sections {
		walk(sections[i].Children)
	}
	return opts.FlagGutter
}

// isPinnedRef reports whether the workspace pins ref: a pin relation, or the
// focus config's pinned project.
func (a *App) isPinnedRef(ref core.Ref) bool {
	if a == nil || a.Store == nil {
		return false
	}
	c := a.flagCache()
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.pinned[core.Ref{Kind: ref.Kind, ID: ref.ID}]
}

// refRowFlags are the flags of the record ref points at; none when it is
// no record.
func (a *App) refRowFlags(ref core.Ref) views.RowFlags {
	if a == nil || a.Store == nil || ref.Kind == "" || ref.ID == "" {
		return views.RowFlags{}
	}
	key := core.Ref{Kind: ref.Kind, ID: ref.ID}
	c := a.flagCache()
	c.mu.Lock()
	if f, ok := c.byRef[key]; ok {
		c.mu.Unlock()
		return f
	}
	pinned := c.pinned[key]
	c.mu.Unlock()
	var f views.RowFlags
	if rec, err := a.Store.Get(key); err == nil && rec != nil {
		f = views.RecordRowFlags(*rec, pinned, a.now())
	} else {
		f.Pinned = pinned
	}
	c.mu.Lock()
	c.byRef[key] = f
	c.mu.Unlock()
	return f
}

// applyTableFlagGutter draws the flag gutter at the left edge of an index
// table, whatever columns the page or the user chose; "index.flagsColumn"
// off drops it, as it drops the flags column.
func (a *App) applyTableFlagGutter(tbl *table.Model, opts views.StyleOptions) {
	if a.cfg.Settings.Bool(SetFlagsColumn, true) {
		views.ApplyFlagGutter(tbl, opts)
	}
}

// withoutFlagsColumn drops a table's own flags column when the flags show in
// the left gutter instead.
func withoutFlagsColumn(cols []table.Column, opts views.StyleOptions) []table.Column {
	if !opts.FlagGutterOn() {
		return cols
	}
	return slices.DeleteFunc(slices.Clone(cols), func(c table.Column) bool { return c.Key == views.FlagsField })
}

// contextItemFlags are a collected context item's flags: its own star and
// pin (the item's, which the context store keeps), and the archive of the
// record it is, when it is one.
func contextItemFlags(it CollectedContextItem, rec data.Record, present bool) views.RowFlags {
	return views.RowFlags{Starred: it.Starred, Pinned: it.Pinned, Archived: present && rec.IsArchived()}
}

// flagPickerItems puts the flag gutter in front of each picker item's title:
// the flags of the record the item points at, blank cells for an item that
// points at none (an overview row), so titles line up. The items' own flag
// badges go when the gutter draws them.
func (a *App) flagPickerItems(items []picker.Item) {
	opts := a.styleOptions()
	if !opts.FlagGutterOn() {
		return
	}
	for i := range items {
		var f views.RowFlags
		if items[i].Ref != nil {
			f = opts.RefFlags(*items[i].Ref)
		}
		items[i].Title = views.FlagGutterPrefix(f, opts) + items[i].Title
		items[i].Badges = views.RowBadges(items[i].Badges, opts)
	}
}

// flagRecordTitle is title led by the flag gutter of the record ref points
// at (a palette entry that stands for a record); title alone with the
// gutter off.
func (a *App) flagRecordTitle(ref core.Ref, title string) string {
	opts := a.styleOptions()
	return views.FlagGutterPrefix(opts.RefFlags(ref), opts) + title
}

// contextItemTier is a context row's tier, status text, row tone and badges.
// Its pinned and starred marks show only when the flag gutter does not
// already show them.
func contextItemTier(it CollectedContextItem, gutter bool) (tier, status, rowTone string, badges []ui.Badge) {
	tier = "Collected"
	switch {
	case it.Official:
		tier, status, rowTone = "★ Official (Auto)", "[official · auto]", "accent"
		badges = append(badges, ui.Badge{Text: "official · auto", Tone: "accent"})
	case it.Pinned && !gutter:
		status = "[pinned]"
		badges = append(badges, ui.Badge{Text: "pinned", Tone: "info"})
	case it.Starred && !gutter:
		status = "★"
	}
	return tier, status, rowTone, badges
}
