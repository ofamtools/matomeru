package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	settingsdefaults "ofam.dev/matomeru/defaults/settings"
	"ofam.dev/ochazuke/widgets/form"
)

// Every setting belongs to exactly one section of catalog/sections.json
// (the loader refuses a prefix or key named twice), and every section holds
// at least one setting of the form.
func TestEverySettingHasASection(t *testing.T) {
	c := settingsdefaults.MustLoad()
	for _, name := range c.Names() {
		if _, ok := c.SectionOf(name); !ok {
			t.Errorf("setting %s belongs to no section: add its prefix or key to defaults/settings/catalog/sections.json", name)
		}
	}
	fields := c.SectionFields()
	for _, s := range c.Sections() {
		if len(fields[s.ID]) == 0 {
			t.Errorf("section %s holds no setting of the form", s.ID)
		}
	}
}

// settingsListRows are the section list's rows (title, count, mark) of the
// open Settings form.
func settingsListRows(t *testing.T, fm *form.Model) [][]any {
	t.Helper()
	v := fm.View("f")
	list := v.Find("f" + form.SectionsNodeSuffix)
	if list == nil {
		t.Fatal("Settings draws no section list")
	}
	var out [][]any
	for _, r := range list.Props["rows"].([]any) {
		out = append(out, r.([]any))
	}
	return out
}

// Settings opens in two panes: the sections on the left, the first section's
// settings on the right; esc and j move the selection and the right pane
// follows; enter goes back into it; / finds a setting in any section and
// shows it in its section; a setting of each type changes from the right
// pane and is saved.
func TestSettingsSectionsTwoPane(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "matomeru-next")
	a, d := configured(t, dir)
	d.Keys("S")
	sf := a.activeSettingsForm()
	if sf == nil {
		t.Fatal("S did not open Settings")
	}
	fm := sf.Model()
	rows := settingsListRows(t, fm)
	if len(rows) != len(settingsdefaults.MustLoad().Sections()) || rows[0][0] != "Interface" || fm.SelectedSection() != "interface" || fm.ActiveFieldName() != SetTheme {
		t.Fatalf("opened on section %q field %q, rows %v", fm.SelectedSection(), fm.ActiveFieldName(), rows)
	}
	d.Keys("esc")
	if !fm.OnSections() || a.Modal() != settingsModalID || !strings.HasSuffix(a.Focus(), form.SectionsNodeSuffix) {
		t.Fatalf("esc on the fields: onSections %v, focus %q", fm.OnSections(), a.Focus())
	}
	d.Keys("j")
	if fm.SelectedSection() != "keys" || !strings.Contains(d.Frame(), "hints.focusStyle") || strings.Contains(d.Frame(), "ui.theme") {
		t.Fatalf("j on the list selected %q:\n%s", fm.SelectedSection(), d.Frame())
	}
	d.Keys("enter")
	if fm.OnSections() || fm.ActiveFieldName() == "" {
		t.Fatalf("enter on the list: onSections %v, active %q", fm.OnSections(), fm.ActiveFieldName())
	}

	change := func(name, text string, keys ...string) {
		t.Helper()
		d.Keys("/")
		d.Type(name)
		d.Keys("enter")
		if fm.ActiveFieldName() != name {
			t.Fatalf("/ %s landed on %q in section %q:\n%s", name, fm.ActiveFieldName(), fm.SelectedSection(), d.Frame())
		}
		if want, _ := settingsdefaults.MustLoad().SectionOf(name); fm.SelectedSection() != want {
			t.Fatalf("/ %s shows section %q, want %q", name, fm.SelectedSection(), want)
		}
		d.Keys(keys...)
		if text != "" {
			d.Type(text)
			d.Keys("enter")
		}
		d.Keys("/", "ctrl+x", "esc")
	}
	change(SetFlagsColumn, "", "space")               // bool
	change(SetBorderStyle, "", "l")                   // enum
	change("ui.sidescrolloff", "7", "i", "backspace") // int
	change("tools.fdBinary", "fdx", "i")              // text
	change("context.ignoreValues", "zzz", "i")        // list

	raw, err := os.ReadFile(filepath.Join(dir, settingsFileName))
	if err != nil {
		t.Fatal(err)
	}
	var saved map[string]any
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{SetFlagsColumn: false, SetBorderStyle: "sharp", "ui.sidescrolloff": float64(7), "tools.fdBinary": "fdx", "context.ignoreValues": []any{"zzz"}}
	for name, v := range want {
		if !reflect.DeepEqual(saved[name], v) {
			t.Errorf("saved %s = %#v, want %#v (file %s)", name, saved[name], v, raw)
		}
	}
	// " (modal.tab) moves the two panes into a page tab as they are.
	d.Keys("\"")
	if frame := d.Frame(); a.Modal() != "" || !strings.Contains(frame, "Interface") || !strings.Contains(frame, "context.ignoreValues") {
		t.Fatalf("\" did not move Settings into a tab (modal %q):\n%s", a.Modal(), frame)
	}
}

// TestSettingsSectionsCapture logs Settings at 140x40 on open, after moving
// to another section and after a search (go test -v -run
// TestSettingsSectionsCapture).
func TestSettingsSectionsCapture(t *testing.T) {
	a, _ := demo(t)
	d := NewDriver(a, 140, 40)
	d.Keys("S")
	opened := d.Frame()
	d.Keys("esc", "j", "j", "j")
	moved := d.Frame()
	d.Keys("enter", "/")
	d.Type("scrolloff")
	searched := d.Frame()
	if a.activeSettingsForm() == nil || !strings.Contains(opened, "Interface") || !strings.Contains(moved, "panes.") || !strings.Contains(searched, "ui.modalScrolloff") {
		t.Fatalf("Settings capture:\n%s\n\n%s\n\n%s", opened, moved, searched)
	}
	if testing.Verbose() {
		t.Logf("opened:\n%s\n\nesc j j j:\n%s\n\n/scrolloff:\n%s", opened, moved, searched)
	}
}
