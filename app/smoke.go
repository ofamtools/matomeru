package app

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/mcpui"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/pathpicker"
	"ofam.dev/ochazuke/widgets/table"
	"ofam.dev/ochazuke/widgets/tree"
)

// memFS is a small fixed file system, so the smoke run's path picker shows
// the same thing on every machine.
type memFS map[string][]pathpicker.DirEntry

func (m memFS) ReadDir(dir string) ([]pathpicker.DirEntry, error) {
	es, ok := m[dir]
	if !ok {
		return nil, fmt.Errorf("%s: no such directory", dir)
	}
	return es, nil
}

func (memFS) ReadPreview(string, int) (string, error) { return "", nil }
func (memFS) HomeDir() (string, error)                { return "/home/owner", nil }

func smokeFS() memFS {
	return memFS{
		"/":     {{Name: "home", Path: "/home", IsDir: true}},
		"/home": {{Name: "owner", Path: "/home/owner", IsDir: true}},
		"/home/owner": {
			{Name: "proj", Path: "/home/owner/proj", IsDir: true},
			{Name: "notes.md", Path: "/home/owner/notes.md", Size: 512},
		},
		"/home/owner/proj": {
			{Name: "matomeru-next", Path: "/home/owner/proj/matomeru-next", IsDir: true},
			{Name: "ochazuke-next", Path: "/home/owner/proj/ochazuke-next", IsDir: true},
		},
		"/home/owner/proj/matomeru-next": {{Name: "go.mod", Path: "/home/owner/proj/matomeru-next/go.mod", Size: 1024}},
		"/home/owner/proj/ochazuke-next": {{Name: "go.mod", Path: "/home/owner/proj/ochazuke-next/go.mod", Size: 900}},
	}
}

// NewDemo opens an in-memory store with the demo data and an app over it,
// with no user configuration and a fixed file system for the path picker.
func NewDemo() (*App, error) {
	store, err := data.Open(":memory:")
	if err != nil {
		return nil, err
	}
	if err := SeedDemo(store); err != nil {
		store.Close()
		return nil, err
	}
	a, err := New(store, Options{FS: smokeFS()})
	if err != nil {
		store.Close()
		return nil, err
	}
	// The demo paths ("~/proj/...") are not on this file system.
	return a, nil
}

type smoke struct {
	*Driver
	out    io.Writer
	fails  []string
	frames []string // named frames for --dump
}

func (k *smoke) check(name string, ok bool) {
	status := "ok  "
	if !ok {
		status = "FAIL"
		k.fails = append(k.fails, name)
	}
	a := k.App
	fmt.Fprintf(k.out, "%s %-64s space=%-10s mode=%-9s focus=%s\n", status, name, a.Space(), a.Mode(), a.Focus())
}

func (k *smoke) section(title string) { fmt.Fprintf(k.out, "\n%s\n", title) }

func (k *smoke) has(parts ...string) bool {
	frame := k.Frame()
	for _, p := range parts {
		if !strings.Contains(frame, p) {
			fmt.Fprintf(k.out, "     the frame does not show %q\n", p)
			return false
		}
	}
	return true
}

func (k *smoke) keep(title string) { k.frames = append(k.frames, title+"\n"+k.Frame()) }

