package config

import (
	"os"
	"path/filepath"
	"strings"

	oconfig "ofam.dev/ochazuke/config"
)

// Rolling pane handoff settings. They live in settings.json beside every
// other setting; the daemon, the CLI and the app read them through
// LoadHandoffSettings so one file decides the behavior everywhere.
const (
	// SetAgentAutoHandoff turns the background handoff summarizer on or off.
	// An on-demand pane.handoff.refresh and pane.rotate still work when off.
	SetAgentAutoHandoff = "agent.autoHandoff"
	// SetAgentHandoffHarness names the harness whose headless command writes
	// the handoff: any harness id of harnesses.json.
	SetAgentHandoffHarness = "agent.handoffHarness"
	// SetAgentHandoffEveryTurns is how many finished agent turns pass between
	// automatic refreshes; zero or less turns the turn cadence off.
	SetAgentHandoffEveryTurns = "agent.handoffEveryTurns"
	// SetAgentHandoffOnBudgetWarn refreshes the handoff when a pane crosses
	// its context budget warning.
	SetAgentHandoffOnBudgetWarn = "agent.handoffOnBudgetWarn"

	DefaultAgentAutoHandoff         = true
	DefaultAgentHandoffHarness      = "claude-fable"
	DefaultAgentHandoffEveryTurns   = 10
	DefaultAgentHandoffOnBudgetWarn = true

	settingsFileName = "settings.json"
)

// HandoffSettings are the resolved rolling handoff settings.
type HandoffSettings struct {
	Auto         bool
	Harness      string
	EveryTurns   int
	OnBudgetWarn bool
}

// DefaultHandoffSettings returns the settings of an empty settings.json.
func DefaultHandoffSettings() HandoffSettings {
	return HandoffSettings{
		Auto:         DefaultAgentAutoHandoff,
		Harness:      DefaultAgentHandoffHarness,
		EveryTurns:   DefaultAgentHandoffEveryTurns,
		OnBudgetWarn: DefaultAgentHandoffOnBudgetWarn,
	}
}

// HandoffSettingDefaults are the handoff keys and defaults, for the app's
// declared settings.
func HandoffSettingDefaults() map[string]any {
	return map[string]any{
		SetAgentAutoHandoff:         DefaultAgentAutoHandoff,
		SetAgentHandoffHarness:      DefaultAgentHandoffHarness,
		SetAgentHandoffEveryTurns:   DefaultAgentHandoffEveryTurns,
		SetAgentHandoffOnBudgetWarn: DefaultAgentHandoffOnBudgetWarn,
	}
}

// LoadHandoffSettings reads the handoff settings from configDir's
// settings.json. A missing, empty or unreadable file gives the defaults.
func LoadHandoffSettings(configDir string) HandoffSettings {
	out := DefaultHandoffSettings()
	if strings.TrimSpace(configDir) == "" {
		return out
	}
	raw, err := os.ReadFile(filepath.Join(configDir, settingsFileName))
	if err != nil {
		return out
	}
	s, err := oconfig.LoadSettings(raw, HandoffSettingDefaults())
	if err != nil {
		return out
	}
	out.Auto = s.Bool(SetAgentAutoHandoff, out.Auto)
	if h := strings.TrimSpace(s.String(SetAgentHandoffHarness, out.Harness)); h != "" {
		out.Harness = h
	}
	out.EveryTurns = s.Int(SetAgentHandoffEveryTurns, out.EveryTurns)
	out.OnBudgetWarn = s.Bool(SetAgentHandoffOnBudgetWarn, out.OnBudgetWarn)
	return out
}
