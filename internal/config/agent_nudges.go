package config

import "strings"

// StepNudge is a soft reminder schedule. roles entries in
// agent_profiles.json replace the whole schedule; enabled:false opts out.
type StepNudge struct {
	Enabled bool   `json:"enabled"`
	Start   int    `json:"start"`
	Every   int    `json:"every"`
	Message string `json:"message"`
}

// DefaultRoleNudges returns the built-in role nudges from agent_defaults.json.
func DefaultRoleNudges() map[string]StepNudge {
	out := loadAgentDefaults().Roles
	if out == nil {
		out = map[string]StepNudge{}
	}
	return out
}

// InvocationNudge resolves an explicit profile, or the first enabled profile
// for the harness in catalog role order, and evaluates its role's schedule.
// An explicit unknown/disabled profile never falls back to a different role.
func (c AgentProfileCatalog) InvocationNudge(profileID, harness string, step int) string {
	var profile AgentProfile
	if profileID = strings.TrimSpace(profileID); profileID != "" {
		profile, _ = c.Get(profileID)
	} else {
		for _, p := range c.List(false) {
			if p.Harness == harness {
				profile = p
				break
			}
		}
	}
	if profile.ID == "" || profile.Disabled {
		return ""
	}
	n := c.RoleNudges[profile.Role]
	if !n.Enabled || n.Start < 1 || n.Every < 1 || step < n.Start || (step-n.Start)%n.Every != 0 {
		return ""
	}
	return n.Message
}
