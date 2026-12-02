package daemon

import (
	"encoding/json"

	"ofam.dev/matomeru/harness"
	agentcfg "ofam.dev/matomeru/internal/config"
)

// InvocationStep is an Antigravity PreInvocation response step. The hook wire
// client forwards it without taking on catalog/config dependencies.
type InvocationStep struct {
	EphemeralMessage string `json:"ephemeralMessage"`
}

func (s *Server) invocationNudge(ev HookEvent) []InvocationStep {
	if ev.Harness != "antigravity" || ev.Kind != HookKindState || ev.State != StateRunning {
		return nil
	}
	// Translate normalizes PreInvocation, including its CLI override and the
	// conversationId-only form, before sanitizing the payload.
	if event, _ := ev.Payload["hookEventName"].(string); event != "PreInvocation" {
		return nil
	}
	var step int
	raw, err := json.Marshal(ev.Payload["initialNumSteps"])
	if err != nil || json.Unmarshal(raw, &step) != nil || step < 1 {
		return nil
	}
	cat, err := agentcfg.LoadAgentProfiles(agentcfg.AgentProfilesPath(DefaultConfigDir()))
	if err != nil {
		return nil // invalid configuration never interrupts an agent
	}
	profileID, _ := ev.Payload["profileId"].(string)
	message := cat.InvocationNudge(profileID, ev.Harness, step)
	if alias := harness.AliasID(ev.Harness); message == "" && alias != "" {
		// A profile names the harness by either of its ids (agy, antigravity).
		message = cat.InvocationNudge(profileID, alias, step)
	}
	if message == "" {
		return nil
	}
	return []InvocationStep{{EphemeralMessage: message}}
}
