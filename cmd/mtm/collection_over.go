package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"ofam.dev/matomeru/app"
	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/config"
	"ofam.dev/ochazuke/core"
	"ofam.dev/oden"
)

// --over runs a record verb once per record a list holds (or per ref
// given), the way the over argument does in the TUI, MCP and bindings.
var (
	paramOver = oden.Parameter{
		Name: "over", Type: "string",
		Description: "run on each member of this list (list:ID) or on each of these refs (kind:id,kind:id)",
	}
	paramOverDepth = oden.Parameter{
		Name: "over-depth", Type: "int",
		Description: "how deep --over opens nested lists: 1 direct members, 0 every level (default: setting collections.over.depth)",
	}
)

// overResult is one member's run: its ref and label, and its error.
type overResult struct {
	Ref       string `json:"ref"`
	Label     string `json:"label,omitempty"`
	ChangeSet int64  `json:"changeSet,omitempty"`
	Error     string `json:"error,omitempty"`
}

// overReport is what a run over members prints: each member's result, the
// counts, and the command that takes the whole run back.
type overReport struct {
	Over    string       `json:"over"`
	Verb    string       `json:"verb"`
	Done    int          `json:"done"`
	Failed  int          `json:"failed"`
	Results []overResult `json:"results"`
	Undo    string       `json:"undo,omitempty"`
}

// runCLIOver runs fn on each record --over names, in order. A member that
// fails is reported and the others still run; the command fails when every
// member failed.
func runCLIOver(c *oden.Ctx, g globalOpts, p oden.Parsed, verb, done string, fn func(*data.Store) func(core.Ref, core.Actor) (*data.Record, *data.ChangeSet, error)) error {
	if len(p.Positional()) != 0 {
		return fmt.Errorf("--over names the records: drop the id")
	}
	store, err := openStoreWithSeed(g)
	if err != nil {
		return err
	}
	defer store.Close()
	depth := p.Int("over-depth")
	if !p.Has("over-depth") {
		depth = cliOverDepth()
	}
	members, err := store.OverRefs(p.String("over"), depth)
	if err != nil {
		return err
	}
	rep := overReport{Over: p.String("over"), Verb: verb, Results: []overResult{}}
	write := fn(store)
	labels := store.ResolveRefsFor(members)
	var first int64
	for _, ref := range members {
		res := overResult{Ref: data.RefText(ref), Label: labels.Presentation(ref, data.FormChip).Label}
		_, cs, err := write(ref, cliActor)
		switch {
		case err != nil:
			res.Error = err.Error()
			rep.Failed++
		default:
			rep.Done++
			if cs != nil {
				res.ChangeSet = cs.Number
				if first == 0 {
					first = cs.Number
				}
			}
		}
		rep.Results = append(rep.Results, res)
	}
	if first > 0 {
		rep.Undo = fmt.Sprintf("mtm undo --change %d --to", first)
	}
	if err := emit(c.Stdout, p, rep, oden.View{Line: overReportText(rep, done)}); err != nil {
		return err
	}
	if rep.Failed > 0 && rep.Done == 0 {
		return fmt.Errorf("%s over %s: every member failed", verb, rep.Over)
	}
	return nil
}

// cliOverDepth is settings.json's collections.over.depth, else 1 (direct
// members).
func cliOverDepth() int {
	raw, err := os.ReadFile(filepath.Join(configDir(), "settings.json"))
	if err != nil {
		return 1
	}
	settings, err := config.LoadSettings(raw, app.DefaultSettings())
	if err != nil {
		return 1
	}
	return settings.Int(app.SetCollectionsOverDepth, 1)
}

// overReportText is the text form: one line per member, then the counts
// and the undo command.
func overReportText(rep overReport, done string) string {
	var b strings.Builder
	for _, r := range rep.Results {
		name := r.Ref
		if r.Label != "" {
			name = r.Label + " (" + r.Ref + ")"
		}
		if r.Error != "" {
			fmt.Fprintf(&b, "failed %s: %s\n", name, r.Error)
			continue
		}
		fmt.Fprintf(&b, "%s %s\n", done, name)
	}
	fmt.Fprintf(&b, "%s over %s: %d of %d members", rep.Verb, rep.Over, rep.Done, len(rep.Results))
	if rep.Failed > 0 {
		fmt.Fprintf(&b, ", %d failed", rep.Failed)
	}
	if rep.Undo != "" {
		b.WriteString(" · undo all: " + rep.Undo)
	}
	return b.String()
}
