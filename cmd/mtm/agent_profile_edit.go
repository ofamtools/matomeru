package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/internal/configsources"
	"ofam.dev/oden"
)

// mtmConfigCollectionCommands are the CLI verbs of the nouns served from the
// user's agent config files (configsources.Collections: agent.profile,
// prompt.segment, agent.role), one command tree per collection built from
// the same data: `mtm agent.profile list|show|edit|duplicate|set-default|
// disable|enable`. Each writer changes one entry of the file through the
// collection's writer (only the fields that differ from a built-in are
// kept) after a dated backup.
func mtmConfigCollectionCommands() []oden.Command {
	var out []oden.Command
	for _, c := range configsources.Collections("", nil) {
		cmd := configCollectionCommand(c.Name, c.Category)
		cmd.Aliases = c.CommandAliases
		out = append(out, cmd)
	}
	return out
}

func configCollection(name string) configsources.Collection {
	c, _ := configsources.CollectionNamed(configDir(), name, time.Now)
	return c
}

func configCollectionCommand(name, category string) oden.Command {
	if category == "" {
		category = "Agents"
	}
	children := []oden.Command{
		{
			Name:    "list",
			Summary: "list the " + name + " records (built-ins + the user's file), with where each is defined",
			Usage:   "[--json]",
			Handle: func(c *oden.Ctx) error {
				p, err := c.Parse(nil)
				if err != nil {
					return err
				}
				recs, err := configCollection(name).Records(name)
				if err != nil {
					return err
				}
				if p.Format() == "json" {
					return printJSON(c.Stdout, recs)
				}
				tw := tabwriter.NewWriter(c.Stdout, 2, 8, 2, ' ', 0)
				fmt.Fprintln(tw, "ID\tSOURCE\tOVERRIDES\tDISABLED")
				for _, r := range recs {
					fmt.Fprintf(tw, "%s\t%v\t%v\t%v\n", r.ID, r.Fields[configsources.FieldSource], r.Fields[configsources.FieldOverrides], r.Fields["disabled"] == true)
				}
				return tw.Flush()
			},
		},
		{
			Name:    "show",
			Summary: "show one " + name + ": every field as served and what the user's file holds for it",
			Usage:   "<id>",
			Handle: func(c *oden.Ctx) error {
				args, err := collectionArgs(c, name, "show", "<id>", 1, 1)
				if err != nil {
					return err
				}
				served, owned, ok, err := configCollection(name).Current(name, args[0])
				if err != nil {
					return err
				}
				if !ok {
					return fmt.Errorf("no %s %q (mtm %s list)", name, args[0], name)
				}
				p, err := c.Parse(nil)
				if err != nil {
					return err
				}
				return emit(c.Stdout, p, map[string]any{"fields": served, "userFile": owned}, oden.View{})
			},
		},
		collectionWriter(name, "edit", "<id> <field> [value]", "set a field (an empty value removes it, so the built-in shows again)", 2, 3,
			func(col configsources.Collection, args []string) (string, error) {
				if len(args) < 3 || strings.TrimSpace(args[2]) == "" {
					return "removed " + args[0] + " " + args[1], col.Write(name, args[0], nil, []string{args[1]})
				}
				return "edited " + args[0] + " " + args[1], col.Write(name, args[0], map[string]any{args[1]: cliValue(args[2])}, nil)
			}),
		collectionWriter(name, "duplicate", "<id> [new-id]", "copy into a new entry of the user's file", 1, 2,
			func(col configsources.Collection, args []string) (string, error) {
				newID := ""
				if len(args) > 1 {
					newID = args[1]
				}
				id, err := duplicateRecord(col, name, args[0], newID)
				return "duplicated " + args[0] + " as " + id, err
			}),
		collectionWriter(name, "set-default", "<id>", "make it the file's default", 1, 1,
			func(col configsources.Collection, args []string) (string, error) {
				msg := args[0] + " is the default " + name
				if col.DefaultPath != "" {
					msg += " (" + col.DefaultKey + " in " + col.DefaultPath + ")"
				}
				return msg, col.Write(name, args[0], map[string]any{col.DefaultFieldName(): true}, nil)
			}),
		collectionWriter(name, "disable", "<id>", "archive: set its archive field (disabled)", 1, 1,
			func(col configsources.Collection, args []string) (string, error) {
				return archiveRecord(col, name, args[0], true)
			}),
		collectionWriter(name, "enable", "<id>", "restore: clear its archive field", 1, 1,
			func(col configsources.Collection, args []string) (string, error) {
				return archiveRecord(col, name, args[0], false)
			}),
	}
	return oden.Command{
		Name:     name,
		Summary:  "the " + name + " noun's records in the user's config file: list, show and write them",
		Category: category,
		Children: children,
	}
}

