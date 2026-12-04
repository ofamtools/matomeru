package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
)

// hoistedOutline opens the T outline hoisted three levels deep.
func hoistedOutline(t *testing.T, a *App, d *Driver) {
	t.Helper()
	root := mkRec(t, a, data.KindTask, map[string]any{"title": "Crumb root"})
	mid := mkRec(t, a, data.KindTask, map[string]any{"title": "Crumb mid", "parent": root.Ref()})
	leaf := mkRec(t, a, data.KindTask, map[string]any{"title": "Crumb leaf", "parent": mid.Ref()})
	mkRec(t, a, data.KindTask, map[string]any{"title": "Crumb child", "parent": leaf.Ref()})
	d.Keys("T")
	for _, rec := range []data.Record{root, mid, leaf} {
		d.Send(core.CommandEvent{Command: core.Command{ID: "tree.hoist.in", Args: map[string]any{"id": rec.ID}, Actor: User}})
	}
}

// ui.breadcrumbs places the trail: header draws a line inside the region,
// title writes it into the frame's top border, off draws no trail at all.
func TestBreadcrumbSettings(t *testing.T) {
	const trail = "Tasks › Crumb root › Crumb mid › Crumb leaf"
	for _, tc := range []struct {
		value string
		check func(lines []string) bool
	}{
		{ui.TrailHeader, func(lines []string) bool {
			return lineWith(lines, trail) > 0 && !strings.Contains(lines[lineWith(lines, trail)], "━━")
		}},
		{ui.TrailTitle, func(lines []string) bool {
			i := lineWith(lines, trail)
			return i >= 0 && strings.Contains(lines[i], "━")
		}},
		{ui.TrailOff, func(lines []string) bool { return lineWith(lines, "Crumb root › Crumb mid") < 0 }},
	} {
		t.Run(tc.value, func(t *testing.T) {
			a, d := demo(t)
			setSettingForTest(t, a, SetBreadcrumbs, tc.value)
			hoistedOutline(t, a, d)
			frame := d.Frame()
			if !tc.check(strings.Split(frame, "\n")) {
				t.Fatalf("ui.breadcrumbs=%s:\n%s", tc.value, frame)
			}
		})
	}
}

func lineWith(lines []string, text string) int {
	for i, l := range lines {
		if strings.Contains(l, text) {
			return i
		}
	}
	return -1
}

// TestBreadcrumbCaptures writes plain-text frames of the trails to
// $TRAIL_CAPTURE_DIR when it is set (a review aid; it checks nothing else).
func TestBreadcrumbCaptures(t *testing.T) {
	dir := os.Getenv("TRAIL_CAPTURE_DIR")
	if dir == "" {
		t.Skip("set TRAIL_CAPTURE_DIR to write the captures")
	}
	write := func(name, frame string) {
		if err := os.WriteFile(filepath.Join(dir, name+".txt"), []byte(frame+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	a, d := demo(t)
	hoistedOutline(t, a, d)
	write("hoisted-tree-120x36", d.Frame())

	a, _ = demo(t)
	for _, title := range []string{"Write the release plan", "Review the migration draft", "Ship the breadcrumb release"} {
		ref := mkRec(t, a, data.KindTask, map[string]any{"title": title}).Ref()
		a.Shell.State = a.settle(a.show(a.State(), ref))
	}
	write("show-tab-3-deep-120x36", NewDriver(a, 120, 36).Frame())
	write("show-tab-3-deep-60x20", NewDriver(a, 60, 20).Frame())

	a, d = demo(t)
	root := mkRec(t, a, data.KindTask, map[string]any{"title": "Picker project"})
	mkRec(t, a, data.KindTask, map[string]any{"title": "Picker item", "parent": root.Ref()})
	res, ok := a.cleanSlateProjectPick(a.State())
	if !ok {
		t.Fatal("clean slate picker did not open")
	}
	a.Shell.State = res.State
	for range 6 {
		if a.modals.Top() == nil {
			break
		}
		d.Send(core.CommandEvent{Command: core.Command{ID: "picker.drill", Actor: User}})
	}
	write("nested-picker-120x36", d.Frame())
}
