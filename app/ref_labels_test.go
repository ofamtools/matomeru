package app

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/form"
)

// refProp is one property of a noun that names records: a field whose
// type is ref or that declares refKinds, or a relation the Edit form edits.
type refProp struct {
	owner    data.Schema
	field    data.FieldSpec
	relation string // the relation kind, for an in-form relation
	repeat   bool
}

// refTarget is one record a property points at, in one state.
type refTarget struct {
	state string // stored, archived, empty, served, dangling
	ref   core.Ref
}

// refProps lists every ref property of every registered noun, from the
// schemas alone.
func refProps(a *App) []refProp {
	var out []refProp
	for _, sc := range a.Store.Registry().List() {
		for _, f := range sc.Fields {
			if f.Type == core.ParamRef || len(f.RefKinds) > 0 {
				out = append(out, refProp{owner: sc, field: f, repeat: f.Repeatable})
			}
		}
		for _, rel := range sc.FormRelations() {
			out = append(out, refProp{owner: sc, field: data.FieldSpec{Name: rel.FormField, Type: core.ParamRef, RefKinds: rel.TargetKinds},
				relation: rel.Kind, repeat: true})
		}
	}
	return out
}

// servedSource serves one titled record of every noun a record source
// serves, as a source does, so served refs are on the inventory.
type servedSource struct{ reg *data.Registry }

func (s servedSource) ExternalRecords(kind string, keep func(data.Record) bool) ([]data.Record, bool) {
	sc, ok := s.reg.Get(kind)
	if !ok || sc.RecordSource == "" {
		return nil, false
	}
	title := "Served " + kind
	rec := data.Record{Kind: kind, ID: "served-" + strings.ReplaceAll(kind, ".", "-"),
		Fields: map[string]any{"title": title, "name": title, "label": title, "summary": title}}
	if sc.SummaryField != "" && sc.SummaryField != "id" {
		rec.Fields[sc.SummaryField] = title
	}
	if keep != nil && !keep(rec) {
		return nil, true
	}
	return []data.Record{rec}, true
}

// refTargets makes the records of kind a ref can point at, once per kind:
// a titled, an archived and an untitled stored record (or, for a kind a
// source serves, a served one) and a dangling ref.
func refTargets(t *testing.T, a *App, kind string, cache map[string][]refTarget) []refTarget {
	if got, ok := cache[kind]; ok {
		return got
	}
	sc := a.schema(kind)
	var out []refTarget
	if sc.RecordSource != "" {
		served, _ := servedSource{a.Store.Registry()}.ExternalRecords(kind, nil)
		for _, rec := range served {
			out = append(out, refTarget{"served", rec.Ref()})
		}
	} else if _, known := a.Store.Registry().Get(kind); known {
		title := "Ref target " + kind
		fields := map[string]any{"title": title, "name": title}
		if sc.SummaryField != "" {
			fields[sc.SummaryField] = title
		}
		if rec, _, err := a.Store.Create(data.CreateInput{Kind: kind, Fields: fields}, User); err == nil {
			out = append(out, refTarget{"stored", rec.Ref()})
		}
		if rec, _, err := a.Store.Create(data.CreateInput{Kind: kind, Fields: fields}, User); err == nil {
			if _, _, err := a.Store.Archive(rec.Ref(), User); err == nil {
				out = append(out, refTarget{"archived", rec.Ref()})
			}
		}
		if rec, _, err := a.Store.Create(data.CreateInput{Kind: kind, Fields: map[string]any{}}, User); err == nil {
			out = append(out, refTarget{"empty", rec.Ref()})
		}
	}
	out = append(out, refTarget{"dangling", core.Ref{Kind: kind, ID: "0dead0beef0" + fmt.Sprint(len(cache))}})
	cache[kind] = out
	return out
}

// propRefValue is the value prop holds for targets: a ref, a bare id in a
// text field that names one noun, or a list of refs.
func propRefValue(p refProp, target core.Ref) any {
	switch {
	case p.repeat:
		return []any{map[string]any{"kind": target.Kind, "id": target.ID}}
	case p.field.Type != core.ParamRef:
		return target.ID
	}
	return target
}

// drawnAs classifies how text draws target: its label, kind:id, its bare id,
// or not at all.
func drawnAs(text, label string, target core.Ref) string {
	switch {
	case label != "" && strings.Contains(text, label):
		return "label"
	case strings.Contains(text, data.RefText(target)):
		return "kind:id"
	case strings.Contains(text, target.ID):
		return "bare id"
	}
	return "-"
}

func plainRender(a *App, n ui.ViewNode, focus string, w, h int) string {
	fr, _ := ui.Render(n, a.theme(), focus, w, h)
	return ansiRe.ReplaceAllString(fr.ANSI, "")
}

