package app

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/ptyhost"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/widgets/input"
)

// browseTo opens the index page of a record's noun and puts the selection
// on the record, as "g n", the noun and j/k would.
func browseTo(t *testing.T, a *App, d *Driver, rec data.Record) {
	t.Helper()
	d.Keys("g", "n", "/")
	d.Type(strings.ToLower(a.schema(rec.Kind).Plural))
	d.Keys("enter")
	id, kind, ok := a.pageIndexTable(a.Space())
	if a.Modal() != "" || !ok || kind != rec.Kind {
		t.Fatalf("g n did not open %s (modal %q, page %q)", rec.Kind, a.Modal(), a.Space())
	}
	if !selectRow(a.records(id, kind), data.RefText(rec.Ref())) {
		t.Fatalf("%s is not in its index", data.RefText(rec.Ref()))
	}
	a.viewMemo.gen++
}

func mkRec(t *testing.T, a *App, kind string, fields map[string]any) data.Record {
	t.Helper()
	rec, _, err := a.Store.Create(data.CreateInput{Kind: kind, Fields: fields}, User)
	if err != nil {
		t.Fatal(err)
	}
	return *rec
}

func pickerIDs(a *App, modal string) []string {
	var ids []string
	if pm := a.activePicker(modal); pm != nil {
		for _, it := range pm.Model().Items {
			ids = append(ids, it.ID)
		}
	}
	return ids
}

func panesWithRole(t *testing.T, a *App, role string) []data.Record {
	t.Helper()
	res, err := a.Store.Query(data.Query{Kind: data.KindPane, IncludeArchived: true})
	if err != nil {
		t.Fatal(err)
	}
	return slices.DeleteFunc(res.Items, func(r data.Record) bool { return r.Text("role") != role })
}

// y lists every value of the focused record, whatever its noun, each shown
// as it will be copied; y y copies the main one without the picker.
func TestYankPicker(t *testing.T) {
	a, d := demoLegacy(t)
	task := titled(t, a, data.KindTask, "ochazuke-v2")
	browseTo(t, a, d, mkRec(t, a, data.KindNote, map[string]any{"title": "placeholder"})) // any noun but tasks, then back
	browseTo(t, a, d, task)

	d.Keys("y")
	if a.Modal() != "yank" || a.Mode() != ModePicker {
		t.Fatalf("y did not open the yank picker (modal %q, mode %q)", a.Modal(), a.Mode())
	}
	ids := pickerIDs(a, "yank")
	for _, want := range []string{"title", "defaultDir", "repo", "workStatus", "ref", "id", "json", "markdown"} {
		if !slices.Contains(ids, want) {
			t.Errorf("the yank picker of a task has no %q: %v", want, ids)
		}
	}
	if ids[0] != "ref" {
		t.Fatalf("ref is not first by default: %v", ids)
	}
	if frame := d.Frame(); !strings.Contains(frame, "Yank from ochazuke-v2") || !strings.Contains(frame, "~/proj/ochazuke-next") {
		t.Fatalf("the picker does not show what it copies:\n%s", frame)
	}
	d.Keys("/")
	d.Type("repo")
	if it, ok := a.activePicker("yank").Model().Focused(); !ok || it.ID != "repo" {
		t.Fatalf("typing repo focuses %+v", it)
	}
	// The preview is exactly the text that is copied.
	if !strings.Contains(d.Frame(), "ochazuke") {
		t.Fatalf("no preview:\n%s", d.Frame())
	}
	d.Keys("enter")
	if a.Modal() != "" || a.Register(core.RegUnnamed) != "ochazuke" || a.Register(core.RegYank) != "ochazuke" || a.Register(core.RegClipboard) != "ochazuke" {
		t.Fatalf("picking repo yanked %q / %q / %q (modal %q)", a.Register(core.RegUnnamed), a.Register(core.RegYank), a.Register(core.RegClipboard), a.Modal())
	}
	if a.rt.live.clipboard != "ochazuke" || !slices.ContainsFunc(a.Shell.LastEffects, func(e core.Effect) bool {
		c, ok := e.(core.CustomEffect)
		return ok && c.Kind == effectClipboard && c.Data == "ochazuke"
	}) {
		t.Fatalf("the yank did not go to the clipboard: %+v", a.Shell.LastEffects)
	}

	d.Keys("y", "y")
	wantRef := data.RefText(task.Ref())
	regVal, _ := a.RegisterValue(core.RegUnnamed)
	if a.Modal() != "" || a.Register(core.RegUnnamed) != wantRef || !regVal.HasRefs() || !strings.Contains(a.Status(), "yanked task") {
		t.Fatalf("y y yanked %q (refs=%v, modal %q, status %q)", a.Register(core.RegUnnamed), regVal.Refs, a.Modal(), a.Status())
	}
	d.Keys("y", "/")
	d.Type("json")
	d.Keys("enter")
	if text := a.Register(core.RegUnnamed); !strings.Contains(text, `"kind": "task"`) || !strings.Contains(text, task.ID) {
		t.Fatalf("json = %s", text)
	}
	d.Keys("y", "/")
	d.Type("markdown")
	d.Keys("enter")
	if text := a.Register(core.RegUnnamed); !strings.HasPrefix(text, "# ochazuke-v2\n") || !strings.Contains(text, "- repo: ochazuke") {
		t.Fatalf("markdown = %s", text)
	}

	// A pane: the same key, the pane's own values.
	d.Keys("1", "y")
	ids = pickerIDs(a, "yank")
	for _, want := range []string{"title", "cwd", "pid", "ref"} {
		if !slices.Contains(ids, want) {
			t.Errorf("the yank picker of a pane has no %q: %v", want, ids)
		}
	}
	d.Keys("/")
	d.Type("pid")
	d.Keys("enter")
	if a.Register(core.RegUnnamed) != "48211" {
		t.Fatalf("pid = %q", a.Register(core.RegUnnamed))
	}
}

