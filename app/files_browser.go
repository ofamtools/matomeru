package app

import (
	"os"
	"path/filepath"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/traits"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/modal"
	"ofam.dev/ochazuke/widgets/picker"
	"ofam.dev/ochazuke/widgets/table"
)

// The Browse tab of the Files page walks the disk one directory at a time.
const (
	CmdFilesBrowseOpen   = "files.browse.open"
	cmdFilesBrowseEnter  = "files.browse.enter"
	cmdFilesBrowseUp     = "files.browse.up"
	cmdFilesBrowseRoot   = "files.browse.root"
	cmdFilesBrowseJump   = "files.browse.jump"
	cmdFilesBrowseHidden = "files.browse.hidden.toggle"
	cmdFilesBrowseSort   = "files.browse.sort.cycle"
	cmdFilesBrowseTarget = "files.browse.target.open"
	cmdFilesBrowseWith   = "files.browse.target.openwith"
	filesBrowseJumpID    = "files.browse.jump"
)

// filesBrowser is the Browse tab's state: where it is, how it lists, and the
// entry the cursor was on in each directory visited.
type filesBrowser struct {
	dir        string
	sort       data.BrowseSortMode
	showHidden *bool // nil: the files.browseShowHidden setting
	listing    data.BrowseListing
	cursor     map[string]string
}

func browseHome() string {
	home, _ := os.UserHomeDir()
	return home
}

func (a *App) browseShowHidden() bool {
	if b := a.files.browse.showHidden; b != nil {
		return *b
	}
	return a.cfg.Settings.Bool(SetFilesBrowseShowHidden, false)
}

// browseLoad reads the current directory and puts its entries in the list,
// with the cursor on preferred (a path) when it is listed.
func (a *App) browseLoad(preferred string) {
	f := a.files
	b := &f.browse
	if b.dir == "" {
		b.dir = firstNonEmpty(browseHome(), string(filepath.Separator))
	}
	b.listing, _ = data.ReadDirectory(b.dir, data.BrowseOptions{
		ShowHidden: a.browseShowHidden(), Sort: b.sort, Home: browseHome(),
	})
	b.dir = b.listing.Dir
	if f.tab != views.FilesTabBrowse {
		return
	}
	rows := make([]table.Row, 0, len(b.listing.Entries))
	for _, e := range b.listing.Entries {
		rows = append(rows, table.Row{ID: e.Path, Cells: map[string]any{"path": e.Name}})
	}
	syncTableSelection(f.list, rows, preferred)
}

// browseGo moves Browse to dir, remembering the cursor in the directory left
// and restoring the one last used in dir (or placing it on preferred).
func (a *App) browseGo(dir, preferred string) {
	b := &a.files.browse
	if b.cursor == nil {
		b.cursor = map[string]string{}
	}
	if row, ok := a.files.list.FocusedRow(); ok && b.dir != "" {
		b.cursor[b.dir] = row.ID
	}
	dir = filepath.Clean(expandHome(dir))
	if preferred == "" {
		preferred = b.cursor[dir]
	}
	if dir != b.dir {
		a.clearFilter(views.FilesListID)
		resetTableSelection(a.files.list)
		a.files.list.Rows = nil
	}
	b.dir = dir
	a.browseLoad(preferred)
}

func (a *App) browseFocused() (data.BrowseEntry, bool) {
	row, ok := a.files.list.FocusedRow()
	if !ok || a.files.tab != views.FilesTabBrowse {
		return data.BrowseEntry{}, false
	}
	for _, e := range a.files.browse.listing.Entries {
		if e.Path == row.ID {
			return e, true
		}
	}
	return data.BrowseEntry{}, false
}

func (a *App) browseSpec() views.BrowseViewSpec {
	l := a.files.browse.listing
	if a.files.list.IsFiltered() {
		l.Entries = visibleFiles(a.files.list.Filtered(), l.Entries, func(e data.BrowseEntry) string { return e.Path })
	}
	return views.BrowseViewSpec{Listing: l, SelectedIdx: a.files.list.SelectedIdx}
}

