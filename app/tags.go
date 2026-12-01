package app

import (
	"fmt"
	"slices"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/modal"
	"ofam.dev/ochazuke/widgets/picker"
	"ofam.dev/ochazuke/widgets/table"
)

// Tags are universal: every verb here acts on a record of any noun, and the
// keys that run them are rows of bindings/tags.json.
const (
	CmdRecordTagPick   = "record.tag.pick"
	CmdRecordTag       = "record.tag"
	CmdRecordUntag     = "record.untag"
	CmdRecordTagToggle = "record.tag.toggle"
	CmdTagBrowse       = "tag.browse"

	tagPickerModalID = "record.tag.pick"
	tagBrowseModalID = "tag.browse"

	// tagsCell is the cell every record row carries with its tags.
	tagsCell = "tags"
)

func tagSpecs() []core.CommandSpec {
	params := func(what string) []core.ParamSpec {
		return []core.ParamSpec{
			{Name: "tag", Type: core.ParamString, Required: true, Description: "Tag to " + what + " (several separated by commas)"},
			{Name: "ref", Type: core.ParamRef, Description: "Record to act on (defaults to the focused record or the selection)"},
		}
	}
	add := recordSpec(CmdRecordTag, "Add a tag to the focused record or the selection", nil, "", "editing")
	add.Params = params("add")
	remove := recordSpec(CmdRecordUntag, "Remove a tag from the focused record or the selection", nil, "", "editing")
	remove.Params = params("remove")
	toggle := recordSpec(CmdRecordTagToggle, "Toggle a tag on the focused record or the selection: removed when every target carries it, added otherwise", nil, "", "editing")
	toggle.Params = params("toggle")
	return []core.CommandSpec{
		recordSpec(CmdRecordTagPick, "Pick tags for the focused record or the selection: add, remove, or create by typing", nil, "", "editing"),
		add,
		remove,
		toggle,
		spec(CmdTagBrowse, "Browse every tag with its usage count and open the records it tags"),
	}
}

func (a *App) registerTagVerbs() {
	a.handle(CmdRecordTagPick, a.recordTagPick)
	a.handle(CmdRecordTag, a.recordTagWrite(false))
	a.handle(CmdRecordUntag, a.recordTagWrite(true))
	a.handle(CmdRecordTagToggle, a.recordTagToggle)
	a.handle(CmdTagBrowse, a.tagBrowse)
}

// applyTagCells gives every row its tags cell ("#ux #p0", empty without
// tags) and adds the tags to its any-field text, so every noun's table
// filters, sorts, groups and searches on tags. The tags are read in one query.
func (a *App) applyTagCells(tbl *table.Model, items []data.Record) {
	if a.Store == nil || len(items) == 0 {
		return
	}
	refs := make([]core.Ref, len(items))
	for i, rec := range items {
		refs[i] = rec.Ref()
	}
	byRef, err := a.Store.TagsByRef(refs)
	if err != nil {
		a.fail("read tags", err)
	}
	for i := range tbl.Rows {
		text := tagsText(byRef[refs[i]])
		tbl.Rows[i].Cells[tagsCell] = text
		if text != "" {
			tbl.Rows[i].Cells[views.AnyField] = data.Text(tbl.Rows[i].Cells[views.AnyField]) + "\n" + text
		}
	}
}

func tagsText(tags []string) string {
	out := make([]string, len(tags))
	for i, tag := range tags {
		out[i] = "#" + tag
	}
	return strings.Join(out, " ")
}

// tagTargets resolves the records a tag verb acts on: its ref argument, or
// the selection, or the focused record.
func (a *App) tagTargets(s core.State, c core.Command) ([]core.Ref, bool) {
	if ref, ok := data.AsRef(c.Args["ref"]); ok && ref.ID != "" {
		return []core.Ref{ref}, false
	}
	return a.targetRefs(s, c)
}

// writeTags adds names to (or removes them from) every one of refs and
// reports what changed.
func (a *App) writeTags(refs []core.Ref, names []string, remove bool) {
	what, write := "tag", a.Store.Tag
	if remove {
		what, write = "untag", a.Store.Untag
	}
	var last *data.ChangeSet
	var firstErr error
	changed := 0
	for _, ref := range refs {
		_ = a.ensureShadow(ref)
		for _, name := range names {
			cs, err := write(ref, name, User)
			if err != nil && firstErr == nil {
				firstErr = err
			}
			if cs != nil {
				last = cs
				changed++
			}
		}
	}
	where := fmt.Sprintf("%d items", len(refs))
	if len(refs) == 1 {
		where = a.title(refs[0])
	}
	if firstErr != nil && changed == 0 {
		a.fail(what, firstErr)
		return
	}
	a.wrote(fmt.Sprintf("%s %s · %s", what, tagsText(names), where), last, nil)
}

func (a *App) recordTagWrite(remove bool) func(core.State, core.Command) core.StepResult {
	return func(s core.State, c core.Command) core.StepResult {
		names := data.SplitTagNames(c.Arg("tag"))
		refs, fromSel := a.tagTargets(s, c)
		switch {
		case len(refs) == 0:
			a.say("nothing here to tag")
		case len(names) == 0:
			a.say("no tag named")
		default:
			if fromSel {
				a.clearActiveVisual(s)
			}
			a.writeTags(refs, names, remove)
		}
		return core.Next(s)
	}
}

