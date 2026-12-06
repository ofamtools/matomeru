package app

import (
	"context"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/harness"
	"ofam.dev/matomeru/mcpui"
	"ofam.dev/matomeru/ptyhost"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/widgets/form"
)

const (
	harnessesFileName  = "harnesses.json"
	oaiDiscoverTimeout = 6 * time.Second
)

// --- Harness catalog + async o-ai discovery --------------------------------------

func defaultInstalledHarnesses() []harness.InstalledHarness {
	defs := harness.DefaultConfigs()
	out := make([]harness.InstalledHarness, 0, len(defs))
	for id, def := range defs {
		// A second name for another built-in harness is found through that one.
		if _, hasTarget := defs[def.AliasOf]; hasTarget {
			continue
		}
		out = append(out, harness.InstalledHarness{ID: id, Installed: true})
	}
	return out
}

func (a *App) loadHarnesses(configDir string) {
	var cfg harness.FileConfig
	if configDir != "" {
		loaded, err := harness.LoadFile(filepath.Join(configDir, harnessesFileName))
		if err != nil {
			a.warn("%s: %v", harnessesFileName, err)
		} else {
			cfg = loaded
		}
	}
	installed := defaultInstalledHarnesses()
	entries := harness.MergeInstalled(installed, cfg)
	a.rt.harnessMu.Lock()
	a.rt.harnessCfg = cfg
	a.rt.harnessEntries = entries
	a.rt.harnessInstalled = installed
	a.rt.harnessGen++
	a.rt.harnessMu.Unlock()
}

// Harnesses returns a copy of the current merged harness catalog entries.
func (a *App) Harnesses() []harness.Entry {
	a.rt.harnessMu.RLock()
	defer a.rt.harnessMu.RUnlock()
	return slices.Clone(a.rt.harnessEntries)
}

// SetInstalledHarnesses merges installed inventory from o-ai with harnesses.json
// and updates the app's harness catalog.
func (a *App) SetInstalledHarnesses(installed []harness.InstalledHarness) []harness.Entry {
	a.rt.harnessMu.Lock()
	merged := harness.MergeInstalled(installed, a.rt.harnessCfg)
	a.rt.harnessEntries = merged
	a.rt.harnessInstalled = installed
	a.rt.harnessGen++
	a.rt.harnessMu.Unlock()
	if rf := a.activeRecordForm(); rf != nil && rf.kind == data.KindPane {
		a.applyHarnessChoices(rf)
	}
	a.viewMemo.gen++
	return slices.Clone(merged)
}

func (a *App) lookupHarness(name string) (harness.Entry, bool) {
	want := strings.ToLower(strings.TrimSpace(name))
	if want == "" {
		return harness.Entry{}, false
	}
	alias := harness.AliasID(want)
	a.rt.harnessMu.RLock()
	defer a.rt.harnessMu.RUnlock()
	for _, e := range a.rt.harnessEntries {
		if strings.EqualFold(e.ID, want) || strings.EqualFold(e.Name, want) {
			return e, true
		}
	}
	if alias != "" {
		for _, e := range a.rt.harnessEntries {
			if strings.EqualFold(e.ID, alias) || strings.EqualFold(e.Name, alias) {
				return e, true
			}
		}
	}
	return harness.Entry{}, false
}

func (a *App) harnessChoices(current string) []string {
	entries := a.Harnesses()
	choices := make([]string, 0, len(entries)+1)
	for _, e := range entries {
		if e.ID != "" && !slices.Contains(choices, e.ID) {
			choices = append(choices, e.ID)
		}
	}
	if cur := strings.TrimSpace(current); cur != "" && !slices.Contains(choices, cur) {
		choices = append(choices, cur)
	}
	return choices
}