// RunSmoke boots the app on an in-memory demo store, renders 120x36 frames
// and drives a fixed sequence of keys through every part of it, printing one
// line per check to out. With dump it also prints the frames it kept. It
// needs no terminal. The error lists the checks that failed.
func RunSmoke(out io.Writer, dump bool) error {
	a, err := NewDemo()
	if err != nil {
		return err
	}
	defer a.Store.Close()
	k := &smoke{Driver: NewDriver(a, 120, 36), out: out}
	store := a.Store
	byTitle := func(kind, title string) data.Record {
		rec, err := store.GetByField(kind, "title", title)
		if err != nil {
			k.check("demo data has "+kind+" "+title, false)
			return data.Record{Kind: kind}
		}
		return *rec
	}
	pane := byTitle(data.KindPane, "claude: wave 5B")
	other := byTitle(data.KindPane, "nvim: core/keymap.go")
	project := byTitle(data.KindTask, "ochazuke-v2")
	pages := func() map[string]mcpui.PageSummary {
		res, err := a.Router.ListPages(mcpui.ListPagesArgs{Pane: pane.ID})
		byslug := map[string]mcpui.PageSummary{}
		if err == nil {
			for _, p := range res.Pages {
				byslug[p.Slug] = p
			}
		}
		return byslug
	}

	k.section("0. default top chrome (legacy Panes & Work hidden)")
	smokeCheckDefaultTabs(k)
	smokeEnableLegacyTabs(k)

	k.section("1. the four spaces")
	k.check("starts on Panes with the tab bar", a.Space() == SpacePanes && k.has("Panes", "Work", "Runs", "Extensions"))
	k.check("panes: rail, table of contents and the Screen page", k.has("claude: wave 5B", "nvim: core/keym", "Pages", "Screen", "Questions", "Archit"))
	k.check("the pane's lane shows compactly inside the TOC, not the top bar by default",
		k.has("◈ 3/6 Matomeru") && !k.has2("Matomeru v2 Step 2") && !k.has2("Lane: Matomeru v2 Step 2"))
	k.keep("Panes")
	k.Keys("2")
	if a.workTasksLayout() == WorkTasksLayoutTree {
		k.check("2 opens Work: the task tree", a.Space() == SpaceWork && a.Focus() == workTable && k.has("Tasks", "ochazuke-v2", "matomeru-v2", "tree", "▸"))
	} else {
		k.check("2 opens Work: the task index", a.Space() == SpaceWork && a.Focus() == workTable && k.has("Tasks", "ochazuke-v2", "matomeru-v2", "Status", "Priority"))
	}
	k.keep("Work")
	k.Keys("3")
	k.check("3 opens Runs: table and detail", a.Space() == SpaceRuns && k.has("Runs", "gate: views", "Command", "go test -p 1 -race ./data", "Output"))
	k.keep("Runs")
	k.Keys("4")
	k.check("4 opens Extensions: health, capabilities and commands", a.Space() == SpaceExtensions && k.has("Extensions", "o-csv", "o-git", "o-lane", "Capabilities", "Commands", "doctor"))
	k.keep("Extensions")
	k.Keys("]")
	k.check("] advances from Extensions to Projects", a.Space() == SpaceProjects && k.has("Projects", "ochazuke-v2", "matomeru-v2"))
	k.Keys("]")
	k.check("] advances from Projects to Reminders", a.Space() == "reminders")
	k.Keys("]")
	k.check("] wraps round to Panes", a.Space() == SpacePanes)
	k.Keys("[", "[")
	k.check("[ wraps back from Panes past Reminders to Projects", a.Space() == SpaceProjects)
	k.Keys("1")
	k.check("1 returns to Panes", a.Space() == SpacePanes && a.Focus() == railTable)

	k.section("2. the pane's site: an unread question, answered")
	sel, _ := a.SelectedPane()
	k.check("the rail leads with the pane the owner prompted last", sel != nil && sel.ID == pane.ID)
	k.check("the pane has an unread dot and an unread Questions page", k.has("● claude: wave 5B", "●\u00a0\u00a0⌖\u00a0\u00a0?\u00a0Questions") && pages()["questions"].Unread && a.attention(pane.ID))
	k.check("the other pane, whose pages are read, has no dot", !a.attention(other.ID))
	k.Keys("enter")
	k.check("enter on rail pane enters live terminal directly", a.Mode() == ModeTerminal && a.Focus() == siteScreen)
	k.Keys("ctrl+a", "d", "h", "h", "l")
	k.check("l moves from the rail to the pane's pages", a.Focus() == tocPrefix+"screen")
	k.Keys("j", "j", "enter")
	questions := pages()["questions"]
	k.check("opening Questions marks the page viewed and enters pane-locked reading mode", !questions.Unread && a.Mode() == ModePage && a.Focus() == "q-live-terminal" && k.has("Attach live terminals in this wave?"))
	k.check("the question is still open, so the pane keeps its dot", a.attention(pane.ID) && len(questions.Questions) == 1 && !questions.Questions[0].Answered)
	k.Keys("a")
	k.check("a opens the answer form", a.Modal() == "answer" && a.Mode() == ModeForm && k.has("later", "now", "send answer"))
	k.Keys("space", "ctrl+s")
	questions = pages()["questions"]
	answered := len(questions.Questions) == 1 && questions.Questions[0].Answered && questions.Questions[0].Answer["choice"] == "later"
	k.check("space picks a choice, ctrl+s sends the answer", a.Modal() == "" && answered && !questions.Unread && k.has("answered"))
	k.keep("Questions, answered")
	k.Keys("esc", "j", "enter")
	k.check("the response page opens at the top in reading mode and renders its cards", !pages()["architecture"].Unread && a.Mode() == ModePage && a.Focus() == views.PageScrollID && k.has("Thin app, generated views", "Where the four spaces live"))
	k.check("with everything read and answered the dot is gone", !a.attention(pane.ID) && !k.has2("● claude: wave 5B"))

	k.section("3. the terminal: passthrough and the leader")
	k.Keys("esc", "g", "g")
	k.check("g g goes to the top of the pages: Screen", a.Focus() == tocPrefix+"screen")
	k.Keys("enter")
	k.check("enter on Screen goes into the terminal", a.Mode() == ModeTerminal && a.Focus() == siteScreen)
	before, _ := store.Get(other.Ref())
	k.Type("ls")
	k.Keys("enter")
	after, _ := store.Get(pane.Ref())
	k.check("typed keys pass through; the line is the owner's prompt", slices.Contains(a.termOf(pane.ID).lines, "❯ ls") && after.Time("promptedAt").After(pane.Time("promptedAt")) && k.has("❯ ls"))
	k.Keys("j", "q", "2")
	k.check("j, q and 2 are typed, not run", a.Mode() == ModeTerminal && a.Space() == SpacePanes && a.termOf(pane.ID).typed == "jq2")
	if _, _, err := store.RecordPaneInput(other.Ref(), core.Actor{Kind: "agent", ID: "claude"}); err != nil {
		return err
	}
	k.Keys("backspace")
	nowOther, _ := store.Get(other.Ref())
	sel, _ = a.SelectedPane()
	k.check("an agent's input to the other pane does not reorder the rail",
		nowOther.Text("promptedAt") == before.Text("promptedAt") && nowOther.Text("lastAgentBy") == "claude" && sel != nil && sel.ID == pane.ID && a.rail().Rows[0].Ref.ID == pane.ID)
	k.Keys("ctrl+a")
	k.check("ctrl+a pushes the leader layer", a.State().Input.Layer != nil && a.State().Input.Layer.Name == "leader")
	k.Keys("?")
	k.check("ctrl+a ? falls through to the normal binding: help, with what the leader reaches", a.Modal() == "help" && a.helpLists("ctrl+a d", "terminal.detach"))
	k.keep("Help, from inside the terminal")
	k.Keys("esc")
	k.check("1st esc arms modal escape guard warning border", a.Modal() == "help" && k.has("esc again to close"))
	k.Keys("esc")
	k.check("2nd esc closes help, back in the terminal", a.Modal() == "" && a.Mode() == ModeTerminal)
	k.Keys("ctrl+a", "j")
	k.check("the leader leaves motions out (ctrl+a j)", a.Mode() == ModeTerminal && a.Focus() == siteScreen && a.State().Input.Layer == nil)
	k.Keys("ctrl+a", "2")
	k.check("ctrl+a 2 switches to Work from inside the terminal", a.Space() == SpaceWork && a.Mode() == ModeNormal)
	k.Keys("1")
	k.check("back on Panes the terminal is still attached", a.Mode() == ModeTerminal)
	k.Keys("ctrl+a", "esc")
	k.check("ctrl+a esc sends a literal escape to the pane", a.Mode() == ModeTerminal && a.panes.escapes == 1 && a.State().Input.Layer == nil)
	k.Keys("ctrl+a", "z")
	k.check("ctrl+a z zooms: the rail and the pages are hidden", a.panes.zoom && a.Mode() == ModeTerminal && k.has("zoomed") && !k.has2("Pages") && !k.has2("nvim: core/keym"))
	k.keep("Zoomed pane")
	k.Keys("ctrl+a", "z")
	k.check("ctrl+a z again brings them back", !a.panes.zoom && k.has("Pages", "nvim: core/keym"))
	k.Keys("ctrl+a", "d")
	k.check("ctrl+a d detaches one component left to TOC", a.Mode() == ModeNormal && a.Focus() == tocPrefix+views.ScreenPageID)
	k.Keys("h")

	k.section("4. Work: Show pages and the back stack")
	k.Keys("2")
	k.check("the index is focused on the first project", a.Focus() == workTable)
	k.Keys("E")
	shown, _ := a.Showing()
	k.check("E opens the project's Show page", shown == project.Ref() && a.Focus() == showHeader && k.has("Tasks › ochazuke-v2", "Props", "Title"))
	k.keep("Project Show page")
	for i := 0; i < 80 && !strings.HasPrefix(a.Focus(), "show.sec.task.parent.task:"); i++ {
		k.Keys("j")
	}
	card := a.Focus()
	k.check("j moves from the header to the first related card", strings.HasPrefix(card, "show.sec.task.parent.task:"))
	k.Keys("enter")
	sub, _ := a.Showing()
	k.check("enter on the card opens that record's own Show page", sub.Kind == data.KindTask && sub != project.Ref() && a.Focus() == showHeader && k.has("Tasks › ochazuke-v2 › Tier 0"))
	for i := 0; i < 80 && a.Focus() != "show.field.parent"; i++ {
		k.Keys("j")
	}
	k.Keys("o") // o follows a ref; enter edits it in place
	up, _ := a.Showing()
	k.check("its parent link leads back up to the project (a third page)", up == project.Ref() && a.showHistoryLen(a.State()) == 3)
	k.Keys("backspace")
	back, _ := a.Showing()
	k.check("backspace goes back one page, focus where it was", back == sub && a.Focus() == "show.field.parent")
	k.Keys("H")
	back, _ = a.Showing()
	k.check("H goes back again, to the card that was opened", back == project.Ref() && a.Focus() == card)
	k.Keys("L")
	fwd, _ := a.Showing()
	k.check("L goes forward", fwd == sub)
	k.Keys("H", "H")
	_, showing := a.Showing()
	k.check("back to the index, on the same row", !showing && a.Focus() == workTable && k.has("ochazuke-v2", "matomeru-v2"))
	k.Keys("H")
	k.check("going back past the first page stays put", !showing && a.Focus() == workTable)

	k.section("5. edit, undo, redo")
	k.Keys("e")
	k.check("e opens the record's page over the list", a.Mode() == ModeRecordPage)
	k.Keys("z", "f")
	k.check("z f opens the edit form inferred from the schema", a.Modal() == "form" && a.Mode() == ModeForm && k.has("Edit ochazuke-v2", "title", "workStatus", "defaultDir"))
	k.Keys("i")
	k.check("i types into the field", a.Mode() == ModeFormEdit)
	k.Type(" rc1")
	k.Keys("enter")
	title := func() string { rec, _ := store.Get(project.Ref()); return rec.Text("title") }
	k.check("leaving the field stages it without writing yet", a.Mode() == ModeForm && title() == "ochazuke-v2")
	a.focusRecordFormField("workStatus") // fields follow show.fieldGroups: title, toggles, choices, ...
	k.Keys("l")
	status := func() string { rec, _ := store.Get(project.Ref()); return rec.Text("workStatus") }
	k.check("l picks the next status without writing yet", status() == "active")
	k.keep("Edit form")
	k.Keys("ctrl+s")
	k.check("ctrl+s saves all changes atomically and closes the form", a.Mode() == ModeRecordPage && title() == "ochazuke-v2 rc1" && status() == "blocked")
	k.Keys("esc", "esc")
	k.check("esc closes the record page", k.has("ochazuke-v2 rc1", "blocked"))
	k.Keys("u")
	k.check("u undoes the entire submission in one step", title() == "ochazuke-v2" && status() == "active")
	k.Keys("ctrl+r")
	k.check("ctrl+r redoes it", title() == "ochazuke-v2 rc1" && status() == "blocked")
	k.Keys("u")
	k.check("u restores the task", title() == "ochazuke-v2" && k.has("ochazuke-v2") && !k.has2("ochazuke-v2 rc1"))
	k.Keys("n")
	k.check("n opens a new task form", a.Modal() == "form" && k.has("New task"))
	k.Keys("i")
	k.Type("Write the release note")
	k.Keys("ctrl+s")
	made, err := store.GetByField(data.KindTask, "title", "Write the release note")
	k.check("ctrl+s submits from edit mode and creates the task", a.Modal() == "" && err == nil && made != nil && k.has("Write the release note"))
	k.Keys("u")
	_, err = store.GetByField(data.KindTask, "title", "Write the release note")
	k.check("u takes the new task back", errors.Is(err, data.ErrNotFound))

	k.section("6. one key snoozes and unsnoozes")
	snoozed := func() bool { rec, _ := store.Get(project.Ref()); return rec.IsSnoozed(time.Now()) }
	k.Keys("g", "g")
	k.check("the first row is not snoozed", !snoozed() && a.Focus() == workTable)
	k.Keys("Z")
	k.check("Z snoozes it (facts.snoozed was false)", snoozed() && k.has("snooze ochazuke-v2"))
	k.Keys("Z")
	k.check("Z unsnoozes it (facts.snoozed was true)", !snoozed() && k.has("unsnooze ochazuke-v2"))
	k.Keys("m")
	starred := func() bool { rec, _ := store.Get(project.Ref()); return rec.IsStarred() }
	k.check("m stars", starred())
	k.Keys("m")
	k.check("m unstars", !starred())
	if a.inIndexTree(a.State()) {
		k.Keys("d")
	} else {
		k.Keys("a")
	}
	archived := func() bool { rec, _ := store.Get(project.Ref()); return rec.IsArchived() }
	listed := func() bool { return smokeWorkListed(a, project) }
	k.answerArchivePrompt(a.Mode(), archived())
	k.check("d/a archives and starts dissolve animation", archived() && a.archiveAnimActive(project.Ref()))
	a.opts.Now = func() time.Time { return time.Now().Add(5 * time.Second) }
	k.Send(wakeMsg())
	a.opts.Now = nil
	k.check("dissolve completes; the row leaves the list", archived() && !listed())
	k.Keys("u")
	k.check("u brings it back", !archived() && !a.archiveAnimActive(project.Ref()) && listed())
	k.Keys("/")
	k.Type("rail")
	k.check("/ marks the matches as you type", a.Mode() == ModeFilter && k.has("/rail"))
	k.Keys("esc")
	k.check("esc drops the typed filter", a.Mode() == ModeNormal && smokeWorkCleared(a))
	k.Keys("/")
	k.Type("rail")
	k.Keys("enter")
	k.check("enter filters on any field", smokeWorkFiltered(a, "rail") && k.has("Pane rail sorted"))
	k.Keys("/", "ctrl+x", "enter")
	k.check("ctrl+x clears the filter", smokeWorkCleared(a))
	k.Keys("g", "b")
	k.check("g b opens Zero-Field unified modal by default", a.Modal() == zeroFieldModalID && k.has("GROUP", "FIELDS"))
	k.Keys(")")
	k.check(") cycles g b to classic field picker offering every field", a.Modal() == "field" && k.has("Group by", "(not grouped)", "workStatus"))
	k.Keys("/")
	k.Type("workstatus")
	k.Keys("enter")
	k.check("picking one groups the list: status", a.Modal() == "" && a.nav.tables[workTable].GroupField == "workStatus" && k.has("▾ active", "▾ done"))
	k.Keys("g", "b", ")", "enter")
	k.check("g b ) enter ungroups", a.nav.tables[workTable].GroupField == "")
	if a.inIndexTree(a.State()) {
		k.Keys("o")
		k.check("o in task tree opens inline sibling row in place", a.Mode() == ModeOutlineEdit && a.trees.editing() && a.Modal() == "")
		k.Keys("esc", "g", "s", ")", "/")
		k.Type("title")
		k.Keys("enter")
		k.check("g s sorts by title", a.nav.tables[workTable].SortField == "title" && k.has("Title ▲"))
		k.Keys("o", "o")
		k.check("o twice more: descending, then off", a.nav.tables[workTable].SortField == "")
	} else {
		k.Keys("o")
		k.check("o sorts by the first column", a.nav.tables[workTable].SortField == "title" && k.has("Title ▲"))
		k.Keys("o", "o")
		k.check("o twice more: descending, then off", a.nav.tables[workTable].SortField == "")
	}

	k.section("7. overlays from anywhere")
	k.Keys("T")
	k.check("T opens the outline", a.Modal() == "outline" && a.Mode() == ModeOutline && k.has("Outline", "2 projects", "▶ ochazuke-v2", "└─"))
	k.keep("Outline")
	k.Keys("esc", "esc")
	k.check("esc closes it", a.Modal() == "")
	k.Keys("T", "j", "E")
	jumped, _ := a.Showing()
	k.check("T j E jumps to that task's Show page", a.Modal() == "" && isViewTabID(a.Space()) && jumped == sub)
	k.Keys("H", "'")
	k.check("' opens the page picker over every pane", a.Modal() == "pages" && a.Mode() == ModePickerFilter && k.has("Pages", "Questions", "Plan: keymap resolution"))
	k.Keys("esc", "esc", "esc")
	k.check("esc closes it", a.Modal() == "")
	k.Keys("'")
	k.Type("plan")
	k.Keys("enter")
	sel, _ = a.SelectedPane()
	k.check("' plan enter jumps to that pane and page", a.Space() == SpacePanes && sel != nil && sel.ID == other.ID && strings.HasPrefix(a.Focus(), tocPrefix) && k.has("Keymap resolution"))
	k.Keys("?")
	k.check("? lists the bindings that work here", a.Modal() == "help" && k.has("Bindings", "Contents", "enter", "site.page.open"))
	k.Keys("/")
	k.Type("snooze")
	helpRow, _ := a.nav.help.Focused()
	k.check("typing narrows the outline and the cursor lands on a match: Z is record.snooze here", helpRow.Binding.Command == "record.snooze" && k.has("Z", "record.snooze"))
	k.Keys("esc", "esc", "esc", ":")
	k.check(": opens the command palette", a.Modal() == "palette" && k.has("Commands", "archived.toggle", "Show or hide archived records"))
	k.Type("space.runs")
	k.Keys("enter")
	k.check("a palette command runs", a.Modal() == "" && a.Space() == SpaceRuns)
	k.Keys(":", "esc", "esc", "esc")
	k.check("esc closes the palette", a.Modal() == "" && a.Space() == SpaceRuns)
	k.Keys("r")
	runs, _ := store.Query(data.Query{Kind: data.KindRun})
	k.check("r queues the focused run again as a new run", runs.Total == 4 && runs.Items[3].Text("runStatus") == "queued" && runs.Items[3].Text("title") == "gate: data")
	k.Keys("2", "g", "o")
	pp := a.activePathPicker()
	k.check("g o opens the path picker at the task's directory", a.Modal() == "path" && pp != nil && pp.Model().Err == "" && k.has("/home/owner/proj/ochazuke-next", "go.mod"))
	k.keep("Path picker")
	k.Keys("esc", "esc")
	k.check("esc closes it", a.Modal() == "" && a.activePathPicker() == nil)
	k.Keys("g", "o", "left")
	pp = a.activePathPicker()
	k.check("left goes up a directory", pp != nil && pp.Model().Dir == "/home/owner/proj" && k.has("matomeru-next/", "ochazuke-next/"))
	k.Keys("/")
	k.Type("mato")
	k.Keys("tab")
	dirs, _ := store.Related(project.Ref(), data.RelDirectory, data.Outgoing)
	k.check("typing filters, tab chooses: the directory is attached to the task",
		a.Modal() == "" && len(dirs) == 1 && dirs[0].To == core.Ref{Kind: "directory", ID: "/home/owner/proj/matomeru-next"})
	k.Keys("u")
	dirs, _ = store.Related(project.Ref(), data.RelDirectory, data.Outgoing)
	k.check("u detaches it", len(dirs) == 0)

	k.section("8. lanes, any noun, moving, settings and bindings")
	k.Keys("1", "W")
	sel, _ = a.SelectedPane()
	k.check("W goes to the next pane that waits for the owner", a.Space() == SpacePanes && sel != nil && sel.ID == pane.ID && k.has("wants you"))
	k.Keys("ctrl+a", "L")
	laneRef, _ := a.Showing()
	k.check("ctrl+a L opens the pane's lane: every field and record column first", laneRef.Kind == data.KindLane && k.has("Matomeru v2 Step 2", "Props", "Agent model"))
	k.Keys("z", "e")
	lanePage := ui.ExportMarkdown(a.View(a.State())) // the whole page: every property is a row, so it scrolls
	k.check("z e compacts it to what has a value: its timeline and sublanes",
		a.showEmptyMode() == ShowEmptyCompact && containsAll(lanePage, "Matomeru v2 Step 2", "decision", "milestone", "Sublanes", "lane-schema"))
	k.keep("Lane Show page")
	k.Keys("z", "e")
	k.exploreNouns(a)
	k.openNounRecords(a, data.KindLane)
	lanesIndex, _, _ := a.pageIndexTable("index:" + data.KindLane)
	k.check("picking Lanes opens their index page, a tree by default", a.Modal() == "" && a.Space() == "index:"+data.KindLane && a.Focus() == lanesIndex && a.inIndexTree(a.State()) && k.has("Lanes", "Matomeru v2 Step 2", "tree", "▸"))
	k.Keys("z", "R")
	k.keep("Lanes index")
	k.Keys("g", "t")
	k.check("g t toggles Lanes to table view", !a.inIndexTree(a.State()) && k.has("Lanes", "Status", "Matomeru v2 Step 2"))
	k.Keys("g", "t")
	k.check("g t toggles Lanes back to tree view", a.inIndexTree(a.State()) && k.has("Lanes", "tree", "└─"))
	k.Keys("n")
	k.check("n makes a record of that noun", a.Modal() == "form" && k.has("New lane", "laneStatus", "worktree"))
	k.Keys("esc", "esc", "e")
	page := a.View(a.State())
	k.check("e opens the lane's record page: every property, set or not", page.Find(recordPagePrefix+"show.prop.starStatus") != nil)
	k.Keys("z", "f")
	k.check("z f edits every prop in the form: the schema's, then star, archive and snooze", a.Modal() == "form" && k.has("Edit Matomeru v2 Step 2", "agentModel", "starStatus", "archiveStatus", "snoozedUntil"))
	k.moveToField(a, data.ColStarStatus)
	k.Keys("l", "ctrl+s")
	laneRec, _ := store.Get(laneRef)
	k.check("changing starStatus in the form and submitting stars the record", a.Mode() == ModeRecordPage && laneRec != nil && laneRec.IsStarred() && strings.Contains(a.Status(), "saved lane"))
	k.Keys("esc", "esc")
	k.check("esc closes the record page", a.Mode() == ModeNormal)
	k.Keys("u", "2")
	laneRec, _ = store.Get(laneRef)
	k.check("u unstars; 2 is the tasks again", laneRec != nil && !laneRec.IsStarred() && a.Space() == SpaceWork && k.has("Tasks", "ochazuke-v2"))
	k.Keys("g", "g", "g", "m")
	k.check("g m opens the tasks to move under, with (None / root)", a.Modal() == "assign" && k.has("Move ochazuke-v2 to", "(None / root)", "matomeru-v2"))
	k.Keys("/")
	k.Type("matomeru-v2")
	k.Keys("enter")
	moved, _ := store.Get(project.Ref())
	parent, _ := moved.RefField("parent")
	k.check("picking a task moves the project under it", a.Modal() == "" && parent == byTitle(data.KindTask, "matomeru-v2").Ref() && k.has("moved ochazuke-v2 to matomeru-v2"))
	k.Keys("u")
	moved, _ = store.Get(project.Ref())
	_, hasParent := moved.RefField("parent")
	k.check("u moves it back to the root", !hasParent)
	k.Keys("S")
	k.check("S opens the settings in sections: the list, then the section grouped by key prefix", a.Modal() == settingsModalID && a.Mode() == ModeForm && k.has("Settings", "Interface", "Database", "ui.", "ui.theme", "ui.density", "ui.borderStyle"))
	k.keep("Settings")
	k.Keys("l")
	k.check("l picks the next theme: applied at once", a.Shell.Theme.Name != defaultThemeName && a.cfg.Settings.String(SetTheme, "") == a.Shell.Theme.Name)
	k.Keys("h", "j", "l")
	k.check("the density changes the theme too", a.Shell.Theme.Name == defaultThemeName && a.Shell.Theme.Density == "spacious")
	k.Keys("h", "esc", "esc", "esc", "1", "S", "/") // esc to the sections, esc esc closes
	k.Type("laneProgressBar")
	k.Keys("enter")
	k.check("/ narrows the settings across groups", a.Mode() == ModeForm && k.has("panes.laneProgressBar") && !k.has("ui.theme"))
	k.walkToSetting(a, SetLaneBar)
	k.Keys("space", "esc", "esc", "esc")
	k.check("panes.laneProgressBar on reveals the opt-in top bar",
		a.cfg.Settings.Bool(SetLaneBar, false) && k.has("Matomeru v2 Step 2", "3/6", "50%") && !k.has2("Lane: Matomeru v2 Step 2"))
	k.Keys("S")
	k.walkToSetting(a, SetLaneBar)
	k.Keys("space", "esc", "esc", "esc", "2", "g", "g")
	k.Keys("B")
	k.check("B opens the binding editor", a.Modal() == "bindings" && a.Mode() == ModeBindings && k.has("Bindings", "Key", "Scope", "Mode", "Command", "Filter"))
	k.Keys("/")
	k.Type("verb:record.star key:m mode:normal")
	k.Keys("enter")
	k.check("/ verb:record.star key:m mode:normal narrows it to one binding", a.Mode() == ModeBindings && len(a.bind.bindEd.Filtered()) == 1 && k.has("record.star"))
	k.keep("Binding editor")
	k.Keys("r", "z", "x", "enter")
	k.check("r z x enter rebinds it, live", a.Mode() == ModeBindings && len(a.bind.userBindings) == 2 && k.has("rebound z x record.star"))
	k.Keys("esc", "esc", "z", "x")
	k.check("the new key works at once: z x stars", starred())
	k.Keys("m")
	k.check("m still unstars: that is another binding", !starred())
	k.Keys("m")
	k.check("m no longer stars: that binding moved to z x", !starred())
	k.Keys("B", "u", "esc", "esc", "m")
	k.check("u in the editor takes the rebind back: m stars again", len(a.bind.userBindings) == 0 && starred())
	k.Keys("m")
	k.check("m unstars", !starred())

	k.section("9. the daily driver: yank, macros, scratches, signals, the reader, the inspector")
	k.Keys("2", "g", "g")
	top, _ := a.nav.tables[workTable].FocusedRow()
	topTitle := a.title(*top.Ref)
	k.Keys("y")
	k.check("y lists every value of the focused record, each shown as it is copied", a.Modal() == "yank" && k.has("Yank from "+topTitle, "workStatus", "ref", "json", "markdown"))
	k.keep("Yank picker")
	k.Keys("y")
	k.check("y y yanks the canonical ref into the registers and the clipboard", a.Modal() == "" && a.Register(core.RegUnnamed) == top.ID && a.Register(core.RegClipboard) == top.ID && a.rt.live.clipboard == top.ID)
	k.check("\"% is the focused record", a.Register(core.RegPath) == top.ID)
	workPos := func() int {
		if a.inIndexTree(a.State()) {
			return a.trees.indexFocusedRow(workTable)
		}
		return a.nav.tables[workTable].SelectedIdx
	}
	k.Keys("q", "a", "j", "q")
	_, recording := a.nav.Macros.Recording()
	k.check("q a records the keys until q", !recording && workPos() == 1)
	k.Keys("@", "a", "@", "@")
	k.check("@ a and @ @ replay them", workPos() == 3)
	k.Keys("g", "g", "ctrl+a", "S")
	k.check("ctrl+a S shows the global scratch terminal over the space", a.Modal() == "scratch" && a.Mode() == ModeTerminal && a.Space() == SpaceWork && k.has("Scratch terminal", "global scratch"))
	k.keep("Global scratch")
	k.Type("ls")
	k.Keys("enter", "ctrl+a", "V")
	k.check("ctrl+a V switches to the scratch notes", a.Modal() == "scratch" && k.has("Scratch notes") && strings.HasSuffix(a.ScratchFile(), scratchFileName))
	k.Keys("ctrl+a", "V")
	k.check("ctrl+a V again hides it: the space and the focus are as they were", a.Modal() == "" && a.Space() == SpaceWork && a.Focus() == workTable && a.Mode() == ModeNormal)
	scratches, _ := store.Query(data.Query{Kind: data.KindPane})
	roles := 0
	for _, p := range scratches.Items {
		if r := p.Text("role"); r == data.RoleScratchTerm || r == data.RoleScratchVim {
			roles++
		}
	}
	k.check("the scratches are two pane records with a role, not a noun of their own", roles == 2)

	for _, title := range []string{"Bump trie to 1.2", "Bump layout to 0.9"} {
		if _, _, err := store.Create(data.CreateInput{Kind: data.KindSignal, Fields: map[string]any{"title": title, "source": "github", "author": "dependabot[bot]"}}, seedActor); err != nil {
			return err
		}
	}
	if _, _, err := store.Create(data.CreateInput{Kind: data.KindSignal, Fields: map[string]any{"title": "Review wanted", "source": "github", "author": "kmo"}}, seedActor); err != nil {
		return err
	}
	k.openNounFromExplorer(a, data.KindSignal)
	k.check("signals are a noun like any other", a.Space() == "index:"+data.KindSignal && k.has("Signals", "Bump trie to 1.2", "unreviewed", "R triage.rule.from-signal"))
	k.Keys("R")
	k.check("R drafts a rule from the focused signal", a.Modal() == "launch" && k.has("Rule from Bump trie to 1.2", "dependabot[bot]", data.ActionMarkNoise))
	k.keep("Rule from a signal")
	k.Keys("ctrl+s")
	k.check("ctrl+s makes the rule and cleans up the signals like it", a.Modal() == "" && strings.Contains(a.Status(), "2 of 3 unreviewed signals cleaned up") && k.has("Review wanted") && !k.has2("Bump layout"))

	guide, _, err := store.Create(data.CreateInput{Kind: data.KindNote, Fields: map[string]any{"title": "Reader guide",
		"body": "# Reader guide\n\nA note opens here.\n\n## Keys\n\n```sh\nmtm inspect actions\n```\n\nSee [the site](https://ofam.dev/matomeru).\n"}}, seedActor)
	if err != nil {
		return err
	}
	k.openNounFromExplorer(a, data.KindNote)
	k.selectRowOnPage(a, data.RefText(guide.Ref()))
	a.viewMemo.gen++
	k.Keys("o")
	k.check("o opens the note's Markdown in the reader, with its contents", a.Modal() == "reader" && a.Mode() == ModeReader && k.has("Contents", "Reader guide", "Keys", "2 headings"))
	k.keep("Markdown reader")
	k.Keys("y")
	k.check("y in the reader yanks the code block", a.Register(core.RegUnnamed) == "mtm inspect actions")
	k.Keys("q", "O")
	k.check("O offers the handlers that match", a.Modal() == "openwith" && k.has("markdown-reader"))
	k.Keys("esc", "esc", ":")
	k.Type("inspect actions")
	k.Keys("enter")
	k.check(": inspect actions lists every action with its keys", a.Modal() == "inspect" && a.Mode() == ModeInspect && k.has("Inspect actions", unboundBadge, "a inspect.bind"))
	k.keep("Actions inspector")
	k.Keys("esc", "esc")
	k.inspectModesFromPicker(a)
	k.Keys("esc", "esc")
	k.openNounFromExplorer(a, data.KindTask)
	tasksIndex, _, _ := a.pageIndexTable("index:" + data.KindTask)
	k.check("and to the tasks' index page", a.Modal() == "" && a.Space() == "index:"+data.KindTask && a.Focus() == tasksIndex)
	k.Keys("2")
	k.globalSearch()

	k.section("10. the frame")
	k.Send(resize(120, 36)) // a clean re-render: cached subtrees are reused
	frame := a.Shell.View()
	rows := strings.Split(frame.Content, "\n")
	st := a.Shell.Stats
	k.check("the frame is 120x36 with styling, on the alt screen", len(rows) == 36 && strings.Contains(frame.Content, "\x1b[") && frame.AltScreen)
	k.check("the chrome shows the mode, the scope chain and key hints", k.has("app › work", "[NORMAL]", "n record.new.here"))
	k.check("unchanged subtrees come from the cache", st.CacheHits > 0)
	k.keep("Final frame")
	fmt.Fprintf(out, "\nframe: %d rows, %d bytes · step %dµs · view %dµs · render %dµs · cache %d hit / %d miss · %d renders\n",
		len(rows), len(frame.Content), st.StepUS, st.LayoutUS, st.RenderUS, st.CacheHits, st.CacheMisses, a.Shell.Renders)
	if dump {
		for _, f := range k.frames {
			title, body, _ := strings.Cut(f, "\n")
			fmt.Fprintf(out, "\n=== %s %s\n", title, strings.Repeat("=", max(0, 114-len(title))))
			for _, r := range strings.Split(body, "\n") {
				fmt.Fprintln(out, strings.TrimRight(r, " "))
			}
		}
	}
	if len(k.fails) > 0 {
		return fmt.Errorf("%d smoke checks failed: %s", len(k.fails), strings.Join(k.fails, "; "))
	}
	fmt.Fprintln(out, "smoke: all checks passed")
	return nil
}

