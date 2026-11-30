package config

import (
	"os"
	"path/filepath"
	"strings"

	"ofam.dev/matomeru/data"
	oconfig "ofam.dev/ochazuke/config"
)

// Pane budget settings. They are lists read from settings.json (they have no
// row in the settings form); the app and the daemon read them through
// BudgetConfigFrom so one file decides every pane's budget state.
const (
	// SetAgentBudgets holds the budget rules ([]data.BudgetRule).
	SetAgentBudgets = "agent.budgets"
	// SetAgentContextLimits holds the context window per model
	// ([]data.ContextLimitRule).
	SetAgentContextLimits = "agent.contextLimits"
)

// BudgetSettingDefaults are the budget keys and their embedded defaults,
// decoded afresh so no caller shares another's lists.
func BudgetSettingDefaults() map[string]any {
	budgets, limits := data.DefaultBudgetSettings()
	return map[string]any{SetAgentBudgets: budgets, SetAgentContextLimits: limits}
}

// BudgetConfigFrom parses the budget rules of s; nil gives the defaults.
func BudgetConfigFrom(s *oconfig.Settings) data.BudgetConfig {
	defaults := BudgetSettingDefaults()
	raw := func(key string) any {
		if s == nil {
			return defaults[key]
		}
		if v, ok := s.Raw(key); ok {
			return v
		}
		return defaults[key]
	}
	return data.ParseBudgetConfig(raw(SetAgentBudgets), raw(SetAgentContextLimits))
}

// LoadBudgetConfig reads the budget rules from configDir's settings.json. A
// missing, empty or unreadable file gives the defaults.
func LoadBudgetConfig(configDir string) data.BudgetConfig {
	if strings.TrimSpace(configDir) == "" {
		return BudgetConfigFrom(nil)
	}
	raw, err := os.ReadFile(filepath.Join(configDir, settingsFileName))
	if err != nil {
		return BudgetConfigFrom(nil)
	}
	s, err := oconfig.LoadSettings(raw, BudgetSettingDefaults())
	if err != nil {
		return BudgetConfigFrom(nil)
	}
	return BudgetConfigFrom(s)
}
