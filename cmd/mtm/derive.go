package main

import (
	"errors"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/oden"
)

const recordDeriveUsage = "--from KIND:ID [--from KIND:ID ...] --to KIND [--inline] [--field k=v ...] [--format json|table]"

// mtmRecordDeriveCommand is `mtm record derive`: data.Store.DeriveRecord,
// the record.derive primitive for any source kinds and any target kind.
func mtmRecordDeriveCommand(g globalOpts) oden.Command {
	params := []oden.Parameter{
		{Name: "from", Type: "string", Repeatable: true, Description: "Source record as kind:id (repeatable, in order)"},
		{Name: "to", Type: "string", Description: "Kind of the record to create"},
		{Name: "inline", Type: "bool", Description: "Copy each source's body text instead of one reference line per source"},
		{Name: "field", Type: "string", Repeatable: true, Description: "Target field assignment (name=value); wins over derived values"},
		paramFormatJSON,
	}
	return oden.Command{
		Name:       "derive",
		Summary:    "create a record derived from other records (derived_from lineage)",
		Usage:      recordDeriveUsage,
		Parameters: params,
		Handle: func(c *oden.Ctx) error {
			p, err := c.Parse(params)
			if err != nil {
				return err
			}
			if len(p.Positional()) != 0 || len(p.Strings("from")) == 0 || p.String("to") == "" {
				return errors.New("usage: mtm record derive " + recordDeriveUsage)
			}
			store, err := openStoreWithSeed(g)
			if err != nil {
				return err
			}
			defer store.Close()
			return recordDeriveParsed(c, store, p)
		},
	}
}

func recordDeriveParsed(c *oden.Ctx, store *data.Store, p oden.Parsed) error {
	kind := p.String("to")
	if canonical, found := resolveNoun(kind); found {
		kind = canonical
	}
	sources := make([]core.Ref, 0, len(p.Strings("from")))
	for _, raw := range p.Strings("from") {
		ref, err := resolveRefArg(c.Context, store, raw, c.Stdin)
		if err != nil {
			return err
		}
		sources = append(sources, ref)
	}
	fields, err := parseFieldAssignments(schemaOf(store, kind), p.Strings("field"))
	if err != nil {
		return err
	}
	rec, _, err := store.DeriveRecord(data.DeriveInput{SourceRefs: sources, TargetKind: kind, Inline: p.Bool("inline"), Fields: fields}, cliActor)
	if err != nil {
		return err
	}
	return printRecordOne(c.Stdout, store, kind, recordFormat(p), rec)
}