// globalSearch opens global search with & and runs one query.
func (k *smoke) globalSearch() {
	k.section("9b. global search")
	k.Keys("&")
	k.Type("kind:task ochazuke")
	k.check("& opens global search; a query finds the records it names", k.has("Search", "ochazuke-v2", "Task", "result", "matched"))
	k.keep("Global search")
	k.Keys("esc", "esc", "esc") // the escape guard asks for a second esc to close
}

func smokeCheckDefaultTabs(k *smoke) {
	a := k.App
	tabs := a.topTabs()
	ids := make([]string, len(tabs))
	for i, tb := range tabs {
		ids[i] = tb.id
	}
	k.check("default startup lands on Projects with legacy Panes & Work hidden",
		len(ids) == 4 && ids[0] == "projects" && ids[1] == "runs" && ids[2] == "extensions" && ids[3] == "reminders" &&
			a.Space() == ids[0] && k.has("Projects", "Runs", "Extensions", "Reminders"))
	k.Keys("2")
	k.check("default 2 opens Runs", a.Space() == ids[1])
	k.Keys("3")
	k.check("default 3 opens Extensions", a.Space() == ids[2])
	k.Keys("]")
	k.check("default ] from Extensions reaches Reminders", a.Space() == ids[3])
	k.Keys("]")
	k.check("default ] wraps round to Projects", a.Space() == ids[0])
	k.Keys("[")
	k.check("default [ wraps back to Reminders", a.Space() == ids[3])
	k.Keys("I")
	k.check("I keeps direct Panes access while legacy tabs are hidden", a.Space() == "panes" && k.has("claude: wave 5B"))
	k.Keys("1")
	k.check("default 1 returns to Projects", a.Space() == ids[0])
}

