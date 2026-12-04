package main

import (
	"errors"
	"fmt"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/oden"
)

// mtmTagVerb builds `mtm <noun> tag|untag <id> <tag...>`: it adds tags to (or
// removes them from) a record of any noun and prints the tags it now has.
// Each tag may itself be a comma-separated list.
func mtmTagVerb(noun, kind string, g globalOpts, remove bool) oden.Command {
	name, summary := "tag", fmt.Sprintf("add tags to a %s", noun)
	if remove {
		name, summary = "untag", fmt.Sprintf("remove tags from a %s", noun)
	}
	return oden.Command{
		Name:    name,
		Summary: summary,
		Usage:   "<id> <tag...>",
		Handle: func(c *oden.Ctx) error {
			p, err := c.Parse(nil)
			if err != nil {
				return err
			}
			pos := p.Positional()
			use := fmt.Sprintf("usage: mtm %s %s <id> <tag...>", noun, name)
			if len(pos) < 2 {
				return errors.New(use)
			}
			var tags []string
			for _, arg := range pos[1:] {
				tags = append(tags, data.SplitTagNames(arg)...)
			}
			if len(tags) == 0 {
				return errors.New(use)
			}
			store, err := openStoreWithSeed(g)
			if err != nil {
				return err
			}
			defer store.Close()
			id, err := resolveRecordID(c.Context, store, kind, pos[0], c.Stdin, use)
			if err != nil {
				return err
			}
			ref := core.Ref{Kind: kind, ID: id}
			write := store.Tag
			if remove {
				write = store.Untag
			}
			for _, tag := range tags {
				if _, err := write(ref, tag, cliActor); err != nil {
					return err
				}
			}
			now, err := store.Tags(ref)
			if err != nil {
				return err
			}
			if now == nil {
				now = []string{}
			}
			return emit(c.Stdout, p, map[string]any{"ref": data.RefText(ref), "tags": now}, oden.View{})
		},
	}
}
