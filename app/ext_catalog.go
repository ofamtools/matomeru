package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"ofam.dev/matomeru/actions"
	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/ext"
	"ofam.dev/matomeru/runs"
	"ofam.dev/ochazuke/config"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/widgets/toast"
)

// ExtensionController owns the extension manager, the record sources and
// their async read cache, in-flight fetch tracking, and declarative record
// actions.
type ExtensionController struct {
	Extensions *ext.Manager
	readCache  *data.ReadCache
	// recordSources are the registered record sources by name; kindSources
	// binds a mounted extension's nouns to its "ext:BINARY" source, and
	// sourceRevs is the source revision each cached kind was read at.
	recordSources map[string]RecordSource
	kindSources   map[string]string
	sourceRevs    map[string]int64
	// reader serves sourced records to the store's Show pages and
	// references (data.ExternalReader; record_sources.go).
	reader        *sourceReader
	catalogIssues map[string][]string
	// catalogFailures: catalog binaries that failed to run, shown in About.
	catalogFailures map[string][]string
	extFetching     map[string]bool
	recordActions   map[string]actions.RecordActionSpec
	customActions   []actions.CustomAction
	// fieldUsage is the prop usage the field records carry (field_usage.go).
	fieldUsage fieldUsageCache
	// verbUsage is the run and change set counts the verb records carry
	// (verb_usage.go).
	verbUsage verbUsageCache
	// changes is the change sets the change records are made from, read
	// once and then only the ones written since (change_source.go).
	changes changeSetCache
}

func newExtensionController() *ExtensionController {
	return &ExtensionController{
		readCache:     data.NewReadCache(),
		recordSources: map[string]RecordSource{},
		kindSources:   map[string]string{},
		sourceRevs:    map[string]int64{},
		extFetching:   map[string]bool{},
		recordActions: map[string]actions.RecordActionSpec{},
	}
}

// MountCatalog registers an extension's manifest schemas, makes the
// extension the record source of its nouns, and mounts its commands,
// bindings and pages (mountCatalogVerbs).
func (a *App) MountCatalog(binary string, m ext.Manifest) error {
	if err := ext.MountCatalog(a.Store.Registry(), m); err != nil {
		return err
	}
	source := extSourcePrefix + binary
	a.RegisterRecordSource(source, extRecordSource{binary: binary, store: a.Store})
	for _, s := range m.Schemas {
		a.bindKindSource(s.Kind, source)
	}
	a.mountCatalogVerbs(binary, m)
	return nil
}

// mountCatalogVerbs registers a catalog's declarative record action commands
// ({{binary}} in their argv is binary), its bindings and its pages, then
// rebuilds the live keymap so user bindings.json always overrides them.
func (a *App) mountCatalogVerbs(binary string, m ext.Manifest) {
	var addedBindings []core.Binding
	for _, cmd := range m.Commands {
		spec, ok := cmd.ToRecordActionSpec(binary, m.Name)
		if !ok {
			continue
		}
		a.registerRecordAction(spec)
		addedBindings = append(addedBindings, catalogKeyBindings(spec)...)
	}
	addedBindings = append(addedBindings, m.Bindings...)
	a.mergeExtBindings(addedBindings)

	// Re-validate raw user bindings now that mounted extension commands are in a.specs.
	if len(a.bind.userBindingsRaw) > 0 {
		a.bind.userBindings = filterValidUserBindings(a.bind.userBindingsRaw, a.bind.specs)
	}
	a.bind.bindings = config.MergeBindings(a.baseBindings(), a.bind.userBindings)
	a.bind.bindEd = nil
	if a.Engine != nil {
		if err := a.rebuildKeymap(); err != nil {
			a.warn("ext bindings (%s): %v", m.Name, err)
		}
	}
	a.mountPageDefinitions(binary, m.Pages)
	a.viewMemo.gen++
}

// cachedExternal looks up ref in the ReadCache and lays any local shadow over it.
func (a *App) cachedExternal(ref core.Ref) (data.Record, bool) {
	if a.ext.readCache == nil || !a.isExternalKind(ref.Kind) {
		return data.Record{}, false
	}
	snap, ok := a.ext.readCache.Get(ref.Kind)
	if !ok {
		return data.Record{}, false
	}
	for _, raw := range snap.Items {
		if raw.Ref() == ref {
			return ext.Overlay(a.Store, raw), true
		}
	}
	return data.Record{}, false
}

