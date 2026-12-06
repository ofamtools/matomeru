package serving

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"ofam.dev/matomeru/subsystems/values"
)

type tool struct {
	Name        string     `json:"name"`
	Description string     `json:"description"`
	InputSchema values.Map `json:"inputSchema"`
}

const contextArg = "contextRef"

func (e *engine) listTools() []tool {
	verbs := e.catalog.Open().AllVerbs()
	slices.SortFunc(verbs, func(a, b values.VerbSpec) int { return cmp.Compare(a.ID, b.ID) })
	out := make([]tool, 0, len(verbs))
	for _, spec := range verbs {
		out = append(out, tool{Name: spec.ID, Description: spec.Description, InputSchema: inputSchema(spec)})
	}
	return out
}

func inputSchema(spec values.VerbSpec) values.Map {
	props := values.Map{}
	var required []string
	for _, param := range spec.Params {
		props[param.Name] = paramSchema(param)
		if param.Required {
			required = append(required, param.Name)
		}
	}
	if _, declared := props[contextArg]; !declared {
		props[contextArg] = refSchema("Optional record or registered instance to use as the focused subject")
	}
	schema := values.Map{"type": "object", "properties": props}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

func paramSchema(param values.ParamSpec) values.Map {
	schema := values.Map{"description": param.Description}
	switch param.Type {
	case "int":
		schema["type"] = "integer"
	case "float":
		schema["type"] = "number"
	case "bool":
		schema["type"] = "boolean"
	case "list":
		schema["type"] = "array"
	case "object":
		schema["type"] = "object"
	case "ref":
		schema = refSchema(param.Description)
	case "string", "duration", "path", "date", "time", "datetime", "enum":
		schema["type"] = "string"
	}
	if len(param.Enum) > 0 {
		schema["enum"] = param.Enum
	}
	return schema
}

func refSchema(description string) values.Map {
	return values.Map{"description": description, "anyOf": []values.Map{
		{"type": "string"},
		{"type": "object", "required": []string{"kind", "id"}, "properties": values.Map{
			"kind": values.Map{"type": "string"}, "id": values.Map{"type": "string"},
		}},
	}}
}

type callParams struct {
	Name      string      `json:"name"`
	Arguments values.Args `json:"arguments"`
	Context   any         `json:"context,omitempty"`
}

type toolContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type toolResult struct {
	Content    []toolContent `json:"content"`
	Structured values.Map    `json:"structuredContent,omitempty"`
	IsError    bool          `json:"isError,omitempty"`
}

func (e *engine) callTool(request callParams) (toolResult, *rpcError) {
	spec, ok := e.catalog.Open().Verb(request.Name)
	if !ok {
		return toolResult{}, &rpcError{Code: -32602, Message: fmt.Sprintf("Unknown tool %q", request.Name)}
	}
	args := maps.Clone(request.Arguments)
	subject, supplied := takeContext(spec, request, args)
	screen, err := e.subjectScreen(subject, supplied)
	if err != nil {
		return toolFailure(err), nil
	}
	cmd := values.Command{Verb: request.Name, Args: args}
	eval := e.actions.Evaluate(values.CommandEvent{Command: cmd}, screen)
	run := e.actions.Execute(eval)
	if err := run.State().Err(); err != nil {
		return toolFailure(err), nil
	}
	return toolOutput(run), nil
}

func toolFailure(err error) toolResult {
	return toolResult{IsError: true, Content: []toolContent{{Type: "text", Text: err.Error()}}}
}

func toolOutput(run values.ActionRun) toolResult {
	fields := make(values.Map)
	for key, value := range run.State().Values() {
		fields[key] = projectValue(value)
	}
	out := values.Map{
		"completed": run.Completed(), "values": fields, "steps": run.Steps(),
		"effects": run.Effects(), "screen": projectScreen(run.Screen()),
	}
	if prev, ok := fields["$prev"]; ok {
		out["result"] = prev
	}
	encoded, err := json.Marshal(out)
	if err != nil {
		return toolFailure(err)
	}
	return toolResult{Content: []toolContent{{Type: "text", Text: string(encoded)}}, Structured: out}
}

// takeContext uses transport-level context when supplied. Otherwise it
// accepts argument shorthands that do not overlap the verb's parameters.
func takeContext(spec values.VerbSpec, request callParams, args values.Args) (any, bool) {
	if request.Context != nil {
		return request.Context, true
	}
	for _, alias := range []string{contextArg, "subject", "ref"} {
		target, supplied := args[alias]
		declared := slices.ContainsFunc(spec.Params, func(p values.ParamSpec) bool { return p.Name == alias })
		if supplied && !declared {
			delete(args, alias)
			return target, true
		}
	}
	return nil, false
}

func (e *engine) subjectScreen(subject any, supplied bool) (values.Screen, error) {
	if !supplied {
		return values.Screen{}, nil
	}
	ref, valid := (values.Args{contextArg: subject}).Ref(contextArg)
	if !valid {
		return values.Screen{}, fmt.Errorf("subject must be a record or instance reference")
	}
	if inst, ok := e.registry.Get(ref); ok {
		if _, stored := inst.(values.Record); !stored {
			return mountInstance(inst)
		}
	}
	record, err := e.records.Load(ref)
	if err != nil {
		return values.Screen{}, err
	}
	return mountInstance(record)
}

func mountInstance(inst values.Instance) (values.Screen, error) {
	switch value := inst.(type) {
	case values.Screen:
		return value, nil
	case values.Page:
		return values.NewScreen(value, "", values.Size{}), nil
	case values.Region:
		return mountSubject(values.Record{}, value), nil
	case values.TextInput:
		region := values.NewRegion(values.RegionSpec{ID: value.ID(), Kind: values.RegionForm, Input: &value})
		return mountSubject(values.Record{}, region), nil
	case values.Record:
		return mountSubject(value), nil
	default:
		return values.Screen{}, fmt.Errorf("cannot mount context for %s", inst.Ref())
	}
}

func mountSubject(record values.Record, regions ...values.Region) values.Screen {
	page := values.NewPage(values.PageSpec{ID: "subject", Record: record, Regions: regions})
	return values.NewScreen(page, "", values.Size{})
}
