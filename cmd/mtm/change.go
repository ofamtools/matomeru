package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"text/tabwriter"

	"ofam.dev/matomeru/app"
	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/config"
	"ofam.dev/oden"
)

var undoParams = []oden.Parameter{
	{Name: "change", Type: "int", Description: "undo this change set alone (default: the last CLI change)"},
	{Name: "to", Type: "bool", Description: "with --change: undo back to it (it and every later change of the same actor)"},
	{Name: "on-later", Type: "string", Enum: data.UndoOnLaterValues(), Description: "with --change: keep, overwrite or refuse a field a later change also wrote (default: the undo.onLater setting)"},
}

var redoParams = []oden.Parameter{
	{Name: "change", Type: "int", Description: "redo the undo of this change set (or this undo); default: the last CLI undo"},
	{Name: "on-later", Type: "string", Enum: data.UndoOnLaterValues(), Description: "with --change: keep, overwrite or refuse a field a later change also wrote"},
}

// cliUndoOnLater is the on-later rule: the flag, else settings.json's
// undo.onLater, else keep.
func cliUndoOnLater(flag string) string {
	if flag != "" {
		return flag
	}
	raw, err := os.ReadFile(filepath.Join(configDir(), "settings.json"))
	if err != nil {
		return data.UndoOnLaterKeep
	}
	settings, err := config.LoadSettings(raw, app.DefaultSettings())
	if err != nil {
		return data.UndoOnLaterKeep
	}
	return settings.String(app.SetUndoOnLater, data.UndoOnLaterKeep)
}

func mtmUndoCommand(g globalOpts) oden.Command {
	return oden.Command{
		Name:       "undo",
		Summary:    "undo the last CLI change, or one change set (--change N [--to])",
		Usage:      "[--change N [--to] [--on-later keep|overwrite|refuse]]",
		Category:   "Records",
		Parameters: undoParams,
		Handle: func(c *oden.Ctx) error {
			p, err := c.Parse(undoParams)
			if err != nil {
				return err
			}
			if len(p.Positional()) != 0 {
				return errors.New("usage: mtm undo [--change N [--to] [--on-later keep|overwrite|refuse]]")
			}
			store, err := openStoreWithSeed(g)
			if err != nil {
				return err
			}
			defer store.Close()
			n := int64(p.Int("change"))
			onLater := cliUndoOnLater(p.String("on-later"))
			switch {
			case n > 0 && p.Bool("to"):
				res, err := store.UndoTo(n, cliActor, onLater)
				if err != nil {
					return err
				}
				return emit(c.Stdout, p, res, oden.View{})
			case n > 0:
				res, err := store.UndoChangeSetWith(n, cliActor, onLater)
				if err != nil {
					return err
				}
				return emit(c.Stdout, p, res, oden.View{})
			}
			cs, err := store.UndoLast(cliActor)
			if err != nil {
				return err
			}
			return emit(c.Stdout, p, cs, changeView("undid", "", cs))
		},
	}
}

func mtmRedoCommand(g globalOpts) oden.Command {
	return oden.Command{
		Name:       "redo",
		Summary:    "redo the last undone CLI change, or the undo of one change set (--change N)",
		Usage:      "[--change N [--on-later keep|overwrite|refuse]]",
		Category:   "Records",
		Parameters: redoParams,
		Handle: func(c *oden.Ctx) error {
			p, err := c.Parse(redoParams)
			if err != nil {
				return err
			}
			if len(p.Positional()) != 0 {
				return errors.New("usage: mtm redo [--change N]")
			}
			store, err := openStoreWithSeed(g)
			if err != nil {
				return err
			}
			defer store.Close()
			if n := int64(p.Int("change")); n > 0 {
				res, err := store.RedoChangeSetWith(n, cliActor, cliUndoOnLater(p.String("on-later")))
				if err != nil {
					return err
				}
				return emit(c.Stdout, p, res, oden.View{})
			}
			cs, err := store.RedoLast(cliActor)
			if err != nil {
				return err
			}
			return emit(c.Stdout, p, cs, changeView("redid", "", cs))
		},
	}
}

var changeListParams = []oden.Parameter{
	{Name: "limit", Type: "int", Default: "0", Description: "newest N change sets (0 = all)"},
}

// mtmChangeCommand is the change noun on the CLI: change sets, newest first.
func mtmChangeCommand(g globalOpts) oden.Command {
	return oden.Command{
		Name:     "change",
		Aliases:  []string{"changes"},
		Summary:  "list and show change sets (undo with mtm undo --change N)",
		Category: "Records",
		Children: []oden.Command{
			{
				Name:       "list",
				Summary:    "list change sets, newest first",
				Usage:      "[--limit N] [--json]",
				Parameters: changeListParams,
				Handle: func(c *oden.Ctx) error {
					p, err := c.Parse(changeListParams)
					if err != nil {
						return err
					}
					store, err := openStoreWithSeed(g)
					if err != nil {
						return err
					}
					defer store.Close()
					sets, err := store.History(nil, p.Int("limit"))
					if err != nil {
						return err
					}
					if p.Format() == "json" {
						return printJSON(c.Stdout, sets)
					}
					tw := tabwriter.NewWriter(c.Stdout, 2, 8, 2, ' ', 0)
					fmt.Fprintln(tw, "NUMBER\tACTION\tACTOR\tSUMMARY")
					for _, cs := range sets {
						fmt.Fprintf(tw, "%d\t%s\t%s:%s\t%s\n", cs.Number, cs.Action, cs.Actor.Kind, cs.Actor.ID, cs.Summary)
					}
					return tw.Flush()
				},
			},
			{
				Name:    "show",
				Summary: "show one change set as JSON: every field change and conflict",
				Usage:   "NUMBER",
				Handle: func(c *oden.Ctx) error {
					p, err := c.Parse(nil)
					if err != nil {
						return err
					}
					pos := p.Positional()
					if len(pos) != 1 {
						return errors.New("usage: mtm change show NUMBER")
					}
					n, err := strconv.ParseInt(pos[0], 10, 64)
					if err != nil {
						return fmt.Errorf("change number %q: %w", pos[0], err)
					}
					store, err := openStoreWithSeed(g)
					if err != nil {
						return err
					}
					defer store.Close()
					cs, err := store.ChangeSet(n)
					if err != nil {
						return err
					}
					return emit(c.Stdout, p, cs, oden.View{})
				},
			},
		},
	}
}
