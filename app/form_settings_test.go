package app

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/form"
)

// settingsForm opens Settings with the given settings in a w x h terminal and
// returns its form.
func settingsForm(t *testing.T, settings map[string]any, w, h int) (*App, *Driver, *form.Model) {
	t.Helper()
	a, _ := demo(t)
	for name, v := range settings {
		setSettingForTest(t, a, name, v)
	}
	d := NewDriver(a, w, h)
	d.Keys("S")
	sf := a.activeSettingsForm()
	if sf == nil || a.Modal() != settingsModalID {
		t.Fatalf("S did not open Settings (modal %q)", a.Modal())
	}
	return a, d, sf.Model()
}

// walkToSetting presses j in the open Settings form until the named field is
// active, whatever the layout (group headers are rows too).
func walkToSetting(t *testing.T, a *App, d *Driver, name string) {
	t.Helper()
	sf := a.activeSettingsForm()
	if sf == nil {
		t.Fatalf("Settings is not open (modal %q)", a.Modal())
	}
	for range 2 * len(SettingSpecs()) {
		if sf.Model().ActiveFieldName() == name {
			return
		}
		d.Keys("j")
	}
	t.Fatalf("j never reached %s in Settings:\n%s", name, d.Frame())
}

// formNode is the form's own node in its view (the right pane of the
// sections layout, else the view itself).
func formNode(fm *form.Model) ui.ViewNode {
	v := fm.View("f")
	if n := v.Find("f"); n != nil {
		return *n
	}
	return v
}

// formFact reads one fact of the form's view node.
func formFact(fm *form.Model, key string) any { return formNode(fm).Facts[key] }

// settings.layout: sections draws the section list beside the selected
// section's outline, outline nests groups by the full dotted prefix,
// outline-top groups by the first segment, flat is one list: all through the
// one form renderer; every layout opens on the first field, not on a group
// header.
func TestSettingsLayoutSetting(t *testing.T) {
	for _, tc := range []struct {
		layout, groupBy          string
		header, nested, sections bool
	}{
		{"sections", form.GroupPrefixFull, true, true, true},
		{"outline", form.GroupPrefixFull, true, true, false},
		{"outline-top", form.GroupPrefix, true, false, false},
		{"flat", form.GroupFlat, false, false, false},
	} {
		t.Run(tc.layout, func(t *testing.T) {
			_, d, fm := settingsForm(t, map[string]any{SetSettingsLayout: tc.layout}, 120, 36)
			if fm.GroupBy != tc.groupBy {
				t.Fatalf("GroupBy %q, want %q", fm.GroupBy, tc.groupBy)
			}
			if fm.ActiveFieldName() != SetTheme || formFact(fm, "onGroup") != false {
				t.Fatalf("opened on %q (onGroup %v), want the first field %s", fm.ActiveFieldName(), formFact(fm, "onGroup"), SetTheme)
			}
			frame := d.Frame()
			if got := strings.Contains(frame, "▾ ui"); got != tc.header {
				t.Fatalf("ui. group header drawn = %v, want %v:\n%s", got, tc.header, frame)
			}
			groups, _ := formNode(fm).Props["groups"].([]ui.FormGroup)
			nested := slices.ContainsFunc(groups, func(g ui.FormGroup) bool { return g.Level > 0 })
			if nested != tc.nested {
				t.Fatalf("nested groups = %v, want %v: %+v", nested, tc.nested, groups)
			}
			v := fm.View("f")
			list := v.Find("f" + form.SectionsNodeSuffix)
			if got := list != nil && strings.Contains(frame, "Interface"); got != tc.sections {
				t.Fatalf("section list drawn = %v, want %v:\n%s", got, tc.sections, frame)
			}
		})
	}
}

// settings.shortLabels: on, a field under a header is labelled with the last
// segment of its key; off, with the whole key.
func TestSettingsShortLabelsSetting(t *testing.T) {
	for _, short := range []bool{false, true} {
		_, _, fm := settingsForm(t, map[string]any{SetSettingsShortLabels: short}, 120, 36)
		labels, _ := formNode(fm).Props["labels"].(map[string]string)
		want := ""
		if short {
			want = "theme"
		}
		if fm.GroupShortLabels != short || labels[SetTheme] != want {
			t.Fatalf("shortLabels=%v: GroupShortLabels %v, label of %s %q", short, fm.GroupShortLabels, SetTheme, labels[SetTheme])
		}
	}
}

// form.filter: on, / narrows Settings across groups and levels and clearing
// restores every field; off, / does nothing.
func TestFormFilterSetting(t *testing.T) {
	a, d, fm := settingsForm(t, nil, 120, 36)
	d.Keys("/")
	if a.Mode() != ModeFilter {
		t.Fatalf("/ in Settings: mode %q", a.Mode())
	}
	d.Type("scrolloff")
	if frame := d.Frame(); !strings.Contains(frame, "settings /scrolloff") || !strings.Contains(frame, "ui.scrolloff") || strings.Contains(frame, "ui.theme") {
		t.Fatalf("filtered Settings:\n%s", frame)
	}
	d.Keys("ctrl+x", "esc")
	if frame := d.Frame(); fm.IsFiltered() || a.Mode() != ModeForm || !strings.Contains(frame, "ui.theme") {
		t.Fatalf("after clear: filtered %v, mode %q:\n%s", fm.IsFiltered(), a.Mode(), frame)
	}

	a, d, fm = settingsForm(t, map[string]any{SetFormFilter: false}, 120, 36)
	d.Keys("/")
	if fm.FilterSpec != nil || a.Mode() != ModeForm {
		t.Fatalf("form.filter=false: spec %v, mode %q", fm.FilterSpec, a.Mode())
	}
}

