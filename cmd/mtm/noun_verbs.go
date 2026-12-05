package main

import (
	"context"
	"io"
	"slices"

	"ofam.dev/matomeru/data"
	"ofam.dev/oden"
)

// withNounVerbs gives a command named after a noun (binding, harness, a
// config-file collection) every verb of the generic noun command it does not
// define itself: get, edit, star, archive, snooze, ... over the store, so a
// noun with a command of its own keeps the verbs every noun has, and the
// composed verbs named after its kind (ui.tweak.load: mtm ui.tweak load).
// Its own verbs win, name and alias.
func withNounVerbs(cmd oden.Command, g globalOpts) oden.Command {
	kind := cmd.Name
	if resolved, ok := resolveNoun(kind); ok {
		kind = resolved
	}
	taken := map[string]bool{}
	for _, c := range cmd.Children {
		taken[c.Name] = true
		for _, a := range c.Aliases {
			taken[a] = true
		}
	}
	generic := buildNounCommand(nounSpec{name: cmd.Name, kind: kind}, g)
	children := append(generic.Children, nounVerbCommands(kind, g)...)
	for _, c := range children {
		if taken[c.Name] {
			continue
		}
		c.Aliases = slices.DeleteFunc(slices.Clone(c.Aliases), func(a string) bool { return taken[a] })
		cmd.Children = append(cmd.Children, c)
	}
	return cmd
}

// resolveStoredID is resolveRecordID for a verb that writes the record: a
// record a source serves that the store keeps no shadow of yet gets one in
// the same change set as the write (the store does it), so star, archive,
// snooze and edits work on it and one undo takes back both. An edit of a
// field its source has a writer for still writes the source
// (data.RecordWriter).
func resolveStoredID(ctx context.Context, store *data.Store, kind, query string, stdin io.Reader, usageMsg string) (string, error) {
	return resolveRecordID(ctx, store, kind, query, stdin, usageMsg)
}