// refSurfaces draws prop's value pointing at target on every surface the
// one presenter draws it on, and returns what each drew.
func refSurfaces(t *testing.T, a *App, p refProp, target core.Ref, label string) map[string]string {
	sc := a.schema(p.owner.Kind)
	got := map[string]string{}
	holder := data.Record{Kind: sc.Kind, ID: "refholder01", Fields: map[string]any{"title": "Ref holder"}}
	opts := a.editOptions()
	if p.relation != "" {
		opts.InitialRelations = map[string][]core.Ref{p.relation: {target}}
	} else {
		holder.Fields[p.field.Name] = propRefValue(p, target)
	}

	// Noun index table cell.
	if p.relation == "" {
		tbl := views.TableFromRecordsColumns(sc, []data.Record{holder}, nil, a.styleOptions())
		a.labelRefCells(sc, tbl.Rows, []data.Record{holder})
		if v, ok := tbl.Rows[0].Cells[p.field.Name]; ok {
			got["index"] = drawnAs(data.Text(v), label, target)
		}
		// Zero-Field value chips and the "/" clause echo name a value
		// through the same clause labels.
		refs := a.Store.ResolveRefsFor(data.QueryRefs(sc, []data.Record{holder}))
		refs.Presentations = a.presentations()
		value := data.RefText(target)
		if p.field.Type != core.ParamRef {
			value = target.ID
		}
		got["filter"] = drawnAs(data.NewClauseLabels(sc, []data.Record{holder}, refs).Value(p.field.Name, value), label, target)
		// Tree row meta: the ref columns a tree row draws.
		nodes, _ := a.buildTreeNodes(sc, sc.Kind, []data.TreeNode{{Record: holder}})
		var meta []string
		for _, m := range nodes[0].Meta {
			meta = append(meta, m.Text)
		}
		if d := drawnAs(strings.Join(meta, " "), firstRunes(label, 23), target); d != "-" {
			got["tree"] = d
		}
	}

	// Edit form, closed.
	fm := views.FormForRecordWith(sc, &holder, opts)
	rf := a.newRecordFormModal(sc.Kind, &core.Ref{Kind: sc.Kind, ID: holder.ID}, nil, fm)
	a.formOpened(rf)
	got["edit"] = drawnAs(plainRender(a, fm.View("f"), "f", 200, 400), label, target)

	// Edit form with the picker open on the field: the target's row, and
	// whether its id (pasted) finds it.
	if !strings.HasPrefix(label, "missing") {
		pm := a.newRefPickerModal(form.RefRequest{Field: p.field.Name, RefKinds: p.field.RefKinds}, nil)
		for _, it := range pm.Model().Items {
			if it.Ref != nil && *it.Ref == target {
				got["picker"] = drawnAs(it.Title, label, target)
				if !slices.Contains(it.Keywords, target.ID) {
					got["picker"] += " (id not searchable)"
				}
			}
		}
	}
	// The record page's ref chip (modal.NewRefPicker's current value).
	got["chip"] = drawnAs(a.refResolver().RefTitle(target), label, target)

	// Show page (the record page uses the same page).
	if sc.RecordSource == "" {
		fields := map[string]any{"title": "Ref holder " + p.field.Name}
		if p.relation == "" {
			fields[p.field.Name] = propRefValue(p, target)
		}
		if rec, _, err := a.Store.Create(data.CreateInput{Kind: sc.Kind, Fields: fields}, User); err == nil {
			if p.relation != "" {
				_, _, _ = a.Store.Relate(data.RelateInput{From: rec.Ref(), Kind: p.relation, To: target}, User)
			}
			unfoldRelations(t, a, rec.Ref()) // a relation's records show when its row is unfolded
			page := plainRender(a, a.recordPage(rec.Ref(), "", 200), "", 200, 400)
			got["show"] = drawnAs(page, label, target)
			if strings.HasPrefix(got["show"], "kind:id") || strings.HasPrefix(got["show"], "bare id") {
				for _, line := range strings.Split(page, "\n") {
					if strings.Contains(line, target.ID) {
						t.Logf("show line: %s", strings.TrimSpace(line))
					}
				}
			}
		}
	}
	return got
}