// settings.filterOnOpen: Settings opens with the filter started.
func TestSettingsFilterOnOpenSetting(t *testing.T) {
	for _, on := range []bool{false, true} {
		a, _, _ := settingsForm(t, map[string]any{SetSettingsFilterOnOpen: on}, 120, 36)
		if (a.Mode() == ModeFilter) != on {
			t.Fatalf("settings.filterOnOpen=%v: mode %q", on, a.Mode())
		}
	}
}

// Every filterable modal on the stack mounts its own filter as it renders:
// the outline modal and the Settings form above it, not a generic stand-in.
func TestModalStackFilterRegistration(t *testing.T) {
	a, d := demo(t)
	d.Keys("T")
	if a.Modal() != "outline" {
		t.Fatalf("T opened %q", a.Modal())
	}
	a.Shell.State = a.settingsOpen(a.State(), core.Command{ID: "settings.open"}).State
	_ = a.View(a.State())
	sf := a.activeSettingsForm()
	if sf == nil || a.Modal() != settingsModalID {
		t.Fatalf("Settings did not open over the outline (modal %q)", a.Modal())
	}
	if got := a.filterRegistry().Get(sf.FocusID()); got != sf.Model() {
		t.Fatalf("%s registers %T, want the Settings form", sf.FocusID(), got)
	}
	if got := a.filterRegistry().Get(outlineTree); got != a.trees.outlineModel() {
		t.Fatalf("%s registers %T under Settings, want the outline tree", outlineTree, got)
	}
	// A record form opened on top registers its own form too.
	d.Send(core.CommandEvent{Command: core.Command{ID: "record.new", Args: map[string]any{"kind": "task"}, Actor: User}})
	_ = a.View(a.State())
	rf := a.topFormModal()
	if rf == nil || rf == sf {
		t.Fatalf("no record form above Settings (modal %q)", a.Modal())
	}
	if got := a.filterRegistry().Get(rf.FocusID()); got != rf.Model() {
		t.Fatalf("%s registers %T, want the record form", rf.FocusID(), got)
	}
}

// Fold commands reach the open modal: z a folds the group of the field under
// the cursor, space on the header unfolds it, and space on a field still
// changes the field.
func TestFormFoldKeys(t *testing.T) {
	a, d, fm := settingsForm(t, nil, 120, 36)
	d.Keys("z", "a")
	if formFact(fm, "folded") != true || formFact(fm, "onGroup") != true {
		t.Fatalf("z a did not fold the field's group: %v", formNode(fm).Facts)
	}
	d.Keys("space")
	if formFact(fm, "folded") != false {
		t.Fatalf("space on the header did not unfold it: %v", formNode(fm).Facts)
	}
	d.Keys("j")
	name := fm.ActiveFieldName()
	before := fm.Values[name]
	d.Keys("space")
	if name == "" || fm.Values[name] == before || a.Mode() != ModeForm {
		t.Fatalf("space on %q: %v -> %v", name, before, fm.Values[name])
	}
}

// settingsCursorRow returns the drawn row of the cursor (▸) among the body
// rows of the open Settings modal, the number of body rows, and whether the
// first body row is the first group header (the outline is at its top).
func settingsCursorRow(t *testing.T, d *Driver) (pos, rows int, atTop bool) {
	t.Helper()
	lines := strings.Split(d.Frame(), "\n")
	start := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, "━ Settings ━") })
	end := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, "⏎ change") })
	if start < 0 || end <= start {
		t.Fatalf("no Settings body in:\n%s", strings.Join(lines, "\n"))
	}
	body := lines[start+1 : end]
	pos = slices.IndexFunc(body, func(l string) bool { return strings.Contains(l, "▸") })
	if pos < 0 {
		t.Fatalf("no cursor in the Settings body:\n%s", strings.Join(body, "\n"))
	}
	return pos, len(body), strings.Contains(body[0], "▾ ui. (")
}

// Settings keeps the cursor ui.scrolloff rows from the bottom edge going down
// and from the top edge coming back up, until the outline reaches its top.
func TestSettingsScrollMargin(t *testing.T) {
	a, d, _ := settingsForm(t, map[string]any{SetSettingsLayout: "outline"}, 110, 34) // one long outline: the margin holds all the way down
	pad := a.scrollOff()
	scrolled := false
	for i := range 60 {
		d.Keys("j")
		pos, rows, atTop := settingsCursorRow(t, d)
		scrolled = scrolled || !atTop
		if rows-1-pos < pad {
			t.Fatalf("j #%d: cursor on body row %d of %d, want %d rows below it", i+1, pos, rows, pad)
		}
	}
	if !scrolled {
		t.Fatal("Settings never scrolled")
	}
	for i := range 60 {
		d.Keys("k")
		if pos, _, atTop := settingsCursorRow(t, d); !atTop && pos < pad {
			t.Fatalf("k #%d: cursor on body row %d, want %d rows above it", i+1, pos, pad)
		}
	}
}

// TestSettingsCapture logs Settings at 110x34 after opening and after / with
// a query (go test -v -run TestSettingsCapture).
func TestSettingsCapture(t *testing.T) {
	_, d, _ := settingsForm(t, nil, 110, 34)
	opened := d.Frame()
	d.Keys("/")
	d.Type("modal")
	filtered := d.Frame()
	if !strings.Contains(opened, "ui.theme") || !strings.Contains(filtered, "ui.modalScrolloff") || strings.Contains(filtered, "ui.theme") {
		t.Fatalf("Settings capture:\n%s\n\n%s", opened, filtered)
	}
	if testing.Verbose() {
		t.Logf("Settings at 110x34, opened:\n%s\n\nafter / modal:\n%s", opened, filtered)
	}
}