func smokeEnableLegacyTabs(k *smoke) {
	a := k.App
	a.cfg.userSettings[SetShowLegacyPanesWorkPages] = true
	a.reloadSettings()
	a.applySettings()
	k.Keys("1")
}

// answerArchivePrompt checks that the archive key asked first (confirm.archive
// is on in the smoke run) and archived nothing yet, then answers y.
func (k *smoke) answerArchivePrompt(mode string, alreadyArchived bool) {
	k.check("d/a asks first (confirm.archive) and archives nothing until y", mode == ModeConfirm && !alreadyArchived && k.has("Archive \""))
	k.Keys("y")
}

// has2 is has without the report: for checks that a text is absent.
// exploreNouns presses g n and walks the Explorer's three regions: the
// nouns with their counts, the selected noun's records, the selected record.
func (k *smoke) exploreNouns(a *App) {
	k.Keys("g", "n")
	k.settle(a) // the nouns are read from their registry in the background
	k.check("g n opens the Explorer: every noun with its record and archived counts", a.Modal() == "" && a.Space() == "explorer" && k.has("Nouns", "Recs", "Arch", "Tasks", "Lanes"))
	k.selectRowOnPage(a, data.RefText(core.Ref{Kind: "noun", ID: data.KindLane}))
	k.check("the records region follows the nouns: Lanes", k.has("Explorer › Lanes", "Matomeru v2 Step 2"))
	nouns, _, _ := a.pageIndexTable(a.Space())
	lanes, _, _ := a.pageIndexTable("index:" + data.KindLane)
	k.Keys("enter")
	k.check("enter moves into the records region", a.Space() == "explorer" && a.Focus() == lanes)
	k.Keys("ctrl+w", "l")
	k.check("ctrl+w l moves into the record region; the trail shows the three levels",
		k.showsInFocus(a, data.KindLane) && k.has("Explorer › Lanes › "))
	k.keep("Explorer regions")
	k.Keys("ctrl+w", "h")
	k.check("back to the records", a.Focus() == lanes)
	k.Keys("ctrl+w", "h")
	k.check("back to the nouns, still on the Explorer", a.Space() == "explorer" && a.Focus() == nouns)
}