func (a *App) defaultDirForTask(taskRef core.Ref) string {
	if a.Store == nil || taskRef.Kind != data.KindTask || taskRef.ID == "" {
		return ""
	}
	cur, err := a.Store.Get(taskRef)
	if err != nil || cur == nil {
		return ""
	}
	seen := map[string]bool{cur.ID: true}
	for range 32 {
		if dir := strings.TrimSpace(cur.Text("defaultDir")); dir != "" {
			return dir
		}
		parentRef, hasParent := cur.RefField("parent")
		if !hasParent || parentRef.Kind != data.KindTask || parentRef.ID == "" || seen[parentRef.ID] {
			break
		}
		parent, err := a.Store.Get(parentRef)
		if err != nil || parent == nil {
			break
		}
		seen[parent.ID] = true
		cur = parent
	}
	return ""
}

func (a *App) applyHarnessChoices(rf *recordFormModal) {
	if rf == nil {
		return
	}
	a.applyHarnessChoicesToForm(rf.kind, rf.ref, rf.Model())
	applyFormChoiceFilters(rf.Model(), rf.choices, rf.excludeChoices)
}

func (a *App) applyHarnessChoicesToForm(kind string, ref *core.Ref, fm *form.Model) {
	if fm == nil || kind != data.KindPane {
		return
	}
	wasDirty := fm.Dirty
	current := data.Text(fm.Values["harness"])
	choices := a.harnessChoices(current)
	if len(choices) > 0 {
		for i := range fm.Specs {
			if fm.Specs[i].Name != "harness" {
				continue
			}
			fm.Specs[i].Enum = choices
			if ref == nil && strings.TrimSpace(current) == "" {
				fm.Specs[i].Default = choices[0]
				fm.SetValue("harness", choices[0])
			}
			break
		}
	}
	// Pre-fill cwd on New Pane forms from the selected task/project's defaultDir,
	// falling back to os.Getwd() so the user always sees the launch directory.
	if ref == nil && strings.TrimSpace(data.Text(fm.Values["cwd"])) == "" {
		dir := ""
		if taskRef, ok := asRefValue(fm.Values["task"]); ok {
			dir = a.defaultDirForTask(taskRef)
		}
		if dir == "" {
			if wd, err := os.Getwd(); err == nil {
				dir = wd
			}
		}
		if dir != "" {
			fm.SetValue("cwd", dir)
		}
	}
	fm.Dirty = wasDirty
}

func findOAIBinary(searchDirs []string, storeBinary string) string {
	if storeBinary != "" {
		if info, err := os.Stat(storeBinary); err == nil && !info.IsDir() {
			return storeBinary
		}
	}
	for _, dir := range searchDirs {
		if dir == "" {
			continue
		}
		p := filepath.Join(dir, "o-ai")
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p
		}
	}
	if p, err := exec.LookPath("o-ai"); err == nil {
		return p
	}
	return ""
}

func installedFromRecords(items []data.Record) []harness.InstalledHarness {
	out := make([]harness.InstalledHarness, 0, len(items))
	for _, rec := range items {
		id := rec.ID
		if v := rec.Text("id"); v != "" {
			id = v
		}
		out = append(out, harness.InstalledHarness{
			ID:            id,
			Installed:     rec.Bool("installed"),
			Configured:    rec.Bool("configured"),
			Executable:    rec.Text("executable"),
			ProcessStatus: rec.Text("processStatus"),
			CatalogStatus: rec.Text("catalogStatus"),
		})
	}
	return out
}