func firstRunes(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

// wantLabel checks the label rule for a target's state: a stored, archived
// or served record reads by its title, an untitled one by its noun's
// empty-title label, a dangling ref says it is missing and keeps its id.
func wantLabel(tg refTarget, label string) string {
	switch tg.state {
	case "empty":
		if !strings.HasPrefix(label, "Untitled") {
			return "untitled record does not read as Untitled …"
		}
	case "dangling":
		if !strings.Contains(label, "missing") || !strings.Contains(label, tg.ref.ID) {
			return "dangling ref does not say missing with its id"
		}
	default:
		if label == "" || label == tg.ref.ID || label == data.RefText(tg.ref) {
			return "titled record reads as its id"
		}
	}
	return ""
}

// TestRefLabelsEverySurface is the inventory and the guard: for every
// registered noun and every property that names records, it draws the
// property pointing at a titled, archived, untitled, served and dangling
// target on every surface that draws refs, and fails where a surface draws
// a bare id (or kind:id) for a record that exists and has a title.
// REF_INVENTORY=path writes the whole table there.
func TestRefLabelsEverySurface(t *testing.T) {
	a, _ := demo(t)
	a.Store.SetExternalReader(servedSource{a.Store.Registry()})
	cache := map[string][]refTarget{}
	surfaces := []string{"index", "filter", "tree", "edit", "picker", "chip", "show"}
	var rows []string
	for _, p := range refProps(a) {
		kind := "task"
		if len(p.field.RefKinds) > 0 {
			kind = p.field.RefKinds[0]
		}
		for _, tg := range refTargets(t, a, kind, cache) {
			label := a.refLabel(tg.ref)
			if slices.Contains(a.presentations().Spec(a.schema(tg.ref.Kind), data.FormChip).TitleFields, "id") && label == tg.ref.ID {
				label += " (the noun titles by id)" // its declared presentation: the id is its name
				rows = append(rows, fmt.Sprintf("| %s.%s | %s | %s | excused |", p.owner.Kind, p.field.Name, tg.state, label))
				continue
			}
			if bad := wantLabel(tg, label); bad != "" {
				t.Errorf("%s.%s → %s %s: label %q: %s", p.owner.Kind, p.field.Name, tg.state, data.RefText(tg.ref), label, bad)
			}
			got := refSurfaces(t, a, p, tg.ref, label)
			cols := make([]string, len(surfaces))
			for i, s := range surfaces {
				cols[i] = got[s]
				if cols[i] == "" {
					cols[i] = "n/a"
				}
				if tg.state != "dangling" && (strings.HasPrefix(got[s], "kind:id") || strings.HasPrefix(got[s], "bare id")) {
					t.Errorf("%s.%s → %s %s: %s draws %s, want %q", p.owner.Kind, p.field.Name, tg.state, data.RefText(tg.ref), s, got[s], label)
				}
				if strings.Contains(got[s], "id not searchable") {
					t.Errorf("%s.%s → %s: picker row cannot be found by its id", p.owner.Kind, p.field.Name, tg.state)
				}
			}
			rows = append(rows, fmt.Sprintf("| %s.%s | %s | %s | %s |", p.owner.Kind, p.field.Name, tg.state, label, strings.Join(cols, " | ")))
		}
	}
	if len(rows) == 0 {
		t.Fatal("no ref properties found")
	}
	sort.Strings(rows)
	// Settings rows whose value names a record: the Settings form, the same
	// form pipeline, pointing at a served record.
	values := a.settingValues()
	for _, sp := range SettingSpecs() {
		if sp.Type != core.ParamRef && len(sp.RefKinds) == 0 {
			continue
		}
		for _, tg := range refTargets(t, a, sp.RefKinds[0], cache) {
			vals := maps.Clone(values)
			vals[sp.Name] = tg.ref.ID
			fm := form.New("Settings", SettingSpecs(), vals)
			a.applyFormRefLabels(fm)
			label := a.refLabel(tg.ref)
			got := drawnAs(plainRender(a, fm.View("f"), "f", 200, 2000), label, tg.ref)
			if tg.state != "dangling" && got != "label" {
				t.Errorf("setting %s → %s: Settings form draws %s, want %q", sp.Name, tg.state, got, label)
			}
			rows = append(rows, fmt.Sprintf("| setting %s | %s | %s | n/a | n/a | n/a | %s | n/a | n/a | n/a |", sp.Name, tg.state, label, got))
		}
	}
	if path := os.Getenv("REF_INVENTORY"); path != "" {
		head := "| property | target | label | " + strings.Join(surfaces, " | ") + " |\n|" + strings.Repeat("---|", len(surfaces)+3) + "\n"
		_ = os.WriteFile(path, []byte(head+strings.Join(rows, "\n")+"\n"), 0o600)
	}
}

// Many refs on one index page are named in one batch: 2,000 rows with two
// ref columns.
func TestRefLabelsIndexBatch(t *testing.T) {
	a, _ := demo(t)
	var tasks []data.Record
	for i := range 50 {
		tasks = append(tasks, mkRec(t, a, data.KindTask, map[string]any{"title": fmt.Sprintf("Batch task %d", i)}))
	}
	parent := mkRec(t, a, data.KindPane, map[string]any{"title": "Parent pane"})
	var panes []data.Record
	for i := range 2000 {
		panes = append(panes, data.Record{Kind: data.KindPane, ID: fmt.Sprintf("p%05d", i),
			Fields: map[string]any{"title": "pane", "task": tasks[i%len(tasks)].Ref(), "parentPane": parent.Ref()}})
	}
	sc := a.schema(data.KindPane)
	tbl := views.TableFromRecordsColumns(sc, panes, nil, a.styleOptions())
	start := time.Now()
	a.labelRefCells(sc, tbl.Rows, panes)
	batch := time.Since(start)
	if got := data.Text(tbl.Rows[7].Cells["task"]); got != a.refLabel(tasks[7].Ref()) || got == "" {
		t.Fatalf("row 7 task cell = %q, want %q", got, a.refLabel(tasks[7].Ref()))
	}
	start = time.Now()
	for _, p := range panes { // the earlier path: one store read per cell
		for _, f := range []string{"task", "parentPane"} {
			r, _ := p.RefField(f)
			_ = a.title(r)
		}
	}
	perCell := time.Since(start)
	t.Logf("2000 rows x 2 ref columns: batch %v, one read per cell %v", batch, perCell)
}
