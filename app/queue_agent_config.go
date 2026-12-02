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
	return a.composeQueuePrompt(in.QueueID, data.BuildQueueDispatchPrompt(in))
}

// composeQueuePrompt runs a queue batch handoff through the shared queue
// composer: the queue record's segment, profile and override, else the
// queue.dispatchSegment setting (the orchestrator segment by default).
func (a *App) composeQueuePrompt(queueID, body string) string {
	var segment string
	var selection agentcfg.PromptSelection
	if queueID != "" {
		rec, err := a.Store.Get(core.Ref{Kind: data.KindQueue, ID: queueID})
		if err != nil {
			a.warn("queue agent configuration: %v", err)
		} else {
			segment = strings.TrimSpace(rec.Text(data.FieldQueuePromptSegment))
			selection = agentcfg.PromptSelection{
				ProfileID: strings.TrimSpace(rec.Text(data.FieldQueueAgentProfile)),
				Override:  strings.TrimSpace(rec.Text(data.FieldQueuePromptOverride)),
			}
		}
	}
	settingSegment := agentcfg.DefaultQueueDispatchSegment
	if a.cfg != nil && a.cfg.Settings != nil {
		settingSegment = agentcfg.QueueDispatchSegment(a.cfg.Settings.String)
	}
	dispatch := a.AgentCatalogs().QueueDispatchPrompt(settingSegment, segment, selection, body)
	for _, warning := range dispatch.Warnings {
		a.warn("queue agent configuration: %s", warning)
	}
	return dispatch.Prompt
}
