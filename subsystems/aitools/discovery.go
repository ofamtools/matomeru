package aitools

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"ofam.dev/matomeru/subsystems/values"
)

type discoveredTool struct {
	name, kind, location, description string
	modes, agents                     []string
	harnesses, locations              []string
	system, builtin                   bool
}

type toolInventory map[values.Ref]discoveredTool

func (e *engine) Discover() (values.RecordSet, error) {
	e.scanMu.Lock()
	defer e.scanMu.Unlock()
	return e.scanTools()
}

func (e *engine) scanTools() (values.RecordSet, error) {
	inventory := toolInventory{}
	for _, root := range e.cfg.roots {
		dir := e.cfg.rootDir(root)
		if err := inventory.scan(os.DirFS(dir), dir, root.ToolKind, root.Harness, false); err != nil {
			return values.RecordSet{}, fmt.Errorf("aitools: discover %s: %w", dir, err)
		}
	}
	if e.cfg.builtin != nil {
		if err := inventory.scan(e.cfg.builtin, "embedded:skills", toolSkill, harnessBuiltin, true); err != nil {
			return values.RecordSet{}, fmt.Errorf("aitools: discover embedded skills: %w", err)
		}
	}
	if e.cfg.rules != "" {
		for _, tool := range builtinTools {
			inventory.add(discoveredTool{
				name: tool.Name, kind: toolTool, location: tool.Location, description: tool.Description,
			}, harnessBuiltin, true)
		}
	}
	return e.storeInventory(inventory), nil
}

func (e *engine) storeInventory(inventory toolInventory) values.RecordSet {
	order := slices.SortedFunc(maps.Keys(inventory), func(a, b values.Ref) int {
		return strings.Compare(inventory[a].name+"\x00"+inventory[a].kind, inventory[b].name+"\x00"+inventory[b].kind)
	})
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, ref := range e.order[ToolKind] {
		delete(e.rows, ref)
	}
	e.order[ToolKind] = nil
	out := make([]values.Record, 0, len(order))
	for _, ref := range order {
		fields := inventory[ref].fields()
		e.put(ref, fields)
		out = append(out, e.record(ref, fields))
	}
	e.rev++
	e.discovered = true
	return values.NewRecordSet(out, e)
}

func (i toolInventory) scan(fsys fs.FS, location, kind, harness string, builtin bool) error {
	if kind != toolSkill {
		return fs.WalkDir(fsys, ".", func(name string, entry fs.DirEntry, err error) error {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			if name == "." {
				return nil
			}
			if strings.HasPrefix(entry.Name(), ".") {
				if entry.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if entry.IsDir() {
				return nil
			}
			return i.scanDefinition(fsys, location, name, kind, harness, builtin)
		})
	}
	entries, err := optionalDir(fsys, ".")
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), ".") {
			if err := i.scanSkill(fsys, location, entry.Name(), harness, builtin); err != nil {
				return err
			}
		}
	}
	return nil
}

func (i toolInventory) scanSkill(fsys fs.FS, location, dir, harness string, builtin bool) error {
	info, err := fs.Stat(fsys, dir)
	if errors.Is(err, fs.ErrNotExist) || (err == nil && !info.IsDir()) {
		return nil
	}
	if err != nil {
		return err
	}
	filename := path.Join(dir, "SKILL.md")
	raw, err := fs.ReadFile(fsys, filename)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	metadata := definitionMetadata(string(raw))
	tool := discoveredTool{
		name: firstText(metadata["name"], dir), kind: toolSkill, location: joinLocation(location, filename),
		description: firstText(metadata["description"], definitionSummary(string(raw))), modes: listMetadata(metadata["modes"]),
		agents: listMetadata(metadata["agents"]),
	}
	refFiles, err := optionalDir(fsys, path.Join(dir, "references"))
	if err != nil {
		return err
	}
	for _, file := range refFiles {
		if mode, ok := strings.CutPrefix(file.Name(), "mode-"); ok && strings.HasSuffix(mode, ".md") {
			tool.modes = append(tool.modes, strings.TrimSuffix(mode, ".md"))
		}
	}
	agentDir := path.Join(dir, "agents")
	agents, err := optionalDir(fsys, agentDir)
	if err != nil {
		return err
	}
	for _, entry := range agents {
		agent, ok, err := readDefinition(fsys, location, path.Join(agentDir, entry.Name()), toolAgent)
		if err != nil {
			return err
		}
		if ok {
			tool.agents = append(tool.agents, agent.name)
			// A system skill may carry agents without installing them in its harness.
			installed := ""
			if builtin {
				installed = harness
			}
			i.add(agent, installed, builtin)
		}
	}
	i.add(tool, harness, builtin)
	return nil
}