// q and a letter records the keys pressed, @ and the letter replays them
// through the engine, and the special registers follow what the owner does.
func TestRegistersAndMacros(t *testing.T) {
	a, d := demoLegacy(t)
	a.cfg.userSettings[SetWorkTasksLayout] = WorkTasksLayoutTable
	a.reloadSettings()
	d.Keys("2")
	tbl := func() int { return a.nav.tables[workTable].SelectedIdx }
	start := tbl()
	d.Keys("q", "a")
	if reg, on := a.nav.Macros.Recording(); !on || reg != 'a' || !strings.Contains(a.Status(), "recording @a") {
		t.Fatalf("q a did not start recording (status %q)", a.Status())
	}
	d.Keys("j", "j", "q")
	if _, on := a.nav.Macros.Recording(); on {
		t.Fatal("q did not stop the recording")
	}
	if keys, ok := a.nav.Macros.Macro('a'); !ok || len(keys) != 2 || keys[0].Key != "j" {
		t.Fatalf("macro a = %+v", keys)
	}
	if tbl() != start+2 {
		t.Fatalf("recording did not run the keys: row %d", tbl())
	}
	d.Keys("@", "a")
	if tbl() != start+4 {
		t.Fatalf("@ a moved to row %d, want %d", tbl(), start+4)
	}
	d.Keys("@", "@")
	if tbl() != start+6 {
		t.Fatalf("@ @ moved to row %d, want %d", tbl(), start+6)
	}
	d.Keys("@", "z")
	if !strings.Contains(a.Status(), "no macro in @z") || tbl() != start+6 {
		t.Fatalf("@ z: %q", a.Status())
	}
	// A macro that opens an overlay and types into it does so again.
	d.Keys("q", "b", "/")
	d.Type("tier")
	d.Keys("enter", "q")
	if a.nav.tables[workTable].Query != "tier" || a.Register(core.RegSearch) != "tier" {
		t.Fatalf("filter %q, \"/ = %q", a.nav.tables[workTable].Query, a.Register(core.RegSearch))
	}
	d.Keys("/", "ctrl+x", "enter")
	if a.nav.tables[workTable].Query != "" {
		t.Fatal("ctrl+x did not clear the filter")
	}
	d.Keys("@", "b")
	if a.nav.tables[workTable].Query != "tier" || a.Mode() != ModeNormal {
		t.Fatalf("@ b: filter %q, mode %q", a.nav.tables[workTable].Query, a.Mode())
	}
	d.Keys("/", "ctrl+x", "enter")

	// "% is the focused record: its reference, or its file when it has one.
	row, _ := a.nav.tables[workTable].FocusedRow()
	if a.Register(core.RegPath) != row.ID || !strings.HasPrefix(row.ID, "task:") {
		t.Fatalf("\"%% = %q, focused %q", a.Register(core.RegPath), row.ID)
	}
	doc := mkRec(t, a, data.KindDocument, map[string]any{"title": "Plan", "filePath": "/docs/plan.md"})
	browseTo(t, a, d, doc)
	d.Keys("j", "k") // any command: the register follows the focus
	browseTo(t, a, d, doc)
	d.Keys("space")
	if a.Register(core.RegPath) != "/docs/plan.md" {
		t.Fatalf("\"%% on a document = %q", a.Register(core.RegPath))
	}
	// ": is the last command run from the palette.
	d.Keys(":")
	d.Type("archived.toggle")
	d.Keys("enter")
	if a.Register(core.RegCommand) != "archived.toggle" || !a.nav.showArchived {
		t.Fatalf("\": = %q", a.Register(core.RegCommand))
	}
	// The outline is based on the normal mode and keeps q for closing: it
	// does not wait for a register.
	d.Keys("T", "q")
	if a.Modal() != "" || len(a.State().Input.Prefix) != 0 {
		t.Fatalf("q in the outline: modal %q, pending %v", a.Modal(), a.State().Input.Prefix)
	}
	// q is no longer quit: Q is. With confirm.quit=true (default) it prompts first.
	if b := a.activeKeyBindings(a.State()); !slices.ContainsFunc(b, func(x activeBinding) bool { return x.keys == "Q" && x.command == core.CmdAppQuit }) {
		t.Fatal("Q does not quit")
	}
	hasQuit := func() bool {
		return slices.ContainsFunc(a.Shell.LastEffects, func(e core.Effect) bool { _, ok := e.(core.QuitEffect); return ok })
	}
	d.Keys("Q")
	if a.Modal() != "confirm" || a.Mode() != ModeConfirm || hasQuit() {
		t.Fatalf("Q with confirm.quit=true did not open confirm modal: modal=%q mode=%q quit=%v", a.Modal(), a.Mode(), hasQuit())
	}
	d.Keys("n")
	if a.Modal() != "" || hasQuit() {
		t.Fatalf("n did not cancel quit confirm: modal=%q quit=%v", a.Modal(), hasQuit())
	}
	d.Keys("Q", "esc")
	if a.Modal() != "" || hasQuit() {
		t.Fatalf("esc did not cancel quit confirm: modal=%q quit=%v", a.Modal(), hasQuit())
	}
	d.Keys("Q", "y")
	if a.Modal() != "" || !hasQuit() {
		t.Fatalf("Q y did not confirm quit: modal=%q quit=%v", a.Modal(), hasQuit())
	}
	// With confirm.quit=false, Q quits immediately without opening the confirm modal.
	a.cfg.userSettings[SetConfirmQuit] = false
	a.reloadSettings()
	d.Keys("Q")
	if a.Modal() != "" || !hasQuit() {
		t.Fatalf("Q with confirm.quit=false did not quit immediately: modal=%q quit=%v", a.Modal(), hasQuit())
	}
}

const guideDoc = "# Guide\n\nRead [the other one](other.md#second-part) or [the site](https://ofam.dev/guide).\n\n" +
	"## Install\n\n```sh\ngo install ofam.dev/matomeru/cmd/mtm@latest\n```\n\n## Use\n\nPress `o`.\n"

