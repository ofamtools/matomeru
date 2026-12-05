package main

import (
	"errors"
	"fmt"
	"io"
	"text/tabwriter"

	"ofam.dev/matomeru/data"
	"ofam.dev/oden"
)

func mtmServiceCommands(g globalOpts) []oden.Command {
	return []oden.Command{mtmServiceCheckSubcmd(g)}
}

// mtmServiceCheckSubcmd is `mtm service check [<id>]`: probe one service, or
// every unarchived one, now, and store what the probe found. Each service is
// asked for by ID, so each probeable one gets a fresh checkedAt.
func mtmServiceCheckSubcmd(g globalOpts) oden.Command {
	params := []oden.Parameter{paramFormat}
	const use = "usage: mtm service check [<id>] [--format json|table]"
	return oden.Command{
		Name:       "check",
		Summary:    "probe services now (TCP port, else pid) and store whether each is running",
		Usage:      "[<id>] [--format json|table]",
		Parameters: params,
		Handle: func(c *oden.Ctx) error {
			p, err := c.Parse(params)
			if err != nil {
				return err
			}
			pos := p.Positional()
			if len(pos) > 1 {
				return errors.New(use)
			}
			store, err := openStoreWithSeed(g)
			if err != nil {
				return err
			}
			defer store.Close()

			var ids []string
			if len(pos) == 1 {
				id, err := resolveRecordID(c.Context, store, data.KindService, pos[0], c.Stdin, use)
				if err != nil {
					return err
				}
				ids = []string{id}
			} else {
				res, err := store.Query(data.Query{Kind: data.KindService})
				if err != nil {
					return err
				}
				for _, rec := range res.Items {
					ids = append(ids, rec.ID)
				}
			}
			results := make([]data.ServiceCheckResult, 0, len(ids))
			for _, id := range ids {
				one, err := data.CheckServices(store, id, data.DefaultServiceProbeTimeout, cliActor)
				if err != nil {
					return err
				}
				results = append(results, one...)
			}
			if p.Format() == oden.FormatJSON {
				return printJSON(c.Stdout, results)
			}
			return printServiceCheckTable(c.Stdout, results)
		},
	}
}

func printServiceCheckTable(w io.Writer, results []data.ServiceCheckResult) error {
	if len(results) == 0 {
		fmt.Fprintln(w, "no services")
		return nil
	}
	tw := tabwriter.NewWriter(w, 2, 8, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tNAME\tSTATUS\tWAS\tPORT\tPID\tURL\tCHECKED")
	for _, r := range results {
		status := r.Status
		if !r.Probeable {
			status += " (not probed: no port or pid)"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
			r.ID, r.Name, status, r.Previous, positiveText(r.Port), positiveText(r.PID), r.URL, r.CheckedAt)
	}
	return tw.Flush()
}

// positiveText is n as text, or empty when it is unset.
func positiveText(n int) string {
	if n <= 0 {
		return ""
	}
	return fmt.Sprint(n)
}