func collectionArgs(c *oden.Ctx, name, verb, usage string, minArgs, maxArgs int) ([]string, error) {
	p, err := c.Parse(nil)
	if err != nil {
		return nil, err
	}
	args := p.Positional()
	if len(args) < minArgs || len(args) > maxArgs {
		return nil, fmt.Errorf("usage: mtm %s %s %s", name, verb, usage)
	}
	return args, nil
}

// collectionWriter is one writer verb of a collection: apply, then print
// what changed and the file.
func collectionWriter(name, verb, usage, summary string, minArgs, maxArgs int, apply func(configsources.Collection, []string) (string, error)) oden.Command {
	return oden.Command{
		Name:    verb,
		Aliases: verbAliases(verb),
		Summary: summary + " (dated backup first)",
		Usage:   usage,
		Handle: func(c *oden.Ctx) error {
			args, err := collectionArgs(c, name, verb, usage, minArgs, maxArgs)
			if err != nil {
				return err
			}
			col := configCollection(name)
			msg, err := apply(col, args)
			if err != nil {
				return err
			}
			fmt.Fprintf(c.Stdout, "%s (%s)\n", msg, col.Path)
			return nil
		},
	}
}

// cliValue reads a typed value as JSON when it parses (true, 3, ["a"]),
// else as text.
func cliValue(raw string) any {
	var v any
	if err := json.Unmarshal([]byte(raw), &v); err == nil {
		return v
	}
	return raw
}

func archiveRecord(col configsources.Collection, name, id string, archived bool) (string, error) {
	field := col.ArchiveField(name)
	if field == "" {
		return "", fmt.Errorf("%s has no archive field in its file; archive it in mtm", name)
	}
	verb := map[bool]string{true: "disabled ", false: "enabled "}[archived]
	return verb + id, col.Write(name, id, map[string]any{field: archived}, nil)
}

// duplicateRecord copies id's served fields (references as ids, derived
// fields left out) into a new entry newID (default id-copy, id-copy-2, ...).
func duplicateRecord(col configsources.Collection, name, id, newID string) (string, error) {
	served, _, ok, err := col.Current(name, id)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", fmt.Errorf("no %s %q (mtm %s list)", name, id, name)
	}
	recs, err := col.Records(name)
	if err != nil {
		return "", err
	}
	taken := func(x string) bool {
		return slices.ContainsFunc(recs, func(r data.Record) bool { return r.ID == x })
	}
	newID = strings.TrimSpace(newID)
	if newID == "" {
		newID = id + "-copy"
		for n := 2; taken(newID); n++ {
			newID = fmt.Sprintf("%s-copy-%d", id, n)
		}
	} else if taken(newID) {
		return "", errors.New(name + " " + newID + " exists already")
	}
	fields := maps.Clone(served)
	for _, k := range []string{"id", configsources.FieldSource, configsources.FieldDefinedIn, configsources.FieldOverrides, configsources.FieldBuiltIn, configsources.FieldDefault, col.DefaultFieldName()} {
		delete(fields, k)
	}
	if field := col.ArchiveField(name); field != "" {
		delete(fields, field)
	}
	return newID, col.Write(name, newID, fields, nil)
}

// verbAliases is the snake_case spelling of a hyphenated verb.
func verbAliases(verb string) []string {
	if alias := strings.ReplaceAll(verb, "-", "_"); alias != verb {
		return []string{alias}
	}
	return nil
}