// settle waits for background reads and draws what they brought.
func (k *smoke) settle(a *App) {
	for range 2 {
		a.WaitBackground()
		k.Send(wakeMsg())
	}
}

// openNounFromExplorer goes from anywhere to a noun's records through g n:
// the noun's row is selected and enter opens it.
func (k *smoke) openNounFromExplorer(a *App, kind string) {
	k.Keys("g", "n")
	k.settle(a)
	k.openNounRecords(a, kind)
}

// openNounRecords selects the noun's row on the Explorer and opens its
// records page: route.open, what @ runs (the noun's default route).
func (k *smoke) openNounRecords(a *App, kind string) {
	k.selectRowOnPage(a, data.RefText(core.Ref{Kind: "noun", ID: kind}))
	k.Send(core.CommandEvent{Command: core.Command{ID: CmdRouteOpen, Source: "smoke", Actor: User}})
}

// inspectModesFromPicker uses the noun picker, which lists the Actions and
// Modes registries: explorer.gnOpens is picker for this step only.
func (k *smoke) inspectModesFromPicker(a *App) {
	prev, had := a.cfg.userSettings[SetExplorerGnOpens]
	a.cfg.userSettings[SetExplorerGnOpens] = "picker"
	a.reloadSettings()
	k.Keys("g", "n", "/")
	k.Type("inspect modes")
	k.Keys("enter")
	k.check("with explorer.gnOpens=picker, g n lists the modes too", a.Modal() == "inspect" && k.has("Inspect modes", "passthrough", "base global"))
	if had {
		a.cfg.userSettings[SetExplorerGnOpens] = prev
	} else {
		delete(a.cfg.userSettings, SetExplorerGnOpens)
	}
	a.reloadSettings()
}

