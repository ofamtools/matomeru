package app

import (
	"context"
	"strings"

	"ofam.dev/matomeru/data"
)

// actionSourceName is the record source the action noun file names.
const actionSourceName = "action"

// registerActionSource registers the action log as the action noun's record
// source: one record per retained entry, listed again whenever an entry is
// recorded, amended or the log is cleared.
func (a *App) registerActionSource() {
	a.RegisterRecordSource(actionSourceName, RecordSourceFuncs{
		List: func(_ context.Context, kind string) ([]data.Record, error) {
			if a.actionLog == nil {
				return nil, nil
			}
			entries := a.actionLog.List(0)
			out := make([]data.Record, 0, len(entries))
			for _, e := range entries {
				out = append(out, actionRecord(kind, e))
			}
			return out, nil
		},
		Rev: func(string) int64 {
			if a.actionLog == nil {
				return 0
			}
			return a.actionLog.Revision()
		},
	})
}

// actionRecord turns a log entry into a record whose fields the action noun
// file declares; the context's values are fields of their own.
func actionRecord(kind string, e data.ActionLogEntry) data.Record {
	fields := map[string]any{
		"command": e.Command, "source": e.Source, "outcome": e.Outcome, "detail": e.Detail,
		"space": e.Space, "target": e.Target, "mode": e.Mode, "modal": e.Modal,
		"count": e.Count, "actor": e.Actor, "changeCount": len(e.ChangeSets),
	}
	if len(e.Args) > 0 {
		fields["args"] = e.Args
	}
	if len(e.Targets) > 0 {
		fields["targets"] = anyList(e.Targets)
	}
	if len(e.ChangeSets) > 0 {
		sets := make([]any, len(e.ChangeSets))
		for i, n := range e.ChangeSets {
			sets[i] = n
		}
		fields["changeSets"] = sets
	}
	if c := e.Context; c != nil {
		fields["spaceLabel"], fields["region"], fields["showRef"], fields["projectKey"] = c.SpaceLabel, c.Region, c.ShowRef, c.ProjectKey
		fields["contextChain"], fields["subjects"] = anyList(c.ContextChain), anyList(c.Subjects)
	}
	for k, v := range fields {
		if s, ok := v.(string); ok && strings.TrimSpace(s) == "" {
			delete(fields, k)
		}
	}
	return data.Record{Kind: kind, ID: e.ID, Fields: fields, CreatedAt: e.At, UpdatedAt: e.At}
}

func anyList(values []string) []any {
	out := make([]any, len(values))
	for i, v := range values {
		out[i] = v
	}
	return out
}