// o opens what the focused record points at with the first handler whose
// rule matches; O offers every one that does. The reader has contents,
// links that go back through the handlers, and a code-block yank.
func TestOpenHandlersAndMarkdownReader(t *testing.T) {
	t.Setenv("EDITOR", "vim")
	a, d := demoLegacy(t)
	dir := t.TempDir()
	guide := filepath.Join(dir, "guide.md")
	for name, text := range map[string]string{"guide.md": guideDoc, "other.md": "# Other\n\nFirst.\n\n## Second part\n\nSecond.\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	a.cfg.Handlers.IsDir = func(p string) bool { return p == dir || strings.HasSuffix(p, "-next") }
	doc := mkRec(t, a, data.KindDocument, map[string]any{"title": "Guide", "filePath": guide})
	note := mkRec(t, a, data.KindNote, map[string]any{"title": "Inline", "body": "# Inline note\n\nKept in the record.\n"})

	browseTo(t, a, d, doc)
	d.Keys("o")
	reader := a.activeMarkdown("reader")
	if a.Modal() != "reader" || a.Mode() != ModeReader || reader == nil {
		t.Fatalf("o on a document with a .md file did not open the reader (modal %q, status %q)", a.Modal(), a.Status())
	}
	md := reader.Model()
	if len(md.Headings) != 3 || len(md.Links) != 2 || len(md.CodeBlocks) != 1 || !md.ShowTOC {
		t.Fatalf("reader: %d headings, %d links, %d code blocks, toc %v", len(md.Headings), len(md.Links), len(md.CodeBlocks), md.ShowTOC)
	}
	if frame := d.Frame(); !strings.Contains(frame, "Contents") || !strings.Contains(frame, "Install") || !strings.Contains(frame, "guide.md") {
		t.Fatalf("the reader's frame:\n%s", frame)
	}
	d.Keys("t")
	if md.ShowTOC || strings.Contains(d.Frame(), "Contents") {
		t.Fatal("t did not hide the contents")
	}
	d.Keys("t", ")")
	if h, _ := md.CurrentHeading(); h.Text != "Install" {
		t.Fatalf("] went to %q", h.Text)
	}
	d.Keys("y")
	if got := a.Register(core.RegUnnamed); !strings.Contains(got, "go install ofam.dev/matomeru/cmd/mtm@latest") || !strings.Contains(a.Status(), "yanked code block") {
		t.Fatalf("y yanked %q (%q)", got, a.Status())
	}
	// A link to another Markdown file opens in the reader, at its anchor.
	d.Keys("enter")
	if reader.Model().Title != "other.md" || reader.BackLen() != 1 {
		t.Fatalf("enter on the first link: title %q, status %q", reader.Model().Title, a.Status())
	}
	if h, _ := reader.Model().CurrentHeading(); h.Text != "Second part" {
		t.Fatalf("the anchor went to %q", h.Text)
	}
	d.Keys("backspace")
	if reader.Model().Title != "guide.md" || reader.BackLen() != 0 {
		t.Fatalf("backspace: title %q", reader.Model().Title)
	}
	// A link to a URL goes to the handler of URLs: the system's opener, as a run.
	d.Keys("tab", "enter")
	want := systemOpener() + " https://ofam.dev/guide"
	if run, err := a.Store.GetByField(data.KindRun, "command", want); err != nil || run.Text("title") != "open https://ofam.dev/guide" {
		t.Fatalf("the URL link did not start %q: %v (status %q)", want, err, a.Status())
	}
	d.Keys("q")
	if a.Modal() != "" || a.activeMarkdown("reader") != nil || a.Mode() != ModeNormal {
		t.Fatalf("q did not close the reader (modal %q)", a.Modal())
	}

	// O: every handler that matches, and Copy Path.
	browseTo(t, a, d, doc)
	d.Keys("O")
	if ids := pickerIDs(a, "openwith"); a.Modal() != "openwith" || len(ids) != 3 || ids[2] != copyPathID {
		t.Fatalf("O offers %v (modal %q)", ids, a.Modal())
	}
	if frame := d.Frame(); !strings.Contains(frame, "markdown-reader") || !strings.Contains(frame, "side-vim") || !strings.Contains(frame, "Copy Path") {
		t.Fatalf("open with:\n%s", frame)
	}
	d.Keys("/")
	d.Type("copy")
	d.Keys("enter")
	if a.Register(core.RegUnnamed) != guide || a.Modal() != "" {
		t.Fatalf("Copy Path yanked %q", a.Register(core.RegUnnamed))
	}
	d.Keys("O", "/")
	d.Type("side")
	d.Keys("enter")
	side := panesWithRole(t, a, data.RoleSideVim)
	if len(side) != 1 || side[0].Text("command") != "vim "+guide || side[0].Text("cwd") != dir || a.Space() != SpacePanes || a.Mode() != ModeTerminal {
		t.Fatalf("side-vim: %+v (space %q, mode %q, status %q)", side, a.Space(), a.Mode(), a.Status())
	}
	d.Keys("ctrl+a", "d")

	// A note kept inline opens in the reader too; it has no path to copy.
	browseTo(t, a, d, note)
	d.Keys("O")
	if ids := pickerIDs(a, "openwith"); len(ids) != 1 {
		t.Fatalf("O on an inline note offers %v", ids)
	}
	d.Keys("esc", "esc", "o")
	inlineReader := a.activeMarkdown("reader")
	if a.Modal() != "reader" || inlineReader == nil || inlineReader.Model().Title != "Inline" || !strings.Contains(d.Frame(), "Kept in the record.") {
		t.Fatalf("o on a note (modal %q):\n%s", a.Modal(), d.Frame())
	}
	d.Keys("esc", "esc")

	// A pane's directory goes to the path picker; a task, with nothing to
	// open, keeps o for sorting.
	d.Keys("1", "h", "h", "o")
	if a.Modal() != "path" {
		t.Fatalf("o on a pane with a directory: modal %q, status %q", a.Modal(), a.Status())
	}
	d.Keys("esc", "esc")
	a.cfg.userSettings[SetWorkTasksLayout] = WorkTasksLayoutTable
	a.reloadSettings()
	browseTo(t, a, d, titled(t, a, data.KindTask, "ochazuke-v2"))
	d.Keys("o")
	if a.Modal() != "" || a.nav.tables[a.Focus()].SortField != "title" {
		t.Fatalf("o on a task: modal %q, sort %q", a.Modal(), a.nav.tables[a.Focus()].SortField)
	}
}

// A handlers.json is laid over the default rules.
func TestHandlersConfig(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "matomeru-next")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	rules := `[
  // a reader of my own, ahead of the built-in one
  {"name": "glow", "match": "*.md", "command": "glow -p {target}", "priority": 500},
]`
	if err := os.WriteFile(filepath.Join(dir, handlersFileName), []byte(rules), 0o600); err != nil {
		t.Fatal(err)
	}
	a, d := configured(t, dir)
	setSettingForTest(t, a, SetExplorerGnOpens, "picker") // this test drives the noun picker on g n
	doc := mkRec(t, a, data.KindDocument, map[string]any{"title": "Guide", "filePath": "/docs/guide.md"})
	d.Keys("2")
	browseTo(t, a, d, doc)
	d.Keys("o")
	pane, err := a.Store.GetByField(data.KindPane, "command", "glow -p /docs/guide.md")
	if err != nil || pane.Text("title") != "glow: guide.md" || pane.Text("cwd") != "/docs" || a.Space() != SpacePanes {
		t.Fatalf("the exec handler did not open a pane: %v (status %q)", err, a.Status())
	}
	if task, has := pane.RefField("task"); has {
		t.Fatalf("a document with no task gave the pane %v", task)
	}

	// A "shell" handler runs in the background without creating a pane or stealing space focus.
	shellDir := t.TempDir()
	shellRules := `[{"name": "mdoc", "match": "*.md", "kind": "shell", "command": "mdoc {target}", "priority": 200}]`
	if err := os.WriteFile(filepath.Join(shellDir, handlersFileName), []byte(shellRules), 0o600); err != nil {
		t.Fatal(err)
	}
	sa, sd := configured(t, shellDir)
	setSettingForTest(t, sa, SetExplorerGnOpens, "picker")
	sdoc := mkRec(t, sa, data.KindDocument, map[string]any{"title": "Spec", "filePath": "/docs/spec.md"})
	sd.Keys("2")
	browseTo(t, sa, sd, sdoc)
	docs := sa.Space()
	sd.Keys("o")
	if sa.Space() != docs {
		t.Fatalf("shell handler switched space to %q, want %q", sa.Space(), docs)
	}
	if _, err := sa.Store.GetByField(data.KindPane, "command", "mdoc /docs/spec.md"); err == nil {
		t.Fatal("shell handler unexpectedly created a terminal pane")
	}
	if runRec, err := sa.Store.GetByField(data.KindRun, "command", "mdoc /docs/spec.md"); err != nil || runRec.Text("cwd") != "/docs" {
		t.Fatalf("shell handler did not record background run: %+v err=%v (status %q)", runRec, err, sa.Status())
	}

	// The daemon switch is read from settings.json; it has no row in the form.
	if a.cfg.Settings.Bool(setTerminalDaemon, false) {
		t.Fatal("terminal.daemon is on by default")
	}
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"terminal.daemon": true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if on, err := New(a.Store, Options{ConfigDir: dir}); err != nil || len(on.Warnings) != 0 || !on.cfg.Settings.Bool(setTerminalDaemon, false) {
		t.Fatalf("terminal.daemon from settings.json: %v", err)
	}

	// A file that cannot be read is a warning; the default rules still work.
	if err := os.WriteFile(filepath.Join(dir, handlersFileName), []byte(`[{"name": "nameless"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	b, err := New(a.Store, Options{ConfigDir: dir})
	if err != nil || len(b.Warnings) != 1 || !strings.Contains(b.Warnings[0], handlersFileName) || len(b.cfg.Handlers.Match("x.md")) != 2 {
		t.Fatalf("warnings %v, err %v", b.Warnings, err)
	}
}

// stubHost is a Host that only remembers what was opened and typed.
type stubHost struct {
	mu     sync.Mutex
	opened map[string][]string // id -> cmd, cwd
	typed  map[string]string
	size   map[string][2]int
}

func (h *stubHost) Open(id, cmd, cwd string, cols, rows int) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.opened == nil {
		h.opened, h.typed, h.size = map[string][]string{}, map[string]string{}, map[string][2]int{}
	}
	if _, dup := h.opened[id]; dup {
		return errors.New("already open")
	}
	h.opened[id], h.size[id] = []string{cmd, cwd}, [2]int{cols, rows}
	return nil
}

func (h *stubHost) Write(id string, b []byte) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.typed[id] += string(b)
	return nil
}

func (h *stubHost) Resize(id string, cols, rows int) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.size[id] = [2]int{cols, rows}
	return nil
}

func (h *stubHost) Snapshot(id string) (ptyhost.Frame, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.opened[id]; !ok {
		return ptyhost.Frame{}, false
	}
	return ptyhost.Frame{ID: id, Lines: []string{"session " + id + " $ " + h.typed[id]}, Plain: []string{"session " + id},
		Cols: h.size[id][0], Rows: h.size[id][1], PID: 4242, Revision: uint64(1 + len(h.typed[id]))}, true
}

func (h *stubHost) Close(id string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.opened, id)
	return nil
}

func (h *stubHost) CloseAll() {}

// The two global scratches are pane records made once, shown as an overlay
// over any space and hidden again with the space and its focus untouched.
func TestGlobalScratches(t *testing.T) {
	t.Setenv("EDITOR", "vim")
	host := &stubHost{}
	dataDir := filepath.Join(t.TempDir(), "share", "matomeru-next")
	a, d := liveApp(t, true, Options{Host: host, DataDir: dataDir})
	enableLegacyPagesForTest(a, SpacePanes)
	before := len(a.rail().Rows)
	d.Keys("2", "j", "j")
	focus, row := a.Focus(), a.nav.tables[workTable].SelectedIdx

	d.Keys("ctrl+a", "S")
	if a.Modal() != "scratch" || a.Mode() != ModeTerminal || a.Space() != SpaceWork {
		t.Fatalf("ctrl+a S: modal %q, mode %q, space %q, status %q", a.Modal(), a.Mode(), a.Space(), a.Status())
	}
	terms := panesWithRole(t, a, data.RoleScratchTerm)
	if len(terms) != 1 || terms[0].Text("title") != "Scratch terminal" {
		t.Fatalf("scratch terminal panes: %+v", terms)
	}
	term := terms[0]
	if got := host.opened[term.ID]; len(got) != 2 || got[0] != "" {
		t.Fatalf("the scratch terminal runs %q, want the shell", got)
	}
	if frame := d.Frame(); !strings.Contains(frame, "Scratch terminal") || !strings.Contains(frame, "session "+term.ID) || !strings.Contains(frame, "global scratch") {
		t.Fatalf("the scratch overlay:\n%s", frame)
	}
	d.Type("ls")
	if host.typed[term.ID] != "ls" {
		t.Fatalf("typing went to %+v", host.typed)
	}

	// The other scratch replaces the one shown; its file is there before the editor is.
	d.Keys("ctrl+a", "V")
	vims := panesWithRole(t, a, data.RoleScratchVim)
	file := filepath.Join(dataDir, "scratch.md")
	if sm := a.activeScratch(); a.Modal() != "scratch" || len(vims) != 1 || sm == nil || sm.paneID != vims[0].ID || len(a.State().Modals) != 1 {
		t.Fatalf("ctrl+a V: modal %q, scratch %+v, vims %d", a.Modal(), a.activeScratch(), len(vims))
	}
	if got := host.opened[vims[0].ID]; len(got) != 2 || got[0] != "vim "+file || got[1] != dataDir || vims[0].Text("filePath") != file {
		t.Fatalf("the scratch editor runs %q on %q", got, vims[0].Text("filePath"))
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("the managed scratch file was not made: %v", err)
	}
	d.Keys("ctrl+a", "V")
	if a.Modal() != "" || a.Space() != SpaceWork || a.Focus() != focus || a.nav.tables[workTable].SelectedIdx != row || a.Mode() != ModeNormal {
		t.Fatalf("hiding the scratch lost the place: modal %q, space %q, focus %q, row %d, mode %q", a.Modal(), a.Space(), a.Focus(), a.nav.tables[workTable].SelectedIdx, a.Mode())
	}

	// Asked for again, from another space: the same pane and the same session.
	d.Keys("3", "ctrl+a", "S")
	if again, sm := panesWithRole(t, a, data.RoleScratchTerm), a.activeScratch(); len(again) != 1 || sm == nil || sm.paneID != term.ID || a.Space() != SpaceRuns {
		t.Fatalf("a second scratch terminal was made: %d (shown %+v)", len(again), sm)
	}
	if !strings.Contains(d.Frame(), "$ ls") {
		t.Fatalf("the session did not survive hiding:\n%s", d.Frame())
	}
	d.Keys("ctrl+a", "d")
	if a.Modal() != "" || a.Space() != SpaceRuns || a.Mode() != ModeNormal {
		t.Fatalf("ctrl+a d: modal %q, space %q, mode %q", a.Modal(), a.Space(), a.Mode())
	}
	// They are ordinary panes: two more rows in the rail, no new noun.
	if got := len(a.rail().Rows); got != before+2 {
		t.Fatalf("the rail has %d panes, want %d", got, before+2)
	}
	if _, ok := a.Store.Registry().Get("scratch"); ok {
		t.Fatal("a scratch noun was registered")
	}

	// The per-pane side panes say what they are and which pane they are beside.
	d.Keys("1")
	selectRow(a.rail(), data.RefText(titled(t, a, data.KindPane, "claude: wave 5B").Ref()))
	a.viewMemo.gen++
	parent, _ := a.SelectedPane()
	d.Keys("ctrl+a", "t")
	sideTerm := panesWithRole(t, a, data.RoleSideTerm)
	if len(sideTerm) != 1 || a.Mode() != ModeTerminal {
		t.Fatalf("ctrl+a t: %d side terminals, mode %q, status %q", len(sideTerm), a.Mode(), a.Status())
	}
	if ref, _ := sideTerm[0].RefField("parentPane"); ref != parent.Ref() || sideTerm[0].Text("cwd") != parent.Text("cwd") {
		t.Fatalf("side terminal: parentPane %v, cwd %q", ref, sideTerm[0].Text("cwd"))
	}
	if task, _ := sideTerm[0].RefField("task"); task.ID == "" {
		t.Fatal("the side terminal lost its pane's task")
	}
	d.Keys("ctrl+a", "v")
	sideVim := panesWithRole(t, a, data.RoleSideVim)
	if len(sideVim) != 1 || sideVim[0].Text("command") == "" {
		t.Fatalf("ctrl+a v: %+v", sideVim)
	}
	if ref, _ := sideVim[0].RefField("parentPane"); ref != parent.Ref() {
		t.Fatalf("side editor: parentPane %v, want %v", ref, parent.Ref())
	}
}

// Without a live terminal a scratch still opens: what is typed is kept.
func TestScratchWithoutHost(t *testing.T) {
	a, d := demoLegacy(t)
	d.Keys("ctrl+a", "S")
	if a.Modal() != "scratch" || a.Mode() != ModeTerminal {
		t.Fatalf("modal %q, mode %q", a.Modal(), a.Mode())
	}
	d.Type("ls")
	d.Keys("enter")
	sm := a.activeScratch()
	if sm == nil || !slices.Contains(a.termOf(sm.paneID).lines, "❯ ls") || !strings.Contains(d.Frame(), "❯ ls") {
		t.Fatalf("typed lines %v", a.termOf(sm.paneID).lines)
	}
	d.Keys("ctrl+a", "S")
	if a.Modal() != "" || a.Space() != SpacePanes {
		t.Fatalf("modal %q, space %q", a.Modal(), a.Space())
	}
}

// R on a signal drafts a rule from it; sending the form makes the rule and
// applies every rule to what is still unreviewed.
func TestRuleFromSignal(t *testing.T) {
	a, d := demo(t)
	var bots []data.Record
	for _, title := range []string{"Bump a", "Bump b", "Bump c"} {
		bots = append(bots, mkRec(t, a, data.KindSignal, map[string]any{"title": title, "source": "github", "author": "dependabot[bot]", "eventKind": "pull_request"}))
	}
	human := mkRec(t, a, data.KindSignal, map[string]any{"title": "Can you look?", "source": "github", "author": "kmo"})
	browseTo(t, a, d, bots[1])
	if !strings.Contains(d.Frame(), "R triage.rule.from-signal") {
		t.Fatalf("the footer does not offer R on a signal:\n%s", d.Frame())
	}
	d.Keys("R")
	launchMod := a.activeLaunchForm()
	if a.Modal() != "launch" || launchMod == nil || len(launchMod.Model().Specs) != 3 {
		t.Fatalf("R did not open the three-line form (modal %q, status %q)", a.Modal(), a.Status())
	}
	fm := launchMod.Model()
	if fm.Values["when"] != `source == "github" && author == "dependabot[bot]"` || fm.Values["action"] != data.ActionMarkNoise {
		t.Fatalf("the draft: %+v", fm.Values)
	}
	if frame := d.Frame(); !strings.Contains(frame, "Rule from Bump b") || !strings.Contains(frame, "dependabot[bot]") {
		t.Fatalf("the form:\n%s", frame)
	}
	d.Keys("ctrl+s")
	if a.Modal() != "" || !strings.Contains(a.Status(), "3 of 4 unreviewed signals cleaned up") {
		t.Fatalf("after ctrl+s: modal %q, status %q", a.Modal(), a.Status())
	}
	rules, err := a.Store.Query(data.Query{Kind: data.KindTriageRule})
	if err != nil || rules.Total != 1 || rules.Items[0].Text("title") != "Noise: github dependabot[bot]" || !rules.Items[0].Bool("enabled") {
		t.Fatalf("rules: %+v, %v", rules.Items, err)
	}
	for _, sig := range bots {
		got, _ := a.Store.Get(sig.Ref())
		if got.Text("triageState") != data.TriageNoise || !got.IsArchived() {
			t.Fatalf("%s was not cleaned up", sig.Text("title"))
		}
	}
	if got, _ := a.Store.Get(human.Ref()); got.Text("triageState") != data.TriageUnreviewed || got.IsArchived() {
		t.Fatal("a signal the rule does not hold for was changed")
	}
	if rows := a.nav.tables[a.Focus()].Filtered(); len(rows) != 1 || !strings.Contains(d.Frame(), "Can you look?") || strings.Contains(d.Frame(), "Bump a") {
		t.Fatalf("the index still lists the noise (%d rows):\n%s", len(rows), d.Frame())
	}
	// R anywhere else does nothing of the kind.
	d.Keys("R")
	if a.Modal() != "launch" {
		t.Fatalf("R on the remaining signal: modal %q", a.Modal())
	}
	d.Keys("esc", "esc")
	browseTo(t, a, d, titled(t, a, data.KindTask, "ochazuke-v2"))
	d.Keys("R")
	if a.Modal() != "" {
		t.Fatalf("R on a task opened %q", a.Modal())
	}
}

// The actions and the modes are tables to look at, from the palette and from
// g n, and an unbound action is bound to a free key from there.
func TestInspectActionsAndModes(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "matomeru-next")
	a, d := configured(t, dir)
	setSettingForTest(t, a, SetExplorerGnOpens, "picker") // this test drives the noun picker on g n
	enableLegacyPagesForTest(a, SpacePanes)
	d.Keys("2", ":")
	d.Type("inspect actions")
	d.Keys("enter")
	inspectMod := a.activePicker("inspect")
	if a.Modal() != "inspect" || a.Mode() != ModeInspect || inspectMod == nil || inspectMod.View(0, 0).Facts["inspecting"] != InspectActions {
		t.Fatalf(": inspect actions: modal %q, mode %q", a.Modal(), a.Mode())
	}
	if frame := d.Frame(); !strings.Contains(frame, "Inspect actions") || !strings.Contains(frame, unboundBadge) {
		t.Fatalf("the actions inspector:\n%s", frame)
	}
	if a.Register(core.RegCommand) != "inspect actions" {
		t.Fatalf("\": = %q", a.Register(core.RegCommand))
	}
	pm := inspectMod.Model()
	if len(pm.Items) != len(ActionsOf(a.bind.bindings, a.bind.specs)) {
		t.Fatalf("%d rows for %d actions", len(pm.Items), len(ActionsOf(a.bind.bindings, a.bind.specs)))
	}
	item := func(id string) (found bool, unbound bool, keys string) {
		for _, it := range a.activePicker("inspect").Model().Items {
			if it.ID == id {
				return true, it.Badges[0].Text == unboundBadge, it.Badges[0].Text
			}
		}
		return false, false, ""
	}
	if found, unbound, keys := item("record.star"); !found || unbound || keys != "m, *, outline: m, outline: *, record-page: m, record-page: *" {
		t.Fatalf("record.star: found %v, unbound %v, keys %q", found, unbound, keys)
	}
	if found, unbound, _ := item(CmdGroupField); !found || !unbound {
		t.Fatalf("%s should start unbound", CmdGroupField)
	}
	d.Keys("j", "j", "/")
	if a.Mode() != ModePickerFilter {
		t.Fatalf("/ in the inspector: mode %q", a.Mode())
	}
	d.Type(CmdGroupField)
	d.Keys("enter")
	if focused, _ := pm.Focused(); a.Mode() != ModeInspect || a.Modal() != "inspect" || focused.ID != CmdGroupField {
		t.Fatalf("the filter: mode %q, focused %q", a.Mode(), focused.ID)
	}
	d.Keys("a")
	if len(a.bind.userBindings) != 1 || a.bind.userBindings[0].Command != CmdGroupField || !strings.Contains(a.Status(), "bound "+CmdGroupField+" to ") {
		t.Fatalf("a did not bind it: %+v (%q)", a.bind.userBindings, a.Status())
	}
	keys := a.bind.userBindings[0].Keys
	if _, unbound, shown := item(CmdGroupField); unbound || shown != strings.Join(keys, " ") {
		t.Fatalf("the row still reads %q after binding to %v", shown, keys)
	}
	saved, err := os.ReadFile(filepath.Join(dir, bindingsFileName))
	if err != nil || !strings.Contains(string(saved), CmdGroupField) {
		t.Fatalf("bindings.json: %v\n%s", err, saved)
	}
	// The key works at once, and is there on the next start.
	d.Keys("esc", "esc")
	d.Keys(keys...)
	if a.Modal() != "" || a.nav.tables[workTable].GroupField == "" {
		t.Fatalf("%v did not group the list (status %q)", keys, a.Status())
	}
	if b, err := New(a.Store, Options{ConfigDir: dir}); err != nil || len(b.Warnings) != 0 || len(b.bind.userBindings) != 1 || !slices.Equal(b.bind.userBindings[0].Keys, keys) {
		t.Fatalf("the next start: %v", err)
	}

	// Modes, from the noun browser.
	d.Keys("g", "n", "/")
	d.Type("inspect modes")
	d.Keys("enter")
	inspectMod = a.activePicker("inspect")
	if a.Modal() != "inspect" || inspectMod == nil || inspectMod.View(0, 0).Facts["inspecting"] != InspectModes || len(inspectMod.Model().Items) != len(Modes()) {
		t.Fatalf("g n modes: modal %q", a.Modal())
	}
	if frame := d.Frame(); !strings.Contains(frame, "Inspect modes") || !strings.Contains(frame, "passthrough") || !strings.Contains(frame, "base global") {
		t.Fatalf("the modes inspector:\n%s", frame)
	}
	before := len(a.bind.userBindings)
	d.Keys("a", "q")
	if len(a.bind.userBindings) != before || a.Modal() != "" {
		t.Fatal("a bound something in the modes inspector, or q did not close it")
	}
	d.Keys("g", "n", "/")
	d.Type("inspect actions") // "actions" alone also matches the action noun
	d.Keys("enter")
	inspectMod = a.activePicker("inspect")
	if a.Modal() != "inspect" || inspectMod == nil || inspectMod.View(0, 0).Facts["inspecting"] != InspectActions {
		t.Fatalf("g n actions: modal %q", a.Modal())
	}

	modes := ModesOf(Modes(), DefaultBindings())
	byName := map[string]ModeInfo{}
	for _, m := range modes {
		byName[m.Name] = m
	}
	if !byName[ModeTerminal].Passthrough || byName[ModeOutline].Base != "browse" || byName[ModeNormal].Bindings < 50 || byName[ModeReader].Bindings == 0 {
		t.Fatalf("modes = %+v", modes)
	}
	for _, what := range InspectKinds {
		v, err := Inspect(what, "")
		if err != nil || !strings.Contains(InspectText(v), "\n") {
			t.Fatalf("Inspect(%s): %v", what, err)
		}
	}
	if _, err := Inspect("nope", ""); err == nil {
		t.Fatal("Inspect of something unknown succeeded")
	}
}

func TestShowEmptySectionNewAndBreadcrumbs(t *testing.T) {
	a, d := demo(t)
	setSettingForTest(t, a, SetShowEmptyMode, ShowEmptyCompact) // only what holds a value
	task := mkRec(t, a, data.KindTask, map[string]any{"title": "schedule target"})
	sub := mkRec(t, a, data.KindTask, map[string]any{"title": "child step", "parent": task.Ref()})

	// Open the task's Show page via the Work index.
	browseTo(t, a, d, task)
	d.Keys("E")
	if a.Focus() != showHeader {
		t.Fatalf("focus = %q, want %q", a.Focus(), showHeader)
	}
	// Step down to the collapsed empty relations fold, expand it, then focus empty Schedules.
	for i := 0; i < 25 && a.Focus() != "show.fold.empty" && a.Focus() != "show.sec.schedule.task"; i++ {
		d.Keys("j")
	}
	if a.Focus() == "show.fold.empty" {
		d.Keys("space")
	}
	for i := 0; i < 25 && a.Focus() != "show.sec.schedule.task"; i++ {
		d.Keys("j")
	}
	if a.Focus() != "show.sec.schedule.task" {
		t.Fatalf("could not focus empty Schedules section (landed on %q)", a.Focus())
	}
	// enter on an empty section explains that n adds.
	d.Keys("enter")
	if !strings.Contains(a.Status(), "press n to add") {
		t.Fatalf("enter on empty section status = %q", a.Status())
	}
	// n opens the New Schedule form pre-filled with task = this task.
	d.Keys("n")
	if rf := a.activeRecordForm(); a.Modal() != "form" || rf == nil || rf.kind != data.KindSchedule {
		t.Fatalf("n on empty Schedules: modal=%q form=%+v", a.Modal(), rf)
	}
	if got, ok := data.AsRef(a.activeRecordForm().Model().TypedValues()["task"]); !ok || got != task.Ref() {
		t.Fatalf("pre-filled schedule task = %v, want %v", a.activeRecordForm().Model().TypedValues()["task"], task.Ref())
	}
	d.Keys("esc", "esc")

	// Step down to empty Directories and press n -> opens pathpicker for this task.
	for i := 0; i < 20 && a.Focus() != "show.sec.rel.directory.out"; i++ {
		d.Keys("j")
	}
	if a.Focus() != "show.sec.rel.directory.out" {
		t.Fatalf("could not focus empty Directories section (landed on %q)", a.Focus())
	}
	d.Keys("n")
	if a.Modal() != "path" || a.activePathPicker() == nil {
		t.Fatalf("n on empty Directories: modal=%q pathPicker=%v", a.Modal(), a.activePathPicker())
	}
	d.Keys("esc", "esc")

	// Bouncing back and forth builds history > 4; the trail shows every level while it fits, and H still walks back.
	d.Keys("g", "g") // back to show.header
	for i := 0; i < 2; i++ {
		// Jump into subtask card, then back up via parent link card.
		for j := 0; j < 80 && a.Focus() != "show.sec.task.parent."+data.RefText(sub.Ref()); j++ {
			d.Keys("j")
		}
		d.Keys("enter")
		for j := 0; j < 80 && a.Focus() != "show.field.parent"; j++ {
			d.Keys("j")
		}
		d.Keys("o") // o follows a ref; enter edits it
	}
	frame := d.Frame()
	if !strings.Contains(frame, "Tasks › schedule target › child step › schedule target › child step › schedule target") {
		t.Fatalf("expected the whole trail in frame:\n%s", frame)
	}
	d.Keys("H")
	if cur, ok := a.Showing(); !ok || cur != sub.Ref() {
		t.Fatalf("H after a deep trail went to %v, want %v", cur, sub.Ref())
	}
}

func TestRecordActionsPicker(t *testing.T) {
	a, d := demo(t)
	task := mkRec(t, a, data.KindTask, map[string]any{"title": "focus action target"})
	browseTo(t, a, d, task)

	// ; opens a picker scoped strictly to commands for the focused task (no global graph commands).
	d.Keys(";", "l")
	if a.Modal() != recordActionsVerbsModalID || a.Mode() != ModePicker {
		t.Fatalf("; did not open record actions picker (modal %q, mode %q)", a.Modal(), a.Mode())
	}
	ids := pickerIDs(a, recordActionsVerbsModalID)
	for _, want := range []string{views.CmdOpen, views.CmdEdit, views.CmdStar, views.CmdArchive, views.CmdSnooze, CmdAssign, CmdYankPick, CmdPathOpen} {
		if !slices.Contains(ids, want) {
			t.Errorf("record actions on task missing %q: %v", want, ids)
		}
	}
	// Opposite state commands, other nouns' commands, and global graph commands must NOT appear.
	for _, forbid := range []string{views.CmdUnstar, views.CmdRestore, views.CmdUnsnooze, CmdOpenTarget, CmdRunRerun, CmdTriageRule, CmdSettingsOpen, CmdBindingsOpen, CmdOutlineOpen, core.CmdAppQuit, core.CmdPageOpen} {
		if slices.Contains(ids, forbid) {
			t.Errorf("record actions on unstarred task unexpectedly included %q: %v", forbid, ids)
		}
	}
	// Picking record.star runs it on the focused task.
	d.Keys("/")
	d.Type("record.star")
	d.Keys("enter")
	rec, err := a.Store.Get(task.Ref())
	if err != nil || !rec.IsStarred() {
		t.Fatalf("record.star from record actions picker did not star task (err=%v, starred=%v)", err, rec != nil && rec.IsStarred())
	}
	// Re-opening ; now offers record.unstar instead of record.star.
	d.Keys(";", "l")
	ids = pickerIDs(a, recordActionsVerbsModalID)
	if !slices.Contains(ids, views.CmdUnstar) || slices.Contains(ids, views.CmdStar) {
		t.Fatalf("after starring, record actions = %v", ids)
	}
	d.Keys("esc", "esc", "esc", "esc")

	// On a signal, triage.rule.from-signal appears; on a doc with filePath, open.target appears.
	sig := mkRec(t, a, data.KindSignal, map[string]any{"title": "ci green", "source": "github"})
	browseTo(t, a, d, sig)
	d.Keys(";", "l")
	if ids := pickerIDs(a, recordActionsVerbsModalID); !slices.Contains(ids, CmdTriageRule) || slices.Contains(ids, CmdRunRerun) {
		t.Fatalf("signal record actions = %v", ids)
	}
	d.Keys("esc", "esc", "esc", "esc")

	doc := mkRec(t, a, data.KindDocument, map[string]any{"title": "Spec", "filePath": "/tmp/spec.md"})
	browseTo(t, a, d, doc)
	d.Keys(";", "l")
	if ids := pickerIDs(a, recordActionsVerbsModalID); !slices.Contains(ids, CmdOpenTarget) || !slices.Contains(ids, CmdOpenWith) {
		t.Fatalf("openable document record actions = %v", ids)
	}
	d.Keys("esc", "esc", "esc", "esc")
}

func TestReadlineBindingsAcrossInputs(t *testing.T) {
	a, d := demo(t)
	setSettingForTest(t, a, SetEditSurface, EditSurfaceForm) // e opens the edit form
	task := mkRec(t, a, data.KindTask, map[string]any{"title": "alpha beta gamma"})
	browseTo(t, a, d, task)

	// 1. Form edit mode: ctrl+a, alt+f, ctrl+k, ctrl+w, ctrl+y.
	d.Keys("e", "i")
	if a.Mode() != ModeFormEdit {
		t.Fatalf("mode = %q, want %q", a.Mode(), ModeFormEdit)
	}
	d.Keys("ctrl+w") // kills "gamma"
	if got := a.activeRecordForm().Model().Values["title"]; got != "alpha beta " {
		t.Fatalf("form ctrl+w -> %q", got)
	}
	d.Keys("ctrl+a")
	d.Type("top ")
	if got := a.activeRecordForm().Model().Values["title"]; got != "top alpha beta " {
		t.Fatalf("form ctrl+a + type -> %q", got)
	}
	d.Keys("ctrl+e", "ctrl+y", "ctrl+s")
	rec, err := a.Store.Get(task.Ref())
	if err != nil || rec.Text("title") != "top alpha beta gamma" {
		t.Fatalf("form commit after readline = %q (err=%v)", rec.Text("title"), err)
	}

	// 2. Index tree filter mode: ctrl+w kills word; with filterScrollMotions=false, ctrl+u kills line and ctrl+y yanks it back.
	a.cfg.userSettings[SetInputFilterScrollMotions] = false
	a.reloadSettings()
	// The typed line: a filter is a preview until enter (filter.previewOnType).
	typed := func() string { f, _ := a.activeFilterable(a.State()); return f.FilterQuery() }
	d.Keys("/")
	d.Type("one two")
	d.Keys("ctrl+w")
	if got := typed(); got != "one " {
		t.Fatalf("filter ctrl+w -> %q", got)
	}
	d.Keys("ctrl+u")
	if got := typed(); got != "" {
		t.Fatalf("filter ctrl+u -> %q", got)
	}
	d.Keys("ctrl+y")
	if got := typed(); got != "one " {
		t.Fatalf("filter ctrl+y -> %q", got)
	}
	d.Keys("esc")
	delete(a.cfg.userSettings, SetInputFilterScrollMotions)
	a.reloadSettings()

	// 3. Picker mode: ctrl+w / ctrl+a / ctrl+y edit query while ctrl+n moves selection.
	d.Keys(":")
	d.Type("record edit")
	d.Keys("ctrl+w")
	pal := a.activePalette()
	if pal == nil {
		t.Fatal("palette modal not open")
	}
	if got := pal.Model().Picker.Query; got != "record " {
		t.Fatalf("picker ctrl+w -> %q", got)
	}
	beforeSel := pal.Model().Picker.SelectedIdx
	d.Keys("ctrl+n")
	if pal.Model().Picker.SelectedIdx == beforeSel {
		t.Fatal("ctrl+n did not move selection in picker")
	}
	d.Keys("esc", "esc", "esc")

	// 4. Binding editor filter mode: ctrl+w works on filter query.
	d.Keys("B", "/")
	d.Type("verb:record.star extra")
	d.Keys("ctrl+w")
	bm := a.activeBindings()
	if bm == nil {
		t.Fatal("bindings modal not open")
	}
	if got := bm.line.Value(); got != "verb:record.star " {
		t.Fatalf("bindings filter ctrl+w -> %q", got)
	}
	if len(a.bind.bindEd.Filtered()) != 6 { // m and * in normal, in the outline and on the record page
		t.Fatalf("bindings filter did not apply query %q (got %d rows)", bm.line.Value(), len(a.bind.bindEd.Filtered()))
	}
	d.Keys("esc", "esc", "esc")

	// 5. All Readline actions appear in the actions inspector with bound keys.
	actions := ActionsOf(a.bind.bindings, a.bind.specs)
	byID := map[string]ActionInfo{}
	for _, act := range actions {
		byID[act.ID] = act
	}
	for _, want := range []string{input.CmdLineStart, input.CmdLineEnd, input.CmdKillWordBack, input.CmdKillLineForward, input.CmdYankKill} {
		act, ok := byID[want]
		if !ok || !act.Bound {
			t.Fatalf("readline action %q in inspector: ok=%v act=%+v", want, ok, act)
		}
	}
}
