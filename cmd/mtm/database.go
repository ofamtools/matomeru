package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"ofam.dev/matomeru/app"
	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/internal/dbsource"
	"ofam.dev/ochazuke/config"
	"ofam.dev/oden"
)

// cliDatabaseSettings reads the database.* settings from settings.json,
// falling back to their defaults.
func cliDatabaseSettings() dbsource.Settings {
	defaults := dbsource.Settings{PageSize: dbsource.DefaultPageSize, QueryRows: dbsource.DefaultQueryRows, OwnReadOnly: true}
	raw, err := os.ReadFile(filepath.Join(configDir(), "settings.json"))
	if err != nil {
		return defaults
	}
	settings, err := config.LoadSettings(raw, app.DefaultSettings())
	if err != nil {
		return defaults
	}
	return dbsource.SettingsFrom(settings.Int, settings.Bool)
}

func cliDatabaseSource(store *data.Store) *dbsource.Source {
	return &dbsource.Source{Store: store, Settings: cliDatabaseSettings}
}

// mtmDatabaseCommands are the database nouns' own verbs; withNounVerbs adds
// list, show, edit, delete, ... to each.
func mtmDatabaseCommands(g globalOpts) []oden.Command {
	openParams := []oden.Parameter{
		{Name: "read-only", Type: "string", Description: "true opens read-only, false writable (sets the record's readOnly field); empty or omitted keeps it"},
		paramFormatJSON,
	}
	pageParams := []oden.Parameter{
		{Name: "delta", Type: "int", Default: "1", Description: "pages to move (negative moves back)"},
		{Name: "offset", Type: "int", Description: "move the window to this row instead"},
		{Name: "slide", Type: "string", Description: "slide the window instead, clamped to the table: N rows (negative back), Np pages, end (the last window) or start; empty or omitted pages by --delta"},
		paramFormatJSON,
	}
	return []oden.Command{
		{
			Name: "database", Aliases: []string{"databases"}, Summary: "SQLite files opened for inspection and editing",
			Category: "Records",
			Children: []oden.Command{{
				Name:       "open",
				Summary:    "open a SQLite file: make or reuse its database record (its tables, columns and rows are then served)",
				Usage:      "<path> [--read-only=true|false] [--format json|table]",
				Parameters: openParams,
				Handle: func(c *oden.Ctx) error {
					p, err := c.Parse(openParams)
					if err != nil {
						return err
					}
					if len(p.Positional()) != 1 {
						return errors.New("usage: mtm database open <path> [--read-only=true|false]")
					}
					store, err := openStoreWithSeed(g)
					if err != nil {
						return err
					}
					defer store.Close()
					var ro *bool
					switch v := strings.TrimSpace(p.String("read-only")); v {
					case "":
					case "true", "false":
						b := v == "true"
						ro = &b
					default:
						return fmt.Errorf("--read-only %s is not true or false", v)
					}
					rec, _, err := cliDatabaseSource(store).Open(p.Positional()[0], ro, time.Now(), cliActor)
					if err != nil {
						return err
					}
					return printRecordOne(c.Stdout, store, dbsource.KindDatabase, recordFormat(p), rec)
				},
			}},
		},
		{
			Name: dbsource.KindQuery, Summary: "SQL kept for a database", Category: "Records",
			Children: []oden.Command{{
				Name:       "run",
				Summary:    "run the query: rows go to its result page; lastRunAt, rowCount, affected and lastError are recorded",
				Usage:      "<id>",
				Parameters: []oden.Parameter{paramFormatJSON},
				Handle: func(c *oden.Ctx) error {
					p, err := c.Parse([]oden.Parameter{paramFormatJSON})
					if err != nil {
						return err
					}
					use := "usage: mtm db.query run <id>"
					if len(p.Positional()) != 1 {
						return errors.New(use)
					}
					store, err := openStoreWithSeed(g)
					if err != nil {
						return err
					}
					defer store.Close()
					id, err := resolveRecordID(c.Context, store, dbsource.KindQuery, p.Positional()[0], c.Stdin, use)
					if err != nil {
						return err
					}
					run, err := cliDatabaseSource(store).RunQuery(c.Context, id, time.Now(), cliActor)
					if perr := printJSON(c.Stdout, run); perr != nil {
						return perr
					}
					return err
				},
			}},
		},
		{
			Name: dbsource.KindTable, Summary: "tables of opened databases", Category: "Records",
			Children: []oden.Command{{
				Name:       "page",
				Summary:    "move the table's rows window by --delta pages (database.pageSize rows) or to --offset",
				Usage:      "<id> [--delta N | --offset N]",
				Parameters: pageParams,
				Handle: func(c *oden.Ctx) error {
					p, err := c.Parse(pageParams)
					if err != nil {
						return err
					}
					use := "usage: mtm db.table page <id> [--delta N | --offset N]"
					if len(p.Positional()) != 1 {
						return errors.New(use)
					}
					store, err := openStoreWithSeed(g)
					if err != nil {
						return err
					}
					defer store.Close()
					// A db.row or db.column id names its table's window too.
					id, err := resolveRecordID(c.Context, store, dbsource.KindTable, dbsource.TableOf(p.Positional()[0]), c.Stdin, use)
					if err != nil {
						return err
					}
					var at *int
					if p.Has("offset") {
						v := p.Int("offset")
						at = &v
					}
					var offset int
					if slide := strings.TrimSpace(p.String("slide")); slide != "" {
						offset, err = cliDatabaseSource(store).SlideTable(id, slide, cliActor)
					} else {
						offset, err = cliDatabaseSource(store).PageTable(id, p.Int("delta"), at, cliActor)
					}
					if err != nil {
						return err
					}
					if p.Format() == "json" {
						return printJSON(c.Stdout, map[string]any{"table": id, "offset": offset})
					}
					_, err = fmt.Fprintf(c.Stdout, "%s offset %d\n", id, offset)
					return err
				},
			}},
		},
	}
}
