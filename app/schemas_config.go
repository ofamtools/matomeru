package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/internal/config"
	"ofam.dev/ochazuke/core"
)

const (
	CmdSchemaPropAdd = "schema.prop.add"
	CmdSchemaNounAdd = "schema.noun.add"
)

// SchemaCommandSpecs describes the schema editing verbs for the palette and CLI.
func SchemaCommandSpecs() []core.CommandSpec {
	return bundledCommandSpecs(CmdSchemaPropAdd, CmdSchemaNounAdd)
}

// loadSchemas applies the user's schemas.json through the registry's one
// SchemaSource: the same one the noun records' writer (installed with the
// config-file writers) writes through.
func (a *App) loadSchemas(dir string) {
	a.schemaSource = config.SchemaSourceFor(dir, a.Store.Registry())
	if err := a.schemaSource.Refresh(); err != nil {
		a.warn("schemas.json: %v", err)
	}
}

// refreshSchemas applies schemas.json again when it changed on disk since
// the last look, so a noun another program added (mtm noun create, MCP over
// the daemon, another mtm) shows without a restart. It runs when the store
// moved under the app (wakeUp): every such add writes a change set too. It
// reports whether the registry changed.
func (a *App) refreshSchemas() bool {
	if a.schemaSource == nil {
		return false
	}
	changed, err := a.schemaSource.RefreshIfChanged()
	if err != nil {
		a.warn("schemas.json: %v", err)
	}
	return changed
}

// registerSchemaCommands registers the verbs that change what properties a
// noun or a record has: the schemas.json edits, and record.prop.add, which
// composes schema.prop.add with the record page's field write.
func (a *App) registerSchemaCommands() {
	verbs := map[string]func(core.State, core.Command) core.StepResult{CmdRecordPropAdd: a.recordPropAdd}
	for _, spec := range SchemaCommandSpecs() {
		verbs[spec.ID] = a.editSchema
	}
	for id, fn := range verbs {
		a.handle(id, fn)
	}
}

func (a *App) editSchema(s core.State, c core.Command) core.StepResult {
	msg, err := RunSchemaCommand(a.Store, a.schemaSource, c)
	switch {
	case errors.As(err, new(data.ExistsError)):
		return a.openExisting(s, err)
	case err != nil:
		a.fail(c.ID, err)
	default:
		a.say("%s", msg)
	}
	return core.Next(s)
}

// RunSchemaCommand applies the same atomic edit for each command surface.
// schema.noun.add creates a record of the noun meta-noun in store, which its
// writer (configsources.Nouns) turns into the noun: one act with every
// other create of a noun record.
func RunSchemaCommand(store *data.Store, source *config.SchemaSource, c core.Command) (string, error) {
	if source == nil {
		return "", fmt.Errorf("schemas.json needs a configuration directory")
	}
	switch c.ID {
	case CmdSchemaPropAdd:
		return addSchemaProp(source, c)
	case CmdSchemaNounAdd:
		return addSchemaNoun(store, c)
	}
	return "", fmt.Errorf("unknown schema command %q", c.ID)
}

func addSchemaProp(source *config.SchemaSource, c core.Command) (string, error) {
	noun := strings.TrimSpace(c.Arg("noun"))
	field := config.CustomFieldSpec{
		Name: strings.TrimSpace(c.Arg("name")), Type: core.ParamType(c.Arg("type")),
		Description: c.Arg("description"), Default: c.Args["default"],
		ShowFormat: strings.TrimSpace(c.Arg("showFormat")),
	}
	if choices := c.Args["enum"]; choices != nil {
		raw, err := json.Marshal(choices)
		if err != nil {
			return "", fmt.Errorf("enum: %w", err)
		}
		if err := json.Unmarshal(raw, &field.Enum); err != nil {
			return "", fmt.Errorf("enum must be a list of strings: %w", err)
		}
	}
	err := source.Update(func(cfg *config.SchemaOverlayFile) {
		if cfg.Extend == nil {
			cfg.Extend = make(map[string][]config.CustomFieldSpec)
		}
		cfg.Extend[noun] = append(cfg.Extend[noun], field)
	})
	return fmt.Sprintf("Added property %q to %q", field.Name, noun), err
}

// schemaNounKeys are the schema.noun.add params that are noun definition
// keys, carried to the noun record as they are.
var schemaNounKeys = []string{"title", "plural", "icon", "summaryField", "description", "fields"}

// addSchemaNoun creates the noun record: its kind (normalized, data.NormalizeID)
// is the record's ID, and an existing kind is an ExistsError naming it.
func addSchemaNoun(store *data.Store, c core.Command) (string, error) {
	if store == nil || !store.SourceWrites(kindNoun) {
		return "", fmt.Errorf("schemas.json needs a configuration directory")
	}
	fields := map[string]any{"kind": strings.TrimSpace(c.Arg("kind"))}
	for _, k := range schemaNounKeys {
		v, ok := c.Args[k]
		if text, isText := v.(string); isText && json.Valid([]byte(text)) && strings.HasPrefix(strings.TrimSpace(text), "[") {
			_ = json.Unmarshal([]byte(text), &v) // a list typed as JSON text (the palette form, a binding)
		}
		if ok && strings.TrimSpace(data.Text(v)) != "" {
			fields[k] = v
		}
	}
	actor := c.Actor
	if actor.Kind == "" {
		actor = User
	}
	rec, _, err := store.Create(data.CreateInput{Kind: kindNoun, Fields: fields}, actor)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("Added noun %q", rec.ID), nil
}
