package main

import (
	"os"
	"path/filepath"

	"ofam.dev/matomeru/app"
	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/config"
	"ofam.dev/oden"
)

// mtmDeriveLinksVerb is `mtm record derive-links [KIND...]` and, with kind
// set, `mtm <noun> derive-links`: it runs the nouns' link rules over the
// stored records (data.Store.DeriveLinks) in one undoable change set.
func mtmDeriveLinksVerb(kind string, g globalOpts) oden.Command {
	params := []oden.Parameter{
		{Name: "dry-run", Type: "bool", Description: "Report what would be related and created; write nothing"},
		{Name: "archived", Type: "bool", Description: "Also run the rules of archived records"},
		{Name: "list", Type: "bool", Description: "List every relation and record, not only the counts"},
	}
	usage := "[KIND...] [--dry-run] [--archived] [--list]"
	summary := "relate records to what their fields name (the nouns' link rules); idempotent"
	if kind != "" {
		usage = "[--dry-run] [--archived] [--list]"
	}
	return oden.Command{
		Name: "derive-links", Summary: summary, Usage: usage, Parameters: params,
		Handle: func(c *oden.Ctx) error {
			p, err := c.Parse(params)
			if err != nil {
				return err
			}
			kinds := p.Positional()
			if kind != "" {
				kinds = []string{kind}
			}
			store, err := openStoreWithSeed(g)
			if err != nil {
				return err
			}
			defer store.Close()
			res, err := store.DeriveLinks(data.DeriveLinksOptions{Kinds: kinds, IncludeArchived: p.Bool("archived"), DryRun: p.Bool("dry-run")}, cliActor)
			if err != nil {
				return err
			}
			if !p.Bool("list") {
				res.Relations, res.Records = nil, nil
			}
			return emit(c.Stdout, p, res, oden.View{})
		},
	}
}

// cliAutoLink is settings.json's relations.autoLink (default on).
func cliAutoLink() bool {
	raw, err := os.ReadFile(filepath.Join(configDir(), "settings.json"))
	if err != nil {
		return true
	}
	settings, err := config.LoadSettings(raw, app.DefaultSettings())
	if err != nil {
		return true
	}
	return settings.Bool(app.SetRelationsAutoLink, true)
}
