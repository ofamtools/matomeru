package app

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// openOutlineOn opens the Outline modal with the cursor on ref.
func openOutlineOn(t *testing.T, a *App, ref core.Ref) *Driver {
	t.Helper()
	d := NewDriver(a, 120, 40)
	d.Keys("2", "T")
	if a.Modal() != "outline" {
		t.Fatalf("outline did not open: modal=%q", a.Modal())
	}
	a.trees.outlineModel().Reveal(ref.ID)
	return d
}

func editing(t *testing.T, a *App) (value string, cursor int, target string) {
	t.Helper()
	ed := a.trees.activeEdit()
	if a.Mode() != ModeOutlineEdit || ed == nil {
		t.Fatalf("not editing: mode=%q", a.Mode())
	}
	return ed.Value(), ed.Cursor(), ed.TargetID
}

func countTasks(t *testing.T, store *data.Store) int {
	t.Helper()
	res, err := store.Query(data.Query{Kind: data.KindTask})
	if err != nil {
		t.Fatal(err)
	}
	return len(res.Items)
}

// shift+enter inserts a line break whether the terminal reports it as Enter
// or keypad Enter (Ghostty's `text:\x1b[57414;2u`); alt+enter (a terminal
// mapping shift+enter to `\x1b\r`) does too.
func TestOutlineEditLineBreakKeys(t *testing.T) {
	a, _, kids := seedOutlineSiblings(t, 1)
	d := openOutlineOn(t, a, kids[0])
	d.Keys("a")
	d.Send(tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModShift})
	d.Send(tea.KeyPressMsg{Code: tea.KeyKpEnter, Mod: tea.ModShift})
	d.Send(tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModAlt})
	if v, _, _ := editing(t, a); v != "Kid 01\n\n\n" {
		t.Fatalf("value = %q, want three line breaks", v)
	}
}

// Enter then Backspace on the empty new task removes it and edits the task
// it came from again, cursor at its end.
func TestOutlineBackspaceRemovesEmptyNewTask(t *testing.T) {
	a, store, kids := seedOutlineSiblings(t, 3)
	before := countTasks(t, store)
	d := openOutlineOn(t, a, kids[1])
	d.Keys("a", "enter")
	if v, _, _ := editing(t, a); v != "" {
		t.Fatalf("enter did not open an empty new task: %q", v)
	}
	d.Keys("backspace")
	v, cur, target := editing(t, a)
	if target != kids[1].ID || v != "Kid 02" || cur != len("Kid 02") {
		t.Fatalf("after backspace: target=%s value=%q cursor=%d, want Kid 02 at its end", target, v, cur)
	}
	d.Keys("esc")
	if n := countTasks(t, store); n != before {
		t.Fatalf("tasks = %d, want %d", n, before)
	}

	setSettingForTest(t, a, SetOutlineBackspaceRemovesEmptyNew, false)
	d.Keys("a", "enter", "backspace")
	if v, _, target := editing(t, a); v != "" || target != kids[1].ID {
		t.Fatalf("opt-out: backspace left the empty new task? value=%q", v)
	}
}

// Escape on an empty new task at the end of a long outline lands on the
// task the owner came from, for a typed task and for an existing one.
func TestOutlineEscapeOnEmptyNewTaskLandsOnOrigin(t *testing.T) {
	a, _, kids := seedOutlineSiblings(t, 40)
	d := openOutlineOn(t, a, kids[39])
	om := a.trees.outlineModel()
	d.Keys("a", "enter", "esc")
	if om.SelectedID != kids[39].ID || a.Mode() != ModeOutline {
		t.Fatalf("esc on empty new task: sel=%s mode=%s, want %s", om.SelectedID, a.Mode(), kids[39].ID)
	}
	d.Keys("o")
	d.Type("Typed")
	d.Keys("enter", "esc")
	if got := a.title(core.Ref{Kind: data.KindTask, ID: om.SelectedID}); got != "Typed" {
		t.Fatalf("esc after typed task: on %q, want Typed", got)
	}
	d.Keys("a", "enter", "ctrl+c")
	if got := a.title(core.Ref{Kind: data.KindTask, ID: om.SelectedID}); got != "Typed" {
		t.Fatalf("ctrl+c on empty new task: on %q, want Typed", got)
	}
}

// Readline motions spill across tasks at the edges, both ways and
// vertically; outline.editSpill off keeps them inside the task.
func TestOutlineEditMotionsSpillAcrossTasks(t *testing.T) {
	a, store, kids := seedOutlineSiblings(t, 3)
	d := openOutlineOn(t, a, kids[1])
	d.Keys("i") // cursor 0 on Kid 02
	d.Type("x")
	d.Keys("ctrl+a", "ctrl+b")
	if _, cur, target := editing(t, a); target != kids[0].ID || cur != len("Kid 01") {
		t.Fatalf("ctrl+b at start: target=%s cursor=%d, want Kid 01 at its end", target, cur)
	}
	if rec, _ := store.Get(kids[1]); rec.Text("title") != "xKid 02" {
		t.Fatalf("spill did not save the task left: %q", rec.Text("title"))
	}
	d.Keys("ctrl+f")
	if _, cur, target := editing(t, a); target != kids[1].ID || cur != 0 {
		t.Fatalf("ctrl+f at end: target=%s cursor=%d, want Kid 02 at 0", target, cur)
	}
	d.Keys("ctrl+e", "right")
	if _, _, target := editing(t, a); target != kids[2].ID {
		t.Fatalf("right at end: target=%s, want Kid 03", target)
	}
	d.Keys("up")
	if _, _, target := editing(t, a); target != kids[1].ID {
		t.Fatalf("up on one-line task: target=%s, want Kid 02", target)
	}
	d.Keys("down")
	if _, _, target := editing(t, a); target != kids[2].ID {
		t.Fatalf("down on one-line task: target=%s, want Kid 03", target)
	}
	// Up inside a multi-line task moves a line first.
	d.Keys("ctrl+e", "shift+enter")
	d.Type("two")
	d.Keys("up")
	if v, cur, target := editing(t, a); target != kids[2].ID || cur != 3 {
		t.Fatalf("up on line 2: target=%s value=%q cursor=%d, want line 1 col 3", target, v, cur)
	}

	setSettingForTest(t, a, SetOutlineEditSpill, false)
	d.Keys("ctrl+a", "ctrl+b", "up")
	if _, cur, target := editing(t, a); target != kids[2].ID || cur != 0 {
		t.Fatalf("opt-out: target=%s cursor=%d, want Kid 03 at 0", target, cur)
	}
}
