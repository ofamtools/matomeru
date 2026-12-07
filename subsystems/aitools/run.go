package aitools

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"ofam.dev/matomeru/ext/aitoolhost"
	"ofam.dev/matomeru/subsystems/values"
)

// RunSpec describes the tool, requested operation, paths and harness for one run.
// The zero Tool is useful for a draft that the user will fill out.
type RunSpec struct {
	Tool    values.Ref
	Mode    string
	BaseDir string
	Subdirs []string
	Harness string
	Model   string
	Prompt  string
}

// RunSpecFrom reconstructs the runnable parameters of an ai_run.
func RunSpecFrom(run values.Record) RunSpec {
	tool, _ := run.Field("tool").AsRef()
	return RunSpec{
		Tool: tool, Mode: run.Field("mode").DisplayText(), BaseDir: run.Field("baseDir").DisplayText(),
		Subdirs: parseSubdirs(run.Field("subdirs").Value), Harness: run.Field("harness").DisplayText(),
		Model: run.Field("model").DisplayText(), Prompt: run.Field("prompt").DisplayText(),
	}
}

func parseSubdirs(value any) []string {
	switch v := value.(type) {
	case []string:
		return slices.Clone(v)
	case string:
		if v != "" {
			return strings.Split(v, ",")
		}
	}
	return nil
}