// startHarnessDiscovery runs one async background goroutine (tracked by
// a.live.bg, never blocking the UI loop) that discovers installed harnesses
// from cached ai.harness records or `o-ai query --kind ai.harness` and merges
// them with harnesses.json via harness.MergeInstalled.
func (a *App) startHarnessDiscovery() {
	dirs := append(slices.Clone(a.opts.ExtensionDirs), a.cfg.Settings.Strings("extensionDirs", nil)...)
	for i, d := range dirs {
		dirs[i] = expandHome(d)
	}
	storeBinary := ""
	if a.Store != nil {
		if rec, err := a.Store.GetByField(data.KindExtension, "name", "o-ai"); err == nil && rec != nil {
			storeBinary = rec.Text("binary")
		}
	}
	a.rt.harnessMu.RLock()
	cfg := a.rt.harnessCfg
	a.rt.harnessMu.RUnlock()
	cache := a.ext.readCache

	a.background(func(ctx context.Context) func(core.State) core.State {
		var installed []harness.InstalledHarness
		if cache != nil {
			if snap, ok := cache.Get("ai.harness"); ok && len(snap.Items) > 0 {
				installed = installedFromRecords(snap.Items)
			}
		}
		if len(installed) == 0 {
			bin := findOAIBinary(dirs, storeBinary)
			if bin == "" {
				return nil
			}
			pctx, cancel := context.WithTimeout(ctx, oaiDiscoverTimeout)
			defer cancel()
			out, err := exec.CommandContext(pctx, bin, "query", "--kind", "ai.harness").Output()
			if err != nil {
				return nil
			}
			parsed, err := harness.ParseOAIJSON(out)
			if err != nil || len(parsed) == 0 {
				return nil
			}
			installed = parsed
		}
		merged := harness.MergeInstalled(installed, cfg)
		return func(s core.State) core.State {
			a.rt.harnessMu.Lock()
			a.rt.harnessEntries = merged
			a.rt.harnessInstalled = installed
			a.rt.harnessGen++
			a.rt.harnessMu.Unlock()
			if rf := a.activeRecordForm(); rf != nil && rf.kind == data.KindPane {
				a.applyHarnessChoices(rf)
			}
			a.viewMemo.gen++
			return s
		}
	})
}

func shellJoin(argv []string) string {
	return harness.ShellJoin(argv)
}

func (a *App) resolveHarnessForLaunch(name string) (harness.Entry, bool) {
	if entry, ok := a.lookupHarness(name); ok {
		return entry, true
	}
	a.rt.harnessMu.RLock()
	cfg := a.rt.harnessCfg
	a.rt.harnessMu.RUnlock()
	return harness.ResolveEntry(name, cfg)
}

// buildPaneLaunch resolves the command and extra environment variables for
// launching pane. If pane's harness matches a catalog entry, BuildLaunchCommand
// supplies the launch command (when pane.command is empty) and entry.Env is
// merged into the returned env map.
func (a *App) buildPaneLaunch(pane data.Record) (string, map[string]string) {
	cmd, env, _, _ := a.buildPaneLaunchWithPrompt(pane, "")
	return cmd, env
}

// buildPaneLaunchWithPrompt resolves the command and extra environment
// variables for launching pane with an optional initial prompt.
func (a *App) buildPaneLaunchWithPrompt(pane data.Record, prompt string) (string, map[string]string, bool, bool) {
	cmd := pane.Text("command")
	env := map[string]string{}
	entry, ok := a.resolveHarnessForLaunch(pane.Text("harness"))
	if !ok {
		return cmd, env, false, false
	}
	if cmd != "" {
		_, hEnv := harness.BuildLaunchCommand(entry, a.paneMCPURL(pane.ID), pane.ID)
		maps.Copy(env, hEnv)
		return cmd, env, false, entry.Shell
	}
	argv, hEnv, delivered := harness.BuildLaunchCommandWithPrompt(entry.WithModel(pane.Text(dispatchPaneModelField)), a.paneMCPURL(pane.ID), pane.ID, prompt)
	maps.Copy(env, hEnv)
	if len(argv) > 0 {
		cmd = harness.ShellJoin(argv)
	}
	return cmd, env, delivered, entry.Shell
}

// attachWithPrompt opens pane's live PTY session (reopening it if exited),
// passing prompt directly in the CLI launch command for harnesses that support
// positional/flag prompts and falling back to readiness-aware PTY stdin write
// for stdin-only harnesses (such as shells).
func (a *App) attachWithPrompt(pane data.Record, prompt string) (bool, error) {
	cols, rows := a.screenSize()
	return a.attachSizedWithPrompt(pane, cols, rows, prompt)
}