// recordTagToggle toggles each named tag over the targets: a tag every target
// carries comes off all of them; any other goes onto all of them.
func (a *App) recordTagToggle(s core.State, c core.Command) core.StepResult {
	names := data.SplitTagNames(c.Arg("tag"))
	refs, fromSel := a.tagTargets(s, c)
	if len(refs) == 0 || len(names) == 0 {
		a.say("nothing here to tag")
		return core.Next(s)
	}
	byRef, err := a.Store.TagsByRef(refs)
	if err != nil {
		a.fail("read tags", err)
		return core.Next(s)
	}
	var add, remove []string
	for _, name := range names {
		if slices.ContainsFunc(refs, func(ref core.Ref) bool { return !slices.Contains(byRef[ref], name) }) {
			add = append(add, name)
		} else {
			remove = append(remove, name)
		}
	}
	if fromSel {
		a.clearActiveVisual(s)
	}
	for _, w := range []struct {
		names  []string
		remove bool
	}{{add, false}, {remove, true}} {
		if len(w.names) > 0 {
			a.writeTags(refs, w.names, w.remove)
		}
	}
	return core.Next(s)
}

// tagPickerItems lists every known tag for refs: the ones every ref carries
// first, marked, so confirming one removes it; the others add.
func tagPickerItems(all []data.TagSummary, byRef map[core.Ref][]string, refs []core.Ref) []picker.Item {
	items := make([]picker.Item, 0, len(all))
	var rest []picker.Item
	for _, tag := range all {
		on := 0
		for _, ref := range refs {
			if slices.Contains(byRef[ref], tag.Name) {
				on++
			}
		}
		it := picker.Item{ID: tag.Name, Title: "#" + tag.Name, Keywords: []string{tag.Name},
			Badges: []ui.Badge{{Text: fmt.Sprint(tag.Count), Tone: "muted"}}}
		switch {
		case on == len(refs):
			it.Subtitle = "remove"
			it.Badges = append(it.Badges, ui.Badge{Text: "✓ tagged", Tone: "accent"})
			it.Data = true
			items = append(items, it)
			continue
		case on > 0:
			it.Badges = append(it.Badges, ui.Badge{Text: fmt.Sprintf("%d of %d tagged", on, len(refs)), Tone: "info"})
		}
		it.Subtitle = "add"
		rest = append(rest, it)
	}
	return append(items, rest...)
}

// recordTagPick opens the tag picker for the focused record or the
// selection: confirming a tag adds it (or removes it when every target
// already carries it), and typing a new name, or several separated by commas,
// creates and adds them.
func (a *App) recordTagPick(s core.State, c core.Command) core.StepResult {
	refs, fromSel := a.tagTargets(s, c)
	if len(refs) == 0 {
		a.say("nothing here to tag")
		return core.Next(s)
	}
	all, err := a.Store.AllTags()
	if err != nil {
		a.fail("read tags", err)
		return core.Next(s)
	}
	byRef, err := a.Store.TagsByRef(refs)
	if err != nil {
		a.fail("read tags", err)
		return core.Next(s)
	}
	where := fmt.Sprintf("%d items", len(refs))
	if len(refs) == 1 {
		where = a.title(refs[0])
	}
	apply := func(names []string, remove bool) modal.Result {
		if len(names) > 0 {
			a.writeTags(refs, names, remove)
			if fromSel {
				a.afterModal(func(st core.State) core.State { a.clearActiveVisual(st); return st })
			}
		}
		return modal.Result{Handled: true, Close: true, CloseReason: modal.CloseSubmit}
	}
	create := func(query string) modal.Result { return apply(data.SplitTagNames(query), false) }
	pm := picker.New("Tags · "+where, tagPickerItems(all, byRef, refs))
	pm.MatchMode = a.matchMode()
	pm.Placeholder = "pick a tag, or type new ones (ux, p0)"
	m := a.newPickerModal(pm, modal.PickerOptions{
		ID:            tagPickerModalID,
		PageSize:      12,
		StartInFilter: true,
		Create:        &modal.PickerCreateHook{Kind: data.KindTag, Label: "Tag", Subtitle: "create and apply tag (comma-separated allowed)", OnCreate: create},
		OnConfirm: func(picked picker.Item) modal.Result {
			return apply([]string{picked.ID}, picked.Data == true)
		},
		OnCreate: create,
	})
	a.say("enter adds a tag · on a ✓ tagged one it removes · type a new name to create")
	return core.Next(a.pushModal(s, m))
}

// tagBrowse opens a picker of every tag with its usage count; picking one
// opens the tag at its default route (route.open: the Show page, which lists
// every record it tags, unless routes say otherwise).
func (a *App) tagBrowse(s core.State, _ core.Command) core.StepResult {
	all, err := a.Store.AllTags()
	if err != nil {
		a.fail("read tags", err)
		return core.Next(s)
	}
	if len(all) == 0 {
		a.say("no tags yet · # tags the focused record")
		return core.Next(s)
	}
	items := make([]picker.Item, len(all))
	for i, tag := range all {
		items[i] = picker.Item{ID: tag.Name, Title: "#" + tag.Name, Keywords: []string{tag.Name},
			Badges: []ui.Badge{{Text: fmt.Sprint(tag.Count), Tone: "muted"}}}
	}
	pm := picker.New("Tags", items)
	pm.MatchMode = a.matchMode()
	pm.Placeholder = "any tag: its tagged records open"
	m := a.newPickerModal(pm, modal.PickerOptions{
		ID:            tagBrowseModalID,
		PageSize:      12,
		StartInFilter: true,
		OnConfirm: func(picked picker.Item) modal.Result {
			// A tag known only from a relation gets its record here, so it opens.
			rec, err := a.Store.EnsureTag(picked.ID, User)
			if err != nil {
				a.fail("open tag", err)
				return modal.Result{Handled: true}
			}
			a.afterModal(func(st core.State) core.State { return a.jumpRoute(st, rec.Ref(), "") })
			return modal.Result{Handled: true, Close: true, CloseReason: modal.CloseSubmit}
		},
	})
	return core.Next(a.pushModal(s, m))
}