func (e *engine) Prepare(spec RunSpec) (values.Record, error) {
	spec, tool, err := e.resolveRun(spec)
	if err != nil {
		return values.Record{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	ref := values.Ref{Kind: RunKind, ID: e.nextID("run-")}
	fields := values.Map{
		"title": firstText(tool.Title(), "New run"), "tool": spec.Tool, "mode": spec.Mode, "baseDir": spec.BaseDir,
		"subdirs": spec.Subdirs, "harness": spec.Harness, "model": spec.Model,
		"prompt": spec.Prompt, "runStatus": "draft", "artifactCount": 0,
	}
	e.put(ref, fields)
	return e.record(ref, fields), nil
}

func (e *engine) resolveRun(spec RunSpec) (RunSpec, values.Record, error) {
	var tool values.Record
	if !spec.Tool.IsZero() {
		if spec.Tool.Kind != ToolKind {
			return spec, tool, fmt.Errorf("aitools: expected %s, got %s", ToolKind, spec.Tool)
		}
		var err error
		tool, err = e.Load(spec.Tool)
		if err != nil {
			return spec, tool, err
		}
	}
	spec.BaseDir = resolvePath(e.cfg.home, "", spec.BaseDir)
	if spec.BaseDir == "" {
		spec.BaseDir, _ = os.Getwd()
	}
	spec.Harness = firstText(strings.TrimSpace(spec.Harness), e.cfg.defaultHarness(tool))
	dirs := make([]string, 0, len(spec.Subdirs))
	for _, dir := range spec.Subdirs {
		resolved := resolvePath(e.cfg.home, spec.BaseDir, dir)
		if resolved != "" && !slices.Contains(dirs, resolved) {
			dirs = append(dirs, resolved)
		}
	}
	spec.Subdirs = dirs
	return spec, tool, nil
}

func resolvePath(home, base, name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	if name == "~" {
		return home
	}
	if tail, ok := strings.CutPrefix(name, "~/"); ok {
		return filepath.Join(home, tail)
	}
	if filepath.IsAbs(name) {
		return filepath.Clean(name)
	}
	if base == "" {
		name, _ = filepath.Abs(name)
		return name
	}
	return filepath.Join(base, name)
}

func (s settings) defaultHarness(tool values.Record) string {
	for _, id := range listMetadata(tool.Field("harnesses").DisplayText()) {
		if _, ok := harnesses.cli(id); ok {
			return id
		}
	}
	for _, cli := range harnesses.CLIs {
		if aitoolhost.Find(s.binDir, cli.Bin) != "" {
			return cli.ID
		}
	}
	if len(harnesses.CLIs) > 0 {
		return harnesses.CLIs[0].ID
	}
	return ""
}

func (e *engine) Invoke(spec RunSpec) (values.Record, error) {
	if spec.Tool.IsZero() {
		return values.Record{}, fmt.Errorf("aitools: choose a tool to run")
	}
	draft, err := e.Prepare(spec)
	if err != nil {
		return values.Record{}, err
	}
	return e.Start(draft.Ref())
}

func (e *engine) Start(ref values.Ref) (values.Record, error) {
	draft, err := e.claimDraft(ref)
	if err != nil {
		return values.Record{}, err
	}
	defer e.releaseDraft(ref)
	spec := RunSpecFrom(draft)
	spec, tool, err := e.resolveRun(spec)
	if err != nil {
		return e.finishLaunch(ref, nil, "", err)
	}
	launch, err := e.buildLaunch(ref, spec, tool)
	if err != nil {
		return e.finishLaunch(ref, nil, "", err)
	}
	pane, err := e.cfg.spawner.Spawn(launch)
	return e.finishLaunch(ref, launch.Argv, pane, err)
}

func (e *engine) claimDraft(ref values.Ref) (values.Record, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	fields, ok := e.rows[ref]
	if ref.Kind != RunKind || !ok {
		return values.Record{}, fmt.Errorf("aitools: run %s not found", ref)
	}
	if e.launching[ref] || (fields["runStatus"] != "draft" && fields["runStatus"] != "failed") {
		return values.Record{}, fmt.Errorf("aitools: run %s has already started", ref)
	}
	e.launching[ref] = true
	return e.record(ref, fields), nil
}

func (e *engine) releaseDraft(ref values.Ref) {
	e.mu.Lock()
	defer e.mu.Unlock()
	delete(e.launching, ref)
}

func (e *engine) finishLaunch(ref values.Ref, argv []string, pane string, launchErr error) (values.Record, error) {
	status := "running"
	detail := ""
	if launchErr != nil {
		status, detail = "failed", launchErr.Error()
	}
	saved, err := e.Patch(ref, values.Map{
		"runStatus": status, "paneId": pane, "command": strings.Join(argv, " "), "error": detail,
	})
	if err != nil {
		return values.Record{}, err
	}
	return saved.Record(), launchErr
}

func (e *engine) buildLaunch(ref values.Ref, spec RunSpec, tool values.Record) (Launch, error) {
	if tool.Ref().IsZero() {
		return Launch{}, fmt.Errorf("aitools: choose a tool to run")
	}
	cli, ok := harnesses.cli(spec.Harness)
	if !ok {
		return Launch{}, fmt.Errorf("aitools: unknown harness %q", spec.Harness)
	}
	argv := []string{firstText(aitoolhost.Find(e.cfg.binDir, cli.Bin), cli.Bin)}
	if cli.ModelFlag != "" && spec.Model != "" {
		argv = append(argv, cli.ModelFlag, spec.Model)
	}
	if cli.DirFlag != "" {
		for _, dir := range spec.Subdirs {
			argv = append(argv, cli.DirFlag, dir)
		}
	}
	prompt := e.cfg.runPrompt(tool, spec)
	return Launch{RunID: ref.ID, Harness: spec.Harness, Model: spec.Model, Cwd: spec.BaseDir, Prompt: prompt, Argv: argv}, nil
}

func (s settings) runPrompt(tool values.Record, spec RunSpec) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Use the %s %q", tool.Field("toolKind").DisplayText(), tool.Title())
	if spec.Mode != "" {
		fmt.Fprintf(&b, " in mode %q", spec.Mode)
	}
	b.WriteString(".\n")
	location := toolLocation(tool, spec.Harness)
	if filepath.IsAbs(location) {
		fmt.Fprintf(&b, "Tool definition: %s\n", location)
	} else {
		s.writeEmbeddedDefinition(&b, location, spec.Mode)
	}
	if len(spec.Subdirs) != 0 {
		fmt.Fprintf(&b, "Working subdirectories:\n- %s\n", strings.Join(spec.Subdirs, "\n- "))
	}
	if spec.Prompt != "" {
		b.WriteString("\n" + spec.Prompt)
	}
	return b.String()
}

func toolLocation(tool values.Record, harness string) string {
	locations := values.Args{"choices": tool.Field("locations").Value}.Strings("choices")
	for _, location := range locations {
		if file, ok := strings.CutPrefix(location, harness+"="); ok {
			return file
		}
	}
	return tool.Field("path").DisplayText()
}

func (s settings) writeEmbeddedDefinition(b *strings.Builder, location, mode string) {
	if location == "embedded:ofam-rules.md" {
		fmt.Fprintln(b, s.rules)
		return
	}
	file, ok := strings.CutPrefix(location, "embedded:skills/")
	if !ok || s.builtin == nil {
		return
	}
	files := []string{file}
	if path.Base(file) == "SKILL.md" {
		files = append(files, path.Join(path.Dir(file), "references", "principles.md"))
		if mode != "" && path.Base(mode) == mode {
			files = append(files, path.Join(path.Dir(file), "references", "mode-"+mode+".md"))
		}
	}
	for _, file := range files {
		if raw, err := fs.ReadFile(s.builtin, file); err == nil {
			fmt.Fprintf(b, "\nEmbedded definition %s:\n%s\n", file, raw)
		}
	}
}

type paneSpawner struct{ mtm string }

func (s paneSpawner) Spawn(l Launch) (string, error) {
	if !aitoolhost.Available(l.Argv[0]) {
		return "", fmt.Errorf("aitools: harness executable %q is unavailable", l.Argv[0])
	}
	return aitoolhost.Spawn(s.mtm, "AI Run "+l.RunID, l.Harness, l.Cwd, l.Prompt, l.Argv)
}
