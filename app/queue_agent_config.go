package app

import (
	"cmp"
	"strings"

	"ofam.dev/matomeru/data"
	agentcfg "ofam.dev/matomeru/internal/config"
	"ofam.dev/ochazuke/core"
)

func queueAgentDefaults(preset string, profile agentcfg.AgentProfile, legacyHarness string) (harness, model string) {
	if picked := strings.TrimSpace(preset); picked != "" {
		return picked, ""
	}
	if !profile.Disabled {
		return cmp.Or(strings.TrimSpace(profile.Harness), strings.TrimSpace(legacyHarness)), strings.TrimSpace(profile.Model)
	}
	return strings.TrimSpace(legacyHarness), ""
}

func (a *App) queueAgentProfile(queue *data.Record) agentcfg.AgentProfile {
	id := strings.TrimSpace(queue.Text(data.FieldQueueAgentProfile))
	if id == "" {
		return agentcfg.AgentProfile{}
	}
	profile, _ := a.AgentCatalogs().Profiles.Get(id)
	return profile
}

func (a *App) buildQueueDispatchPrompt(in data.QueueDispatchPromptInput) string {
	body := data.BuildQueueDispatchPrompt(in)
	if in.QueueID == "" {
		return body
	}
	rec, err := a.Store.Get(core.Ref{Kind: data.KindQueue, ID: in.QueueID})
	if err != nil {
		a.warn("queue agent configuration: %v", err)
		return body
	}
	segment := strings.TrimSpace(rec.Text(data.FieldQueuePromptSegment))
	selection := agentcfg.PromptSelection{
		ProfileID: strings.TrimSpace(rec.Text(data.FieldQueueAgentProfile)),
		Override:  strings.TrimSpace(rec.Text(data.FieldQueuePromptOverride)),
	}
	if cmp.Or(segment, selection.ProfileID, selection.Override) == "" {
		return body
	}
	dispatch, _ := a.ComposeDispatch(segment, nil, body, selection)
	for _, warning := range dispatch.Warnings {
		a.warn("queue agent configuration: %s", warning)
	}
	return dispatch.Prompt
}
