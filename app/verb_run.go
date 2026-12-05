package app

import (
	"fmt"
	"strings"

	"ofam.dev/matomeru/routes"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
)

// RunVerb runs one verb through the engine's one trigger, as a key, the
// palette or a composed verb's step sends it, over the app's current state
// with no terminal: the CLI (mtm do, mtm <noun> <verb>) builds the app over
// its store and runs any verb here. target is the record the verb acts on
// (nil: the focus). It returns the status line the verb left; an id no
// handler knows, or a verb that failed, is an error with the status line.
func (a *App) RunVerb(id string, target *core.Ref, args map[string]any, actor core.Actor) (string, error) {
	if actor.Kind == "" {
		actor = User
	}
	s := a.Shell.State
	a.status = ""
	result := &actionLogResult{}
	previous := a.actionResult
	a.actionResult = result
	defer func() { a.actionResult = previous }()
	cmd := core.Command{ID: id, Target: target, Args: args, Source: "cli", Actor: actor}
	res := a.Engine.Step(s, ui.ContextChain(a.View(s), s.ActiveFrame().FocusID, a.appFacts(s)), core.CommandEvent{Command: cmd})
	if len(res.Trace.Commands) > 0 && res.Trace.Commands[0].Handler == "emit" {
		return "", fmt.Errorf("no verb %q (mtm verb list)", id)
	}
	for _, eff := range res.Effects {
		a.effect(eff)
	}
	a.Shell.State = res.State
	if result.failure != "" {
		return a.status, fmt.Errorf("%s", a.status)
	}
	return a.status, nil
}

// NounVerb is a composed verb named after a noun (<kind>.<name>): the CLI
// offers it as `mtm <noun> <name>`.
type NounVerb struct {
	Name, ID, Description string
	Params                []core.ParamSpec
}

// NounVerbs lists the composed verbs whose id is kind followed by one more
// word (ui.tweak.load for ui.tweak), from the bundled verb files.
func NounVerbs(kind string) []NounVerb {
	all, err := routes.Composed()
	if err != nil {
		return nil
	}
	var out []NounVerb
	for _, v := range all {
		name, ok := strings.CutPrefix(v.ID, kind+".")
		if !ok || name == "" || strings.Contains(name, ".") {
			continue
		}
		out = append(out, NounVerb{Name: name, ID: v.ID, Description: v.Description, Params: v.Params})
	}
	return out
}