func filesBrowseCommandSpecs() []core.CommandSpec {
	return []core.CommandSpec{
		{ID: CmdFilesBrowseOpen, Description: "Browse the disk from a directory (default: where Browse last was, else home)", Params: []core.ParamSpec{
			{Name: "path", Type: core.ParamPath, Description: "directory to browse: /, ~, or any path"},
			{Name: "target", Type: core.ParamString, Enum: []string{"", "selection"}, Description: "selection: browse the focused Files row"},
		}},
		spec(cmdFilesBrowseEnter, "Enter the focused directory, or open the focused file"),
		spec(cmdFilesBrowseUp, "Go up to the parent directory"),
		{ID: cmdFilesBrowseRoot, Description: "Browse the home directory or the disk root", Params: []core.ParamSpec{
			{Name: "target", Type: core.ParamString, Enum: []string{"home", "root"}, Default: "home"},
		}},
		spec(cmdFilesBrowseJump, "Jump Browse to /, ~, the working directory or a base directory"),
		spec(cmdFilesBrowseHidden, "Show or hide dotfiles in Browse"),
		spec(cmdFilesBrowseSort, "Cycle the Browse sort: name, modified, size"),
		spec(cmdFilesBrowseTarget, "Open the focused file or directory with its first handler"),
		spec(cmdFilesBrowseWith, "Open the focused file or directory with a chosen handler"),
	}
}

