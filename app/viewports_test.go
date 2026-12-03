package app

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/traits"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/modal"
	"ofam.dev/ochazuke/widgets/pathpicker"
	"ofam.dev/ochazuke/widgets/picker"
)

// newFilesListApp opens the Files page on n recorded paths (/files/p00 ...)
// in a terminal h rows tall.
func newFilesListApp(t *testing.T, n, h int) (*App, *Driver) {
	t.Helper()
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	a, err := New(store, Options{FS: pathpicker.OSFS{}, Now: func() time.Time { return now }, DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	for i := range n {
		if err := a.files.frecency.Record(fmt.Sprintf("/files/p%02d", i), false, now.Add(-time.Duration(i)*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	a.refreshFilesPaths()
	d := NewDriver(a, 120, h)
	d.Keys("g", "d")
	if a.Focus() != views.FilesListID {
		t.Fatalf("g d focused %q, want %s", a.Focus(), views.FilesListID)
	}
	d.Frame()
	return a, d
}

// TestPageListSelectionStaysInView: a page list drawn shorter than the
// table's default page size (10) draws the selected row on screen,
// ui.scrolloff rows (clamped to half the view) from both edges, going down
// and up, and the table takes the drawn height as its page size (the step of
// ctrl+d / ctrl+f).
func TestPageListSelectionStaysInView(t *testing.T) {
	a, d := newFilesListApp(t, 40, 16)
	pad := a.scrollOff()
	walk := func(key string, steps int) {
		t.Helper()
		for i := range steps {
			d.Keys(key)
			lines := strings.Split(d.Frame(), "\n")
			r := a.State().Layout.Rects[views.FilesListID]
			rows := r.H - 2 // the header and its rule
			drawn := lines[min(r.Y+2, len(lines)):min(r.Y+r.H, len(lines))]
			tbl := a.files.list
			sel, _ := tbl.FocusedRow()
			pos := slices.IndexFunc(drawn, func(l string) bool { return strings.Contains(l, sel.ID) })
			if pos < 0 {
				t.Fatalf("%s #%d: selected %s is not drawn in the list rows:\n%s", key, i+1, sel.ID, strings.Join(drawn, "\n"))
			}
			p := min(pad, max(0, (rows-1)/2))
			total, c := len(tbl.Items()), tbl.SelectedIdx
			if pos < min(p, c) || rows-1-pos < min(p, total-1-c) {
				t.Fatalf("%s #%d: selected row %d drawn on list row %d of %d, want %d rows of margin", key, i+1, c, pos, rows, p)
			}
			if tbl.PageSize != rows {
				t.Fatalf("%s #%d: table page size %d, want the drawn %d rows", key, i+1, tbl.PageSize, rows)
			}
		}
	}
	walk("j", 30)
	walk("k", 25)
}

// openLongPicker pushes a 60-item picker (item-00 ...) through the app's
// picker funnel.
func openLongPicker(t *testing.T, a *App, d *Driver) *picker.Model {
	t.Helper()
	items := make([]picker.Item, 60)
	for i := range items {
		items[i] = picker.Item{ID: fmt.Sprint(i), Title: fmt.Sprintf("item-%02d", i)}
	}
	pm := picker.New("Long", items)
	a.Shell.State = a.pushModal(a.Shell.State, a.newPickerModal(pm, modal.PickerOptions{ID: "long-picker"}))
	d.Frame()
	return pm
}

// pickerRowOf returns the drawn row of the selected item among the item rows
// of picker pm (node id) and the number of item rows drawn.
func pickerRowOf(t *testing.T, a *App, d *Driver, pm *picker.Model, id string) (pos, rows int) {
	t.Helper()
	lines := strings.Split(d.Frame(), "\n")
	r := a.State().Layout.Rects[id]
	want := fmt.Sprintf("item-%02d", pm.SelectedIdx)
	pos = -1
	for _, l := range lines[r.Y:min(r.Y+r.H, len(lines))] {
		if !strings.Contains(l, "item-") {
			continue
		}
		if strings.Contains(l, want) {
			pos = rows
		}
		rows++
	}
	if pos < 0 {
		t.Fatalf("selected %s is not drawn in picker %s", want, id)
	}
	return pos, rows
}

// TestPickerScrollOff: a 60-item picker in a short popup keeps the cursor
// the popup margin (clamped to half the view) from both edges going down and
// up; ui.modalScrolloff=0 and nav.scrollFollowTrait=false give flush pickers
// while page lists keep ui.scrolloff.
func TestPickerScrollOff(t *testing.T) {
	for _, tc := range []struct {
		name     string
		settings map[string]any
		pad      int
	}{
		{"modalScrolloff=-1", nil, 5},
		{"modalScrolloff=0", map[string]any{SetModalScrollOff: 0}, 0},
		{"scrollFollowTrait=false", map[string]any{SetScrollFollowTrait: false}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _ := demo(t)
			maps.Copy(a.cfg.userSettings, tc.settings)
			a.reloadSettings()
			d := NewDriver(a, 100, 22)
			pm := openLongPicker(t, a, d)
			flush := false
			step := func(key string, i int) {
				t.Helper()
				d.Keys(key)
				pos, rows := pickerRowOf(t, a, d, pm, a.State().ActiveFrame().FocusID)
				p := min(tc.pad, (rows-1)/2)
				c, total := pm.SelectedIdx, len(pm.Items)
				if pos < min(p, c) || rows-1-pos < min(p, total-1-c) {
					t.Fatalf("%s #%d: item %d drawn on row %d of %d, want %d rows of margin", key, i, c, pos, rows, p)
				}
				if c < total-1 && c > 0 && (pos == rows-1 || pos == 0) {
					flush = true
				}
			}
			for i := range 45 {
				step("j", i+1)
			}
			for i := range 30 {
				step("k", i+1)
			}
			if flush != (tc.pad == 0) {
				t.Fatalf("cursor reached an edge mid-list = %v, want %v", flush, tc.pad == 0)
			}
			if got := a.viewportConfigFor(views.FilesListID); got != 5 {
				t.Fatalf("page list margin = %d, want ui.scrolloff 5", got)
			}
		})
	}
}

// fakeViewport records the viewport values it is given.
type fakeViewport struct{ scrollOff, height int }

func (f *fakeViewport) SetScrollOff(n int)      { f.scrollOff = n }
func (f *fakeViewport) SetViewportHeight(h int) { f.height = h }

// fakeViewportList is a registered filterable list with a viewport.
type fakeViewportList struct{ fakeViewport }

func (*fakeViewportList) Filter(string, traits.MatchMode) bool { return true }
func (*fakeViewportList) FilterQuery() string                  { return "" }
func (*fakeViewportList) FilterMode() traits.MatchMode         { return "" }
func (*fakeViewportList) FilterError() string                  { return "" }
func (*fakeViewportList) IsFiltered() bool                     { return false }

// fakeViewportModal is an open modal with a viewport.
type fakeViewportModal struct{ fakeViewport }

func (*fakeViewportModal) ID() string                       { return "fake-viewport-modal" }
func (*fakeViewportModal) Mode() string                     { return ModePicker }
func (*fakeViewportModal) Scope() string                    { return "fake" }
func (*fakeViewportModal) FocusID() string                  { return "fake-viewport-modal.body" }
func (*fakeViewportModal) View(int, int) ui.ViewNode        { return ui.ViewNode{ID: "fake-viewport-modal"} }
func (*fakeViewportModal) Handle(core.Command) modal.Result { return modal.Result{} }
func (*fakeViewportModal) OnClose(modal.CloseReason)        {}

// TestScrollOffReachesEveryViewport: after a ui.scrolloff change, every open
// modal and every registered filterable that implements
// traits.ViewportConfigurable has the new margin.
func TestScrollOffReachesEveryViewport(t *testing.T) {
	for _, n := range []int{5, 0} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			a, d := demo(t)
			list := &fakeViewportList{}
			a.registerFilterable("fake.viewport.list", list)
			fm := &fakeViewportModal{}
			a.Shell.State = a.pushModal(a.Shell.State, fm)
			pm := openLongPicker(t, a, d)
			a.cfg.userSettings[SetScrollOff] = 7
			a.reloadSettings()
			a.cfg.userSettings[SetScrollOff] = n
			a.reloadSettings()
			if list.scrollOff != n || fm.scrollOff != n || pm.ScrollOff != n || a.files.list.ScrollOff != n {
				t.Fatalf("ui.scrolloff=%d: list %d, modal %d, picker %d, Files %d", n, list.scrollOff, fm.scrollOff, pm.ScrollOff, a.files.list.ScrollOff)
			}
			if off, _ := a.modals.ScrollOff(); off != n {
				t.Fatalf("ui.scrolloff=%d: modal stack margin %d", n, off)
			}
		})
	}
}

// TestSideScrollOffSetting: ui.sidescrolloff reaches the renderer.
func TestSideScrollOffSetting(t *testing.T) {
	for _, n := range []int{3, 0} {
		a, _ := demo(t)
		a.cfg.userSettings[SetSideScrollOff] = n
		a.reloadSettings()
		if got := a.Shell.Renderer.SideScrollOff; got != n {
			t.Fatalf("ui.sidescrolloff=%d: renderer SideScrollOff %d", n, got)
		}
	}
}
