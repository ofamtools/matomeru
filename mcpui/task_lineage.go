package mcpui

import (
	"encoding/json"
	"fmt"

	"ofam.dev/matomeru/data"
	agentcfg "ofam.dev/matomeru/internal/config"
	"ofam.dev/ochazuke/core"
)

// Task lineage MCP tool names.
const (
	ToolTaskRewrite = "task." + data.TaskTypeRewrite
	ToolTaskSplit   = "task." + data.TaskTypeSplit
	ToolTaskJoin    = "task." + data.TaskTypeJoin
)

type taskRewriteArgs struct {
	Pane     string `json:"pane,omitempty"`
	SourceID string `json:"sourceID"`
	Title    string `json:"title"`
	Body     string `json:"body,omitempty"`
	By       string `json:"by,omitempty"`
}

type taskSplitArgs struct {
	Pane     string               `json:"pane,omitempty"`
	SourceID string               `json:"sourceID"`
	Parts    []data.TaskSplitPart `json:"parts"`
	By       string               `json:"by,omitempty"`
}

type taskJoinArgs struct {
	Pane      string   `json:"pane,omitempty"`
	SourceIDs []string `json:"sourceIDs"`
	Title     string   `json:"title"`
	Body      string   `json:"body,omitempty"`
	By        string   `json:"by,omitempty"`
}

type taskLineageResult struct {
	Task  *data.Record  `json:"task,omitempty"`
	Tasks []data.Record `json:"tasks,omitempty"`
}

func taskLineageToolSpecs(by props) []ToolSpec {
	title := text("title of the new task")
	body := text("Markdown body of the new task")
	pane := text("pane that authored this write, related to the new tasks (default $MTM_PANE_ID)")
	return []ToolSpec{
		{
			Name:        ToolTaskRewrite,
			Description: "Create a rewrite of a task and link it to its source (archived when raw and refiner.foldOriginals is on; the link stays), placed where the source was. Returns {task}.",
			InputSchema: object([]string{"sourceID", "title"}, props{
				"sourceID": text("source task ID"), "title": title, "body": body, "by": by, "pane": pane,
			}),
		},
		{
			Name:        ToolTaskSplit,
			Description: "Create tasks from a list of parts and link each to its source (archived when raw and refiner.foldOriginals is on; the link stays), placed where the source was. Returns {tasks}.",
			InputSchema: object([]string{"sourceID", "parts"}, props{
				"sourceID": text("source task ID"), "by": by, "pane": pane,
				"parts": props{"type": "array", "minItems": 1, "items": object([]string{"title"}, props{"title": title, "body": body})},
			}),
		},
		{
			Name:        ToolTaskJoin,
			Description: "Create a joined task and link it to all sources (archived when raw and refiner.foldOriginals is on; the links stay), placed per lineage.joinPlacement. Returns {task}.",
			InputSchema: object([]string{"sourceIDs", "title"}, props{
				"sourceIDs": props{"type": "array", "minItems": 2, "items": text("source task ID")},
				"title":     title, "body": body, "by": by, "pane": pane,
			}),
		},
	}
}

func (t *TaskTools) callTaskLineage(actor core.Actor, name string, raw json.RawMessage) (taskLineageResult, error) {
	var result taskLineageResult
	settings, err := agentcfg.LoadLineageSettings(t.ConfigDir)
	if err != nil {
		return result, fmt.Errorf("lineage settings: %w", err)
	}
	refiner, err := agentcfg.LoadRefinerSettings(t.ConfigDir)
	if err != nil {
		return result, fmt.Errorf("refiner settings: %w", err)
	}
	switch name {
	case ToolTaskRewrite:
		var args taskRewriteArgs
		if err = decodeArgs(raw, &args); err == nil {
			result.Task, err = t.store.RewriteTask(args.SourceID, args.Title, args.Body, agentActor(actor, args.By), settings.Options(refiner.FoldOriginals, args.Pane))
		}
	case ToolTaskSplit:
		var args taskSplitArgs
		if err = decodeArgs(raw, &args); err == nil {
			result.Tasks, err = t.store.SplitTask(args.SourceID, args.Parts, agentActor(actor, args.By), settings.Options(refiner.FoldOriginals, args.Pane))
		}
	case ToolTaskJoin:
		var args taskJoinArgs
		if err = decodeArgs(raw, &args); err == nil {
			result.Task, err = t.store.JoinTasks(args.SourceIDs, args.Title, args.Body, agentActor(actor, args.By), settings.Options(refiner.FoldOriginals, args.Pane))
		}
	}
	return result, err
}
