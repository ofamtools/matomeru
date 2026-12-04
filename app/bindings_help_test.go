package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/widgets/bindings"
)

// helpCapture writes the frame to $MTM_HELP_CAPTURE_DIR/name.txt when set,
// for the lane report's plain-text captures.
func helpCapture(t *testing.T, d *Driver, name string) {
	t.Helper()
	if dir := os.Getenv("MTM_HELP_CAPTURE_DIR"); dir != "" {
		if err := os.WriteFile(filepath.Join(dir, name+".txt"), []byte(d.Frame()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func helpSectionTitles(a *App) []string {
	var out []string
	for _, n := range a.nav.help.Tree.Nodes {
		out = append(out, n.Label)
	}
	return out
}

// With a task focused in the project page's tree, ? lists the task's own keys
// first and the keys that work everywhere last, grouped by verb prefix, with
// overridden rows marked; / filters across sections and the cursor lands on
// a match.
func TestHelpOutlineOnAProjectTask(t *testing.T) {
	a, _ := demo(t)
	d := NewDriver(a, 120, 40)
	proj := titled(t, a, data.KindTask, "ochazuke-v2")
	a.ensureProjectTabOpen(proj.ID)
	a.Shell.State = a.openSpace(a.State(), projectTabID(proj.ID))
	a.projectCtrl().setSection(proj.ID, "tasks")
	a.Shell.State = withFocus(a.State(), projectOutlineTree)
	_ = d.Frame()
	d.Keys("?")
	if a.Modal() != "help" || a.nav.help == nil {
		t.Fatalf("? opened %q", a.Modal())
	}
	helpCapture(t, d, "help-project-task")
	titles := helpSectionTitles(a)
	if len(titles) < 3 || !strings.HasPrefix(titles[0], "This task") || !slices.Contains(titles[len(titles)-2:], "Everywhere") {
		t.Fatalf("sections %q: want This task first and Everywhere among the last", titles)
	}
	if !slices.Contains(titles, "Moving in a list") {
		t.Errorf("sections %q: want the nav trait by its label", titles)
	}
	first := a.nav.help.Tree.Nodes[0]
	if len(first.Children) == 0 || !strings.HasSuffix(first.Children[0].Label, ".*") && len(first.Children[0].Children) == 0 {
		t.Errorf("first section %q has no verb-prefix group: %+v", first.Label, first.Children)
	}
	if e, ok := a.nav.help.Focused(); !ok || e.Section != titles[0] {
		t.Errorf("cursor starts on %+v, want a row of %q", e, titles[0])
	}
	if _, ok := a.nav.help.Find(func(e bindings.HelpEntry) bool { return e.Overridden && e.OverBy != "" }); !ok {
		t.Error("no row is marked overridden")
	}
	d.Keys("/")
	if a.Mode() != ModeFilter {
		t.Fatalf("/ in help: mode %q", a.Mode())
	}
	d.Type("section:everywhere")
	helpCapture(t, d, "help-filtered")
	if e, ok := a.nav.help.Focused(); !ok || e.Section != "Everywhere" {
		t.Errorf("after section:everywhere the cursor is on %+v", e)
	}
	d.Keys("enter")
	if a.Mode() != ModePicker || a.Modal() != "help" {
		t.Errorf("enter keeps the filter: mode %q modal %q", a.Mode(), a.Modal())
	}
}

// On a picker and in a typing mode, help lists that mode's chain: the
// picker's keys, and in a typing mode the Typing (text-entry) keys.
func TestHelpOutlineOnPickerAndTyping(t *testing.T) {
	a, _ := demo(t)
	d := NewDriver(a, 120, 40)
	d.Keys(":")
	if a.Modal() != "palette" {
		t.Fatalf(": opened %q", a.Modal())
	}
	d.Send(core.CommandEvent{Command: core.Command{ID: CmdHelpOpen, Actor: User}})
	helpCapture(t, d, "help-palette")
	titles := helpSectionTitles(a)
	mode := a.bind.Keymap.ModeLabel(a.nav.help.Tree.Nodes[0].Label)
	if !slices.ContainsFunc(titles, func(s string) bool { return strings.Contains(s, "Typing") || strings.Contains(s, "Picker") }) {
		t.Errorf("help over the palette: sections %q (%s), want the picker or typing mode", titles, mode)
	}
	if slices.Contains(titles, "Normal mode") {
		t.Errorf("help over the palette lists normal mode: %q", titles)
	}
}

// The three help settings reach the outline, one check per value.
func TestHelpSettings(t *testing.T) {
	for _, c := range []struct {
		name  string
		value any
		check func(bindings.HelpOptions) bool
	}{
		{SetHelpGroupByVerb, true, func(o bindings.HelpOptions) bool { return o.GroupByVerb }},
		{SetHelpGroupByVerb, false, func(o bindings.HelpOptions) bool { return !o.GroupByVerb }},
		{SetHelpOrder, bindings.HelpOrderSpecificFirst, func(o bindings.HelpOptions) bool { return o.Order == bindings.HelpOrderSpecificFirst }},
		{SetHelpOrder, bindings.HelpOrderGeneralFirst, func(o bindings.HelpOptions) bool { return o.Order == bindings.HelpOrderGeneralFirst }},
		{SetHelpShowOverridden, true, func(o bindings.HelpOptions) bool { return o.ShowOverridden }},
		{SetHelpShowOverridden, false, func(o bindings.HelpOptions) bool { return !o.ShowOverridden }},
	} {
		a, d := demo(t)
		setSettingForTest(t, a, c.name, c.value)
		if !c.check(a.helpOptions()) {
			t.Errorf("%s=%v: options %+v", c.name, c.value, a.helpOptions())
		}
		d.Keys("?")
		titles := helpSectionTitles(a)
		if c.name == SetHelpOrder && c.value == bindings.HelpOrderGeneralFirst && titles[0] != "Any mode" && titles[0] != "Everywhere" {
			t.Errorf("general-first: first section %q", titles[0])
		}
	}
}