// ensureShadow materializes Matomeru's shadow record for a cached external
// record if one does not exist in the store yet, so star, archive, snooze,
// local edits, Show pages and notes work without ever writing to the tool.
func (a *App) ensureShadow(ref core.Ref) error {
	if !a.isExternalKind(ref.Kind) {
		return nil
	}
	if _, err := a.Store.Get(ref); err == nil {
		return nil
	} else if !errors.Is(err, data.ErrNotFound) {
		return err
	}
	rec, ok := a.cachedExternal(ref)
	if !ok {
		return nil
	}
	_, err := ext.Shadow(a.Store, rec, User)
	return err
}

// catalogKeyBindings are the key rows a catalog command asks for with "key"
// (one per kind it names, or one unscoped row).
func catalogKeyBindings(spec actions.RecordActionSpec) []core.Binding {
	keySeq := strings.Fields(spec.Key)
	if len(keySeq) == 0 {
		return nil
	}
	hint := cmp.Or(spec.KeyHint, spec.Description, spec.ID)
	scopes := spec.Kinds
	if len(scopes) == 0 {
		scopes = []string{""}
	}
	out := make([]core.Binding, 0, len(scopes))
	for _, sc := range scopes {
		out = append(out, core.Binding{Mode: ModeNormal, Scope: sc, Keys: keySeq, Command: spec.ID, Hint: hint})
	}
	return out
}

// mergeExtBindings adds catalog key rows, replacing a row with the same
// mode, scope, command and keys.
func (a *App) mergeExtBindings(bs []core.Binding) {
	for _, b := range bs {
		if b.Mode == "" {
			b.Mode = ModeNormal
		}
		idx := slices.IndexFunc(a.bind.extBindings, func(existing core.Binding) bool {
			return existing.Mode == b.Mode && existing.Scope == b.Scope && existing.Command == b.Command && slices.Equal(existing.Keys, b.Keys)
		})
		if idx >= 0 {
			a.bind.extBindings[idx] = b
		} else {
			a.bind.extBindings = append(a.bind.extBindings, b)
		}
	}
}

// --- extension.setup binding on 4 Extensions -------------------------------------

func extensionAdvertisesSetup(rec data.Record) bool {
	for _, field := range []string{"commands", "capabilities"} {
		raw, ok := rec.Value(field)
		if !ok || raw == nil {
			continue
		}
		switch list := raw.(type) {
		case []string:
			for _, item := range list {
				s := strings.ToLower(strings.TrimSpace(item))
				if s == "setup" || strings.Contains(s, "setup") {
					return true
				}
			}
		case []any:
			for _, item := range list {
				s := strings.ToLower(strings.TrimSpace(data.Text(item)))
				if s == "setup" || strings.Contains(s, "setup") {
					return true
				}
			}
		}
	}
	return false
}

func (a *App) extSetup(s core.State, c core.Command) core.StepResult {
	ref, ok := a.subject(s, c)
	if !ok || ref.Kind != data.KindExtension {
		a.say("no extension here to set up")
		return core.Next(s)
	}
	rec, err := a.Store.Get(ref)
	if err != nil {
		a.fail("extension setup", err)
		return core.Next(s)
	}
	name := rec.Text("name")
	if !extensionAdvertisesSetup(*rec) {
		msg := fmt.Sprintf("%s needs no setup (no setup command advertised)", name)
		a.say("%s", msg)
		a.pushToast(msg, toast.Info)
		return core.Next(s)
	}
	bin := strings.TrimSpace(rec.Text("binary"))
	if rec.Text("runStatus") == ext.StatusOffline || bin == "" {
		msg := fmt.Sprintf("%s is offline · R looks again", name)
		a.say("%s", msg)
		a.pushToast(msg, toast.Warn)
		return core.Next(s)
	}
	title := name + " setup"
	argv := []string{bin, "setup"}
	cmdLine := shellJoin(argv)
	if a.rt.Runner != nil {
		runRec, err := a.rt.Runner.Start(context.Background(), runs.StartSpec{
			Title:   title,
			Command: cmdLine,
			Args:    argv,
			Actor:   runActor,
		})
		s = a.started(s, "ran "+title, runRec, err)
		if err != nil {
			a.pushToast(title+" failed: "+err.Error(), toast.Err)
		} else {
			a.pushToast("Running "+title, toast.Ok)
		}
		return core.Next(s)
	}
	s = a.startShell(s, title, cmdLine, "")
	a.pushToast("Queued "+title, toast.Ok)
	return core.Next(s)
}
