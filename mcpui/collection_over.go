package mcpui

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// The over argument every data tool that names one record by kind and id
// takes (data.get, data.update, data.related, data.history, data.retype,
// ...): a list ("list:ID" or {kind, id}) runs the tool once per member
// (data.Store.OverRefs; overDepth opens nested lists, default 1: direct
// members), several refs once per ref. The answer lists each member's
// result or error.
const (
	argOver      = "over"
	argOverDepth = "overDepth"
)

// OverMemberResult is one member's run of a tool called with over.
type OverMemberResult struct {
	Ref    string `json:"ref"`
	Result any    `json:"result,omitempty"`
	Error  string `json:"error,omitempty"`
}

// OverResult is what a tool called with over answers.
type OverResult struct {
	Over    any                `json:"over"`
	Tool    string             `json:"tool"`
	Done    int                `json:"done"`
	Failed  int                `json:"failed"`
	Results []OverMemberResult `json:"results"`
}

// overArgs reads the over argument from raw tool args; ok is false when
// there is none.
func overArgs(raw json.RawMessage) (map[string]any, any, bool) {
	if !strings.Contains(string(raw), `"`+argOver+`"`) {
		return nil, nil, false
	}
	var args map[string]any
	if err := json.Unmarshal(raw, &args); err != nil {
		return nil, nil, false
	}
	over, ok := args[argOver]
	return args, over, ok
}

// callOver runs toolName once per member of over, each with that member's
// kind and id, and gathers the answers.
func (d *DataTools) callOver(ctx context.Context, actor core.Actor, toolName string, args map[string]any, over any) (any, error) {
	depth := 1
	if v, ok := args[argOverDepth]; ok {
		if n, err := strconv.Atoi(strings.TrimSpace(data.Text(v))); err == nil {
			depth = n
		}
	}
	members, err := d.store.OverRefs(over, depth)
	if err != nil {
		return nil, err
	}
	delete(args, argOver)
	delete(args, argOverDepth)
	out := OverResult{Over: over, Tool: toolName, Results: []OverMemberResult{}}
	for _, ref := range members {
		args["kind"], args["id"] = ref.Kind, ref.ID
		raw, err := json.Marshal(args)
		if err != nil {
			return nil, err
		}
		res := OverMemberResult{Ref: data.RefText(ref)}
		if v, err := d.Call(ctx, actor, toolName, raw); err != nil {
			res.Error = err.Error()
			out.Failed++
		} else {
			res.Result = v
			out.Done++
		}
		out.Results = append(out.Results, res)
	}
	return out, nil
}