// moveToField moves the open record form's focus down to the named field; a
// form that is not open fails the check instead of stopping the walk.
func (k *smoke) moveToField(a *App, name string) {
	form := a.activeRecordForm()
	k.check("the record form is open to move in", form != nil)
	if form == nil {
		return
	}
	for range slices.IndexFunc(form.Model().Specs, func(sp core.ParamSpec) bool { return sp.Name == name }) {
		k.Keys("j")
	}
}

// selectRowOnPage selects the row of ref in the open index page's table.
func (k *smoke) selectRowOnPage(a *App, ref string) {
	idx, _, _ := a.pageIndexTable(a.Space())
	tbl := a.nav.tables[idx]
	k.check("the page has a table to select in", tbl != nil)
	if tbl != nil {
		selectRow(tbl, ref)
		a.viewMemo.gen++
		k.Send(wakeMsg()) // draw the selection: a region following it re-targets
	}
}

// showsInFocus reports whether the focus is on a Show page of a record of kind.
func (k *smoke) showsInFocus(a *App, kind string) bool {
	ref, ok := a.shownInFocus(a.State())
	return ok && ref.Kind == kind
}

func (k *smoke) has2(part string) bool { return strings.Contains(k.Frame(), part) }

func smokeWorkListed(a *App, project data.Record) bool {
	if a.inIndexTree(a.State()) {
		tm := a.trees.indexModel(workTable)
		return slices.ContainsFunc(tm.Flatten(), func(r tree.VisibleRow) bool {
			return r.ID == project.ID || (r.Node.Ref != nil && *r.Node.Ref == project.Ref())
		})
	}
	return slices.ContainsFunc(a.nav.tables[workTable].Rows, func(r table.Row) bool { return r.ID == data.RefText(project.Ref()) })
}

