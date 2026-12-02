package app

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"strings"

	"ofam.dev/ochazuke/config"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/widgets/input"
)

// The default keymap and the app's modes are data. app/bindings/manifest.json
// lists the keymap's steps in load order: a step either names a binding file
// in app/bindings (rows in the format of the user's bindings.json, read by
// the same loader) or lists the modes that get ochazuke's Readline editing
// rows. Order is priority: core.NewKeymap keeps declaration order for ties.
// app/modes.json lists the modes, each with its base and passthrough flag.
//
//go:embed bindings/*.json modes.json
var bindingFiles embed.FS

const bindingManifest = "bindings/manifest.json"

// bindingStep is one manifest entry: a binding file, the modes whose
// Readline rows are generated at this point, the ochazuke packages whose
// own default rows are loaded here (libraryBindingRows), or the ochazuke
// traits whose rows are loaded here, scoped to their trait.
type bindingStep struct {
	File     string   `json:"file,omitempty"`
	Readline []string `json:"readline,omitempty"`
	Library  []string `json:"library,omitempty"`
	Traits   []string `json:"traits,omitempty"`
}

// kinds counts how many of the step's sources are set; a step names one.
func (st bindingStep) kinds() int {
	n := 0
	for _, set := range []bool{st.File != "", len(st.Readline) > 0, len(st.Library) > 0, len(st.Traits) > 0} {
		if set {
			n++
		}
	}
	return n
}

// Modes returns the app's modes, as app/modes.json defines them.
func Modes() []core.Mode {
	modes, err := loadModes(bindingFiles)
	if err != nil {
		panic(err) // an embedded file is part of the build; TestDataBindingsLoad reads it
	}
	return modes
}

func loadModes(files fs.FS) ([]core.Mode, error) {
	b, err := fs.ReadFile(files, "modes.json")
	if err != nil {
		return nil, err
	}
	var modes []core.Mode
	if err := json.Unmarshal(config.StripJSONC(b), &modes); err != nil {
		return nil, fmt.Errorf("modes.json: %w", err)
	}
	return modes, nil
}

// DefaultBindings returns the default keymap: the manifest's steps in
// order, then ochazuke's key aliases, so every explicit row wins over them.
// A user's bindings.json is laid over it.
func DefaultBindings() []core.Binding {
	rows, err := loadDataBindings(bindingFiles)
	if err != nil {
		panic(err) // an embedded file is part of the build; TestDataBindingsLoad reads them all
	}
	return append(rows, config.DefaultAliases()...)
}

// bindingFile returns the rows of one embedded binding file, such as
// "zero_field.json".
func bindingFile(name string) []core.Binding {
	rows, err := loadBindingFile(bindingFiles, name)
	if err != nil {
		panic(err)
	}
	return rows
}

func loadBindingFile(files fs.FS, name string) ([]core.Binding, error) {
	b, err := fs.ReadFile(files, path.Join("bindings", name))
	if err != nil {
		return nil, err
	}
	rows, err := config.LoadBindings(b)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return rows, nil
}

// loadDataBindings runs the manifest's steps in order.
func loadDataBindings(files fs.FS) ([]core.Binding, error) {
	b, err := fs.ReadFile(files, bindingManifest)
	if err != nil {
		return nil, err
	}
	var steps []bindingStep
	if err := json.Unmarshal(config.StripJSONC(b), &steps); err != nil {
		return nil, fmt.Errorf("%s: %w", bindingManifest, err)
	}
	var out []core.Binding
	for i, step := range steps {
		switch {
		case step.kinds() != 1:
			return nil, fmt.Errorf("%s step %d: give exactly one of file, readline, library or traits", bindingManifest, i)
		case step.File != "":
			rows, err := loadBindingFile(files, step.File)
			if err != nil {
				return nil, err
			}
			out = append(out, rows...)
		case len(step.Readline) > 0:
			for _, mode := range step.Readline {
				out = appendReadlineBindings(out, mode, "")
			}
		case len(step.Library) > 0:
			rows, err := libraryBindingRows(step.Library)
			if err != nil {
				return nil, fmt.Errorf("%s step %d: %w", bindingManifest, i, err)
			}
			out = append(out, rows...)
		default:
			rows, err := traitBindingRows(step.Traits, ModeNormal)
			if err != nil {
				return nil, fmt.Errorf("%s step %d: %w", bindingManifest, i, err)
			}
			out = append(out, rows...)
		}
	}
	return out, nil
}

// appendReadlineBindings appends Ochazuke's default Readline bindings for
// mode/scope, skipping keys already unconditionally bound in that mode and
// applying complementary When guards when a key has an opt-out conditional row.
func appendReadlineBindings(out []core.Binding, mode, scope string) []core.Binding {
	added := map[string]bool{}
	for _, rb := range input.ReadlineBindings(mode, scope) {
		k := strings.Join(rb.Keys, " ")
		if added[k] {
			continue
		}
		skip, guard := readlineGuardForKey(out, mode, scope, k)
		if skip {
			continue
		}
		if guard != "" {
			rb.When = guard
		}
		added[k] = true
		out = append(out, rb)
	}
	return out
}

func readlineGuardForKey(existing []core.Binding, mode, scope, key string) (bool, string) {
	guard := ""
	for _, b := range existing {
		if b.Mode != mode || b.Scope != scope || strings.Join(b.Keys, " ") != key {
			continue
		}
		if b.When == "" {
			return true, ""
		}
		switch b.When {
		case "!facts.readlinePriority":
			guard = "facts.readlinePriority"
		case "facts.filterScrollMotions":
			guard = "!facts.filterScrollMotions"
		}
	}
	return false, guard
}

// terminalLayerBinding is the keymap's first terminal-mode row that pushes a
// layer (the leader, ctrl+a, by default).
func terminalLayerBinding(rows []core.Binding) (core.Binding, bool) {
	for _, b := range rows {
		if b.Mode == ModeTerminal && b.Layer != nil && !b.Unbind && len(b.Keys) > 0 {
			return b, true
		}
	}
	return core.Binding{}, false
}
