package app

import (
	"strings"

	agentcfg "ofam.dev/matomeru/internal/config"
)

// SetAgentsPromptContext names the context marks every agent-starting prompt
// carries (official, pinned, starred joined with "+", or none).
const SetAgentsPromptContext = agentcfg.PromptContextKey

// promptContextSet is the agents.promptContext setting. The auto-inject
// switch is not applied here: it only sets the default of each dispatch's
// include flag, which callers pass to withAgentPromptContext.
func (a *App) promptContextSet() string {
	if a == nil || a.cfg == nil || a.cfg.Settings == nil {
		return agentcfg.DefaultPromptContext
	}
	return agentcfg.PromptContextSet(a.cfg.Settings.String, nil)
}

// withAgentPromptContext runs prompt through the shared prompt-context
// composer (data.Store.WithPromptContext) for projectID (any task: its root
// project is used; none gives the workspace context) when include is set.
func (a *App) withAgentPromptContext(prompt, projectID string, include bool) string {
	if !include || a == nil || a.Store == nil {
		return prompt
	}
	out, err := a.Store.WithPromptContext(prompt, projectID, a.promptContextSet())
	if err != nil {
		a.fail("prompt context", err)
		return prompt
	}
	return out
}

// dispatchRequestProjectID is the project a dispatch request works in.
func dispatchRequestProjectID(req dispatchTargetRequest) string {
	if id := strings.TrimSpace(req.ProjectID); id != "" {
		return id
	}
	return strings.TrimSpace(req.TaskID)
}