func smokeWorkFiltered(a *App, query string) bool {
	if a.inIndexTree(a.State()) {
		tm := a.trees.indexModel(workTable)
		return tm.FilterQuery() == query && len(tm.Flatten()) >= 1
	}
	return len(a.nav.tables[workTable].Filtered()) == 1
}

func smokeWorkCleared(a *App) bool {
	if a.inIndexTree(a.State()) {
		return !a.trees.indexModel(workTable).IsFiltered()
	}
	return a.nav.tables[workTable].Query == ""
}

// containsAll reports whether text holds every one of parts.
func containsAll(text string, parts ...string) bool {
	for _, p := range parts {
		if !strings.Contains(text, p) {
			return false
		}
	}
	return true
}

// walkToSetting goes to the first row of the open Settings form and presses
// j until the named field is active, whatever the layout or filter (group
// headers are rows too).
func (k *smoke) walkToSetting(a *App, name string) {
	k.Keys("g", "g")
	for range 2 * len(SettingSpecs()) {
		if sf := a.activeSettingsForm(); sf == nil || sf.Model().ActiveFieldName() == name {
			return
		}
		k.Keys("j")
	}
}

// focusRecordFormField moves the open record form's focus to the field name.
func (a *App) focusRecordFormField(name string) {
	if rf := a.activeRecordForm(); rf != nil {
		rf.Model().FocusField(name)
	}
}
