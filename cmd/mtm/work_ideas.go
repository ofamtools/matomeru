package main

import (
	"encoding/json"
	"fmt"

	"ofam.dev/matomeru/mcpui"
	"ofam.dev/oden"
)

func mtmWorkIdeasCommand(g globalOpts) oden.Command {
	leaf := func(name, tool, summary string) oden.Command {
		return oden.Command{Name: name, Summary: summary, Usage: "<task-id> [task-id...]", Handle: func(c *oden.Ctx) error {
			parsed, err := c.Parse(nil)
			if err != nil {
				return err
			}
			ids := parsed.Positional()
			if len(ids) == 0 {
				return fmt.Errorf("%s requires at least one task ID", tool)
			}
			store, err := openStoreWithSeed(g)
			if err != nil {
				return err
			}
			defer store.Close()
			raw, err := json.Marshal(mcpui.WorkIdeaArgs{IDs: ids})
			if err != nil {
				return err
			}
			result, err := mcpui.NewWorkIdeaTools(store).Call(c.Context, cliActor, tool, raw)
			if err != nil {
				return err
			}
			return emit(c.Stdout, parsed, result, oden.View{})
		}}
	}
	return oden.Command{Name: "work", Summary: "manage work ideas and owner review", Children: []oden.Command{
		{Name: "idea", Summary: "mark and promote task ideas", Children: []oden.Command{
			leaf("mark", mcpui.ToolWorkIdeaMark, "toggle tasks between idea and raw"),
			leaf("promote", mcpui.ToolWorkIdeaPromote, "create fresh raw tasks from retained ideas"),
		}},
		leaf("mark_reviewed", mcpui.ToolWorkMarkReviewed, "record that the owner reviewed the tasks"),
	}}
}
