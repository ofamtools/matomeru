package subsystems

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"ofam.dev/matomeru/subsystems/values"
)

func (p *Prototype) stepCommandsOpen(rs values.RunState, args values.Args) values.RunState {
	screen := rs.Screen()
	chain := p.actions.Evaluate(values.KeyEvent{}, screen).Chain()
	specs := p.catalog.Open()
	rows := commandChoices(chain, specs)
	page, err := p.ui.Open(values.Route{View: args.String("page", "palette"), Params: values.Map{"items": rows}})
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithScreen(screen.Push(page))
}

func commandChoices(chain values.ResponderChain, catalog values.Catalog) []values.Record {
	var rows []values.Record
	seen := map[string]bool{}
	bindings := chain.Help()
	for depth, responder := range chain.Path() {
		end := 0
		for end < len(bindings) && bindings[end].Depth == depth {
			end++
		}
		rows = append(rows, responderChoices(catalog, depth, responder, bindings[:end], seen)...)
		bindings = bindings[end:]
	}
	verbs := catalog.AllVerbs()
	slices.SortFunc(verbs, func(a, b values.VerbSpec) int { return cmp.Compare(a.ID, b.ID) })
	for _, verb := range verbs {
		if !seen[verb.ID] {
			rows = append(rows, commandChoice(verb.ID, values.Command{Verb: verb.ID}, verb))
		}
	}
	return rows
}

func responderChoices(catalog values.Catalog, depth int, responder values.Capable, bindings []values.LiveBinding, seen map[string]bool) []values.Record {
	var rows []values.Record
	atDepth := map[string]bool{}
	add := func(cap values.Capability, args values.Args) {
		if atDepth[cap.Name] {
			return
		}
		atDepth[cap.Name], seen[cap.Name] = true, true
		verb, _ := catalog.Verb(cap.Name)
		if verb.Description == "" {
			verb.Description = cap.Hint
		}
		command := values.Command{Verb: cap.Name, Owner: cap.Owner, Args: args}
		rows = append(rows, commandChoice(fmt.Sprintf("%d/%s", depth, cap.Name), command, verb))
	}
	for _, cap := range responder.Capabilities() {
		i := slices.IndexFunc(bindings, func(binding values.LiveBinding) bool { return binding.Capability.Name == cap.Name })
		var args values.Args
		if i >= 0 {
			args = maps.Clone(bindings[i].Rule.Args)
		}
		add(cap, args)
	}
	for _, binding := range bindings {
		add(binding.Capability, maps.Clone(binding.Rule.Args))
	}
	return rows
}

func commandChoice(id string, command values.Command, verb values.VerbSpec) values.Record {
	description := verb.Description
	if !command.Owner.IsZero() {
		description = command.Owner.String() + " · " + description
	}
	return values.NewRecord(values.Ref{Kind: "verb", ID: id}, values.Schema{Kind: "verb"}, values.Map{
		"title": command.Verb, "description": description, "command": command, "params": verb.Params,
	}, nil, nil)
}

func (p *Prototype) stepCommandsChoose(rs values.RunState, args values.Args) values.RunState {
	region, _ := rs.Screen().Top().Page().FocusedRegion()
	choice, ok := region.Selected()
	if !ok {
		return rs
	}
	raw := choice.Raw()
	cmd, ok := raw["command"].(values.Command)
	if !ok {
		cmd.Verb, _ = raw["command"].(string)
	}
	if cmd.Verb == "" {
		return rs.Fail(fmt.Errorf("%s does not contain a command", choice.Ref()))
	}
	params, _ := raw["params"].([]values.ParamSpec)
	if (args.Bool("editArgs", false) && len(params) > 0) || len(missingArguments(cmd.Args, params)) > 0 {
		page, err := p.commandArguments(cmd, params, args.String("argumentsPage", "arguments"))
		if err != nil {
			return rs.Fail(err)
		}
		return rs.WithScreen(rs.Screen().Push(page))
	}
	if !args.Bool("keepOpen", false) {
		rs = rs.WithScreen(rs.Screen().Pop())
	}
	return rs.Invoke(cmd)
}

func missingArguments(args values.Args, params []values.ParamSpec) []string {
	var missing []string
	for _, param := range params {
		if _, present := args[param.Name]; param.Required && !present {
			missing = append(missing, param.Name)
		}
	}
	return missing
}

// commandArguments opens the arguments page (a JSON page config) with the
// verb's parameters as its Markdown and a regular text input in its focused
// region, so it uses the same overlay and text editing actions as the
// chooser. JSON preserves typed verb arguments.
func (p *Prototype) commandArguments(cmd values.Command, params []values.ParamSpec, view string) (values.Page, error) {
	lines := []string{"## " + cmd.Verb, ""}
	for _, param := range params {
		lines = append(lines, fmt.Sprintf("- **%s** (%s): %s", param.Name, param.Type, param.Description))
	}
	lines = append(lines, "", "Enter arguments as a JSON object.")
	page, err := p.ui.Open(values.Route{View: view, Params: values.Map{"markdown": strings.Join(lines, "\n")}})
	if err != nil {
		return values.Page{}, err
	}
	editor := values.NewTextInput(page.FocusID()+"/input", "Arguments", "", "insert",
		p.submitCommandArguments(cmd, params),
		func(rs values.RunState) values.RunState { return rs.WithScreen(rs.Screen().Pop()) },
	)
	return page.UpdateRegion(page.FocusID(), func(r values.Region) values.Region { return r.WithInput(editor) }), nil
}

func (p *Prototype) submitCommandArguments(cmd values.Command, params []values.ParamSpec) func(values.RunState, string) values.RunState {
	return func(rs values.RunState, text string) values.RunState {
		args := make(values.Args)
		maps.Copy(args, cmd.Args)
		if err := json.Unmarshal([]byte(text), &args); err != nil || args == nil {
			return rs.Fail(fmt.Errorf("enter command arguments as a JSON object"))
		}
		if missing := missingArguments(args, params); len(missing) > 0 {
			return rs.Fail(fmt.Errorf("missing arguments: %s", strings.Join(missing, ", ")))
		}
		next := cmd
		next.Args = args
		return rs.WithScreen(rs.Screen().Pop().Pop()).Invoke(next)
	}
}
