package app

import (
	agentcfg "ofam.dev/matomeru/internal/config"
)

// AgentCatalogs returns the standard agent profiles and prompt segments: the
// built-ins overlaid by agent_profiles.json and prompt_segments.json in the
// config directory. The files are read on each call so an edit applies to
// the next dispatch; a file that fails to parse keeps its built-ins and adds
// a warning.
func (a *App) AgentCatalogs() agentcfg.AgentCatalogs {
	cats, err := agentcfg.LoadAgentCatalogs(a.opts.ConfigDir)
	if err != nil {
		a.warn("agent catalogs: %v", err)
	}
	return cats
}

// ComposeDispatch resolves a prompt segment plus tag tweaks over rawPrompt to
// the profile, instructions and final prompt an agent should be spawned with.
// A caller with its own defaults can supply an explicit catalog selection.
func (a *App) ComposeDispatch(segmentID string, tagIDs []string, rawPrompt string, selection ...agentcfg.PromptSelection) (agentcfg.ComposedDispatch, error) {
	cats := a.AgentCatalogs()
	if len(selection) > 0 {
		return cats.ComposeSelected(segmentID, tagIDs, rawPrompt, selection[0])
	}
	return cats.Compose(segmentID, tagIDs, rawPrompt)
}
