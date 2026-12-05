package mcpui

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// turnProvenanceTools are the tools that make records: each record one of
// them makes for a pane with an active turn links to that turn.
var turnProvenanceTools = map[string]bool{
	ToolCreate:         true,
	ToolCreateNote:     true,
	ToolCreateDocument: true,
	ToolSuggestCommand: true,
	ToolAddContext:     true,
	ToolLogQA:          true,
	ToolCreatePage:     true,
	ToolAsk:            true,
	ToolLaneStart:      true,
}

// linkCreatedToTurn links the records a create tool returned in out to the
// active turn of the call's pane (its "pane" argument, else the bound or
// environment pane). Failures are ignored: provenance never fails a call.
func (b *Toolbox) linkCreatedToTurn(ctx context.Context, actor core.Actor, name string, raw json.RawMessage, out any) {
	if b.ActiveTurn == nil || !turnProvenanceTools[name] || b.Data == nil || b.Data.store == nil {
		return
	}
	paneID := turnPaneArg(raw)
	if paneID == "" {
		paneID = b.envFunc(ctx)(EnvPaneID)
	}
	if paneID == "" {
		return
	}
	turnID := b.ActiveTurn(paneID)
	if turnID == "" {
		return
	}
	for _, ref := range createdRefs(out) {
		_ = data.LinkToTurn(b.Data.store, ref, turnID, actor)
	}
}

// turnPaneArg is the pane a call's arguments name, as an id.
func turnPaneArg(raw json.RawMessage) string {
	if len(bytes.TrimSpace(raw)) == 0 {
		return ""
	}
	var args struct {
		Pane string `json:"pane"`
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		return ""
	}
	return strings.TrimPrefix(strings.TrimSpace(args.Pane), data.KindPane+":")
}

// createdRefs lists the records a create tool's result holds.
func createdRefs(out any) []core.Ref {
	var refs []core.Ref
	add := func(rec *data.Record) {
		if rec != nil && rec.ID != "" {
			refs = append(refs, rec.Ref())
		}
	}
	switch r := out.(type) {
	case *data.Record:
		add(r)
	case *CreateNoteResult:
		add(r.Note)
	case *CreateDocumentResult:
		add(r.Document)
	case *SuggestCommandResult:
		add(r.Command)
	case *AddContextResult:
		add(r.Context)
	case *LogQAResult:
		add(r.Question)
		add(r.Page)
	case *LaneResult:
		add(r.Lane)
	case *PageResult:
		if r.Ref.ID != "" {
			refs = append(refs, r.Ref)
		}
	}
	return refs
}