func optionalDir(fsys fs.FS, name string) ([]fs.DirEntry, error) {
	entries, err := fs.ReadDir(fsys, name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return entries, err
}

func (i toolInventory) scanDefinition(fsys fs.FS, location, filename, kind, harness string, builtin bool) error {
	tool, ok, err := readDefinition(fsys, location, filename, kind)
	if ok {
		i.add(tool, harness, builtin)
	}
	return err
}

func readDefinition(fsys fs.FS, location, filename, kind string) (discoveredTool, bool, error) {
	ext := strings.ToLower(path.Ext(filename))
	if ext != ".md" && ext != ".toml" {
		return discoveredTool{}, false, nil
	}
	info, err := fs.Stat(fsys, filename)
	if errors.Is(err, fs.ErrNotExist) || (err == nil && !info.Mode().IsRegular()) {
		return discoveredTool{}, false, nil
	}
	if err != nil {
		return discoveredTool{}, false, err
	}
	raw, err := fs.ReadFile(fsys, filename)
	if err != nil {
		return discoveredTool{}, false, err
	}
	metadata := definitionMetadata(string(raw))
	return discoveredTool{
		name: firstText(metadata["name"], strings.TrimSuffix(filename, path.Ext(filename))),
		kind: kind, location: joinLocation(location, filename), description: firstText(metadata["description"], definitionSummary(string(raw))),
		modes: listMetadata(metadata["modes"]), agents: listMetadata(metadata["agents"]),
	}, true, nil
}

func joinLocation(root, filename string) string {
	if strings.HasPrefix(root, "embedded:") {
		return root + "/" + filename
	}
	return filepath.Join(root, filepath.FromSlash(filename))
}

func (i toolInventory) add(tool discoveredTool, harness string, builtin bool) {
	if tool.name == "" {
		return
	}
	ref := values.Ref{Kind: ToolKind, ID: tool.kind + "/" + strings.ToLower(tool.name)}
	prev := i[ref]
	if prev.name == "" {
		prev = tool
	} else {
		prev.description = firstText(prev.description, tool.description)
		prev.modes = append(prev.modes, tool.modes...)
		prev.agents = append(prev.agents, tool.agents...)
	}
	if harness != "" {
		prev.harnesses = append(prev.harnesses, harness)
	}
	location := tool.location
	if harness != "" {
		location = harness + "=" + location
	}
	if location != "" {
		prev.locations = append(prev.locations, location)
	}
	prev.system = prev.system || !builtin
	prev.builtin = prev.builtin || builtin
	i[ref] = prev
}

func orderedHarnesses(ids []string) []string {
	ids = slices.Clone(ids)
	slices.SortFunc(ids, func(a, b string) int {
		if d := harnesses.rank(a) - harnesses.rank(b); d != 0 {
			return d
		}
		return strings.Compare(a, b)
	})
	return slices.Compact(ids)
}

func joinedNames(items []string) string {
	items = slices.Clone(items)
	slices.Sort(items)
	return strings.Join(slices.Compact(items), ", ")
}

func (t discoveredTool) fields() values.Map {
	source := sourceSystem
	if t.builtin && t.system {
		source = sourceBoth
	} else if t.builtin {
		source = sourceBuiltin
	}
	return values.Map{
		"name": t.name, "toolKind": t.kind, "source": source, "path": t.location,
		"harnesses": strings.Join(orderedHarnesses(t.harnesses), ", "), "description": t.description,
		"modes": joinedNames(t.modes), "agents": joinedNames(t.agents), "locations": slices.Compact(t.locations),
	}
}