func filesBrowseBindings() []core.Binding {
	n, scope := ModeNormal, views.ScopeFiles
	in := "facts.filesTab == " + `"` + views.FilesTabBrowse + `"`
	out := "facts.filesTab != " + `"` + views.FilesTabBrowse + `"`
	inSel := in + " && facts.hasSelection"
	return []core.Binding{
		bind(n, "", "g ~", CmdFilesBrowseOpen, "browse disk"),
		when(with(bind(n, scope, "enter", CmdFilesBrowseOpen, "browse directory"), map[string]any{"target": "selection"}), out+" && facts.selectedIsDir"),
		when(bind(n, scope, "enter", cmdFilesBrowseEnter, "enter / open"), inSel),
		hidden(when(bind(n, scope, "l", cmdFilesBrowseEnter, "enter directory"), inSel+" && facts.selectedIsDir")),
		hidden(when(bind(n, scope, "right", cmdFilesBrowseEnter, "enter directory"), inSel+" && facts.selectedIsDir")),
		when(bind(n, scope, "h", cmdFilesBrowseUp, "parent directory"), in),
		hidden(when(bind(n, scope, "left", cmdFilesBrowseUp, "parent directory"), in)),
		hidden(when(bind(n, scope, "-", cmdFilesBrowseUp, "parent directory"), in)),
		hidden(when(bind(n, scope, "backspace", cmdFilesBrowseUp, "parent directory"), in)),
		when(bind(n, scope, "~", cmdFilesBrowseRoot, "home"), in),
		when(with(bind(n, scope, `\`, cmdFilesBrowseRoot, "disk root"), map[string]any{"target": "root"}), in),
		when(bind(n, scope, "b", cmdFilesBrowseJump, "jump to…"), in),
		when(bind(n, scope, ".", cmdFilesBrowseHidden, "dotfiles"), in),
		when(bind(n, scope, "s", cmdFilesBrowseSort, "cycle sort"), in),
		when(bind(n, scope, "o", cmdFilesBrowseTarget, "open"), inSel),
		when(bind(n, scope, "O", cmdFilesBrowseWith, "open with"), inSel),
	}
}

func (a *App) registerFilesBrowse() {
	a.handle(CmdFilesBrowseOpen, a.filesBrowseOpen)
	a.handle(cmdFilesBrowseEnter, a.filesBrowseEnter)
	a.handle(cmdFilesBrowseUp, a.filesBrowseUp)
	a.handle(cmdFilesBrowseRoot, func(s core.State, c core.Command) core.StepResult {
		dir := browseHome()
		if c.Arg("target") == "root" {
			dir = string(filepath.Separator)
		}
		a.browseGo(dir, "")
		return core.Next(s)
	})
	a.handle(cmdFilesBrowseJump, a.filesBrowseJump)
	a.handle(cmdFilesBrowseHidden, func(s core.State, _ core.Command) core.StepResult {
		show := !a.browseShowHidden()
		a.files.browse.showHidden = &show
		a.browseLoad("")
		a.say("dotfiles %s", map[bool]string{true: "shown", false: "hidden"}[show])
		return core.Next(s)
	})
	a.handle(cmdFilesBrowseSort, func(s core.State, _ core.Command) core.StepResult {
		b := &a.files.browse
		b.sort, _ = traits.Cycle(data.BrowseSortModes, data.NormalizeBrowseSort(b.sort), 1, true)
		a.browseLoad("")
		return core.Next(s)
	})
	a.handle(cmdFilesBrowseTarget, func(s core.State, _ core.Command) core.StepResult {
		t, ok := a.browseTarget()
		if !ok {
			return core.Next(s)
		}
		if len(t.rules) == 0 {
			a.say("no handler opens %s · O copies its path · %s adds one", t.path, handlersFileName)
			return core.Next(s)
		}
		return core.Next(a.runHandler(s, t.rules[0], t))
	})
	a.handle(cmdFilesBrowseWith, func(s core.State, _ core.Command) core.StepResult {
		if t, ok := a.browseTarget(); ok {
			return core.Next(a.openWithTarget(s, t))
		}
		return core.Next(s)
	})
}

func (a *App) browseTarget() (openTarget, bool) {
	e, ok := a.browseFocused()
	if !ok {
		return openTarget{}, false
	}
	return openTarget{path: e.Path, title: e.Name, rules: a.cfg.Handlers.Match(e.Path)}, true
}

// filesBrowseOpen shows the Files page on Browse, at path, at the focused
// row's directory (target=selection), or where Browse last was.
func (a *App) filesBrowseOpen(s core.State, c core.Command) core.StepResult {
	dir := strings.TrimSpace(c.Arg("path"))
	if c.Arg("target") == "selection" {
		if row, ok := a.files.list.FocusedRow(); ok {
			dir = row.ID
		}
	}
	if s.ActivePage != SpaceFiles {
		s = a.openSpace(s, SpaceFiles)
	}
	if a.files.tab != views.FilesTabBrowse {
		a.files.tab = views.FilesTabBrowse
		resetTableSelection(a.files.list)
		a.files.list.Rows = nil
	}
	if dir == "" {
		a.browseLoad("")
	} else {
		a.browseGo(dir, "")
	}
	return core.Next(s)
}

func (a *App) filesBrowseEnter(s core.State, _ core.Command) core.StepResult {
	e, ok := a.browseFocused()
	if !ok {
		return core.Next(s)
	}
	if e.IsDir {
		a.browseGo(e.Path, "")
		return core.Next(s)
	}
	if rules := a.cfg.Handlers.Match(e.Path); len(rules) > 0 {
		return core.Next(a.runHandler(s, rules[0], openTarget{path: e.Path, title: e.Name, rules: rules}))
	}
	return core.Next(a.openCodeViewer(s, CodeOpenRequest{File: e.Path, Title: e.Name}))
}

func (a *App) filesBrowseUp(s core.State, _ core.Command) core.StepResult {
	b := &a.files.browse
	parent := data.BrowseParent(b.dir)
	if parent == "" {
		a.say("already at the disk root")
		return core.Next(s)
	}
	a.browseGo(parent, b.dir)
	return core.Next(s)
}

// browseJumpPlaces are the jump picker's directories: the disk root, home,
// the working directory and every base directory.
func (a *App) browseJumpPlaces() []picker.Item {
	var items []picker.Item
	seen := map[string]bool{}
	add := func(path, title, subtitle string) {
		if path == "" || seen[path] {
			return
		}
		seen[path] = true
		items = append(items, picker.Item{ID: path, Title: title, Subtitle: subtitle})
	}
	add(string(filepath.Separator), "/", "disk root")
	add(browseHome(), "~", "home")
	if cwd, err := os.Getwd(); err == nil {
		add(cwd, cwd, "working directory")
	}
	for _, base := range a.files.baseDirs {
		add(base.Path, base.Path, "base directory")
	}
	return items
}

func (a *App) filesBrowseJump(s core.State, _ core.Command) core.StepResult {
	pm := picker.New("Browse from", a.browseJumpPlaces())
	pm.MatchMode = a.matchMode()
	m := a.newPickerModal(pm, modal.PickerOptions{
		ID: filesBrowseJumpID, Mode: ModePicker, FilterMode: ModePickerFilter,
		Badges: func(*picker.Model) []ui.Badge { return nil },
		OnConfirm: func(item picker.Item) modal.Result {
			a.browseGo(item.ID, "")
			return modal.Result{Close: true, CloseReason: modal.CloseSubmit}
		},
	})
	return core.Next(a.pushModal(s, m))
}