func (a *App) attachSizedWithPrompt(pane data.Record, cols, rows int, prompt string) (bool, error) {
	if a.panes.Host == nil {
		return false, nil
	}
	// A pane opened again is in use again: an archived record would have its
	// session stopped by the next archive reap, here and in the daemon.
	if a.Store != nil {
		if rec, err := a.Store.Get(pane.Ref()); err == nil && rec.IsArchived() {
			_, _, _ = a.Store.Restore(pane.Ref(), daemonSyncActor)
		}
	}
	if f, ok := a.panes.Host.Snapshot(pane.ID); ok {
		if !f.Exited {
			a.rt.live.frames[pane.ID] = f
			a.rt.live.shown = pane.ID
			return false, nil
		}
		_ = a.panes.Host.Close(pane.ID)
		a.panes.Term.Forget(pane.ID)
		delete(a.rt.live.frames, pane.ID)
	}
	cmd, env, deliveredInArgv, isShell := a.buildPaneLaunchWithPrompt(pane, prompt)
	cwd := expandHome(pane.Text("cwd"))
	a.maybeHarvestPaneRepo(cwd)
	if err := a.openPaneHostSession(pane, cmd, cwd, cols, rows, env); err != nil {
		return false, err
	}
	a.markPaneStarted(pane.Ref())
	if f, ok := a.panes.Host.Snapshot(pane.ID); ok {
		a.rt.live.frames[pane.ID] = f
	}
	a.rt.live.shown = pane.ID
	if strings.TrimSpace(prompt) == "" {
		return false, nil
	}
	if !deliveredInArgv {
		a.deliverStartupStdinPrompt(pane, prompt, isShell)
	}
	a.recordLaunchedPrompt(pane, prompt)
	return true, nil
}

// paneStartStatus is the runStatus a pane record is created with. With a host
// the process does not exist until the session is opened, so the record says
// "unknown" until then (markPaneStarted): a record that claims "running" with
// no session behind it reads as stale to any client reconciling in between.
func (a *App) paneStartStatus() string {
	if a.panes != nil && a.panes.Host != nil {
		return "unknown"
	}
	return "running"
}

// markPaneStarted records that the host now holds the pane's process.
func (a *App) markPaneStarted(ref core.Ref) {
	if a.Store == nil {
		return
	}
	rec, err := a.Store.Get(ref)
	if err != nil {
		return
	}
	if st := rec.Text("runStatus"); st != "unknown" && st != "" {
		return
	}
	_, _, _ = a.Store.Patch(data.PatchInput{
		Ref:     ref,
		Fields:  map[string]any{"runStatus": "running"},
		Summary: "pane process started",
	}, daemonSyncActor)
}

func (a *App) openPaneHostSession(pane data.Record, cmd, cwd string, cols, rows int, env map[string]string) error {
	if host, ok := a.panes.Host.(ptyhost.EnvOpener); ok {
		// The program learns which pane it is in and which task it works on:
		// the MCP tools read both as their defaults.
		env[mcpui.EnvPaneID] = pane.ID
		if task, has := pane.RefField("task"); has {
			env[mcpui.EnvTaskID] = task.ID
		}
		return host.OpenWithEnv(pane.ID, cmd, cwd, cols, rows, env)
	}
	return a.panes.Host.Open(pane.ID, cmd, cwd, cols, rows)
}

func (a *App) recordLaunchedPrompt(pane data.Record, prompt string) {
	if a.Store != nil {
		if _, _, err := a.Store.RecordPaneInput(pane.Ref(), prompter); err != nil {
			a.fail("record prompt", err)
		}
	}
	a.harvestPrompt(pane, prompt)
}

func (a *App) deliverStartupStdinPrompt(pane data.Record, prompt string, isShell bool) {
	host := a.panes.Host
	d := a.delivery(pane)
	d.Shell = d.Shell || isShell
	a.background(func(ctx context.Context) func(core.State) core.State {
		const (
			pollEvery = 25 * time.Millisecond
			maxWait   = 500 * time.Millisecond
		)
		deadline := time.Now().Add(maxWait)
		for {
			if f, ok := host.Snapshot(pane.ID); ok && f.Revision > 0 {
				break
			}
			remaining := time.Until(deadline)
			if remaining <= 0 {
				break
			}
			timer := time.NewTimer(min(pollEvery, remaining))
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil
			case <-timer.C:
			}
		}
		d.Check = ctx.Err
		_ = harness.DeliverPrompt(func(b []byte) error { return host.Write(pane.ID, b) }, time.Sleep, prompt, d)
		return nil
	})
}
