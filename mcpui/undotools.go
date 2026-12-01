package mcpui

import (
	"encoding/json"
	"errors"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// Undo tool names: take back one change set (or back to it) and redo it.
const (
	ToolUndo = "data.undo"
	ToolRedo = "data.redo"
)

// UndoArgs are the arguments of data.undo.
type UndoArgs struct {
	ChangeSet int64  `json:"changeSet"`
	To        bool   `json:"to,omitempty"`
	OnLater   string `json:"onLater,omitempty"`
	By        string `json:"by,omitempty"`
}

// RedoArgs are the arguments of data.redo.
type RedoArgs struct {
	ChangeSet int64  `json:"changeSet"`
	OnLater   string `json:"onLater,omitempty"`
	By        string `json:"by,omitempty"`
}

// UndoToolResult is what data.undo and data.redo return: one result per
// change set written (several for to), each with what it kept.
type UndoToolResult struct {
	Results []data.UndoResult `json:"results"`
}

func undoToolSpecs(by props) []ToolSpec {
	onLater := oneOf("what to do with a field a later change set also wrote; default keep (keep the later value and report it)", data.UndoOnLaterValues())
	return []ToolSpec{
		{
			Name:        ToolUndo,
			Description: "Undo one change set alone; later change sets stay. With to, undo it and every later change set of the same actor, newest first. Fields a later change wrote again are kept and reported (onLater keep). Returns {results: [{changeSet, kept}]}.",
			InputSchema: object([]string{"changeSet"}, props{
				"changeSet": count("change set number (data.history lists them)"),
				"to":        flag("undo back to this change set"),
				"onLater":   onLater,
				"by":        by,
			}),
		},
		{
			Name:        ToolRedo,
			Description: "Redo what an undo took back: changeSet is the undo's number or the number of the change set it undid. Returns {results: [{changeSet, kept}]}.",
			InputSchema: object([]string{"changeSet"}, props{
				"changeSet": count("undo change set number, or the change set it undid"),
				"onLater":   onLater,
				"by":        by,
			}),
		},
	}
}

func (d *DataTools) callUndoTool(actor core.Actor, toolName string, raw json.RawMessage) (*UndoToolResult, error) {
	var args UndoArgs
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if args.ChangeSet <= 0 {
		return nil, errors.New("changeSet is required")
	}
	who := agentActor(actor, args.By)
	var out []data.UndoResult
	var err error
	switch {
	case toolName == ToolRedo:
		var res data.UndoResult
		res, err = d.store.RedoChangeSetWith(args.ChangeSet, who, args.OnLater)
		out = []data.UndoResult{res}
	case args.To:
		out, err = d.store.UndoTo(args.ChangeSet, who, args.OnLater)
	default:
		var res data.UndoResult
		res, err = d.store.UndoChangeSetWith(args.ChangeSet, who, args.OnLater)
		out = []data.UndoResult{res}
	}
	if err != nil {
		return nil, err
	}
	return &UndoToolResult{Results: out}, nil
}
