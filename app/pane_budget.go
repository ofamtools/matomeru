package app

import (
	"encoding/json"
	"strings"

	"ofam.dev/matomeru/daemon"
	"ofam.dev/matomeru/data"
	settingsdefaults "ofam.dev/matomeru/defaults/settings"
	"ofam.dev/matomeru/harness"
	agentcfg "ofam.dev/matomeru/internal/config"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/config"
	"ofam.dev/ochazuke/expr"
)

const (
	// Read from settings.json only (lists have no row in the settings form).
	setAgentBudgets       = agentcfg.SetAgentBudgets       // []data.BudgetRule
	setAgentContextLimits = agentcfg.SetAgentContextLimits // []data.ContextLimitRule
	setPaneStyleRules     = "ui.paneStyleRules"            // []paneStyleRule
)

// defaultThemeTokens are Matomeru's own theme tokens (internal/config's
// theme_tokens.json), laid over the chosen preset.
var defaultThemeTokens = agentcfg.DefaultThemeTokens

// paneStyleRule maps a pane's facts to theme tokens: the first rule whose
// When holds names the token of the pane's nav rows and of its border.
type paneStyleRule struct {
	When        string `json:"when"`
	RowToken    string `json:"rowToken,omitempty"`
	BorderToken string `json:"borderToken,omitempty"`
	cond        expr.Expr
}

// paneAlertConfig is the budget and style rules read from one Settings value.
type paneAlertConfig struct {
	from   *config.Settings
	budget data.BudgetConfig
	rules  []paneStyleRule
	alert  bool // ui.contextBudgetAlert
}

// paneAlerts returns the pane alert config of the settings in use, parsed
// once per Settings value.
func (a *App) paneAlerts() *paneAlertConfig {
	c := &a.cfg.paneAlert
	if s := a.cfg.Settings; c.from != s || s == nil {
		*c = paneAlertConfig{from: s, alert: true}
		raw := func(key string) any {
			if s == nil {
				return settingsdefaults.MustLoad().Default(key)
			}
			v, _ := s.Raw(key)
			return v
		}
		c.budget = agentcfg.BudgetConfigFrom(s)
		if s != nil {
			c.alert = s.Bool(SetContextBudgetAlert, true)
		}
		if b, err := json.Marshal(raw(setPaneStyleRules)); err == nil {
			_ = json.Unmarshal(b, &c.rules)
		}
		kept := c.rules[:0]
		for _, r := range c.rules {
			cond, err := expr.Parse(r.When)
			if err != nil {
				a.warn("%s: rule %q: %v", setPaneStyleRules, r.When, err)
				continue
			}
			r.cond = cond
			kept = append(kept, r)
		}
		c.rules = kept
	}
	return c
}

// paneUsage is the pane's usage as the daemon reports it, named with the
// harness it was launched with; the model falls back to the one that
// harness's command names.
func (a *App) paneUsage(pt *daemon.PaneTelemetry, harnessID string) data.UsageSnapshot {
	var snap data.UsageSnapshot
	if pt != nil {
		if pt.Usage != nil {
			snap = *pt.Usage
		}
		if snap.Harness == "" {
			snap.Harness = pt.Harness
		}
	}
	snap.HarnessID = strings.TrimSpace(harnessID)
	if snap.Model == "" && snap.HarnessID != "" {
		if entry, ok := a.lookupHarness(snap.HarnessID); ok {
			snap.Model = harness.ModelFromCommand(entry.Command)
		}
	}
	return snap
}

// paneAlertFacts are the truthful budget and lifecycle facts of a pane, for
// its container and every nav row of it, plus the theme tokens the style
// rules give those facts (views.FactRowToken, views.FactBorderToken). With
// ui.contextBudgetAlert off the facts stay and the budget styling goes.
func (a *App) paneAlertFacts(pane data.Record) map[string]any {
	cfg := a.paneAlerts()
	var pt *daemon.PaneTelemetry
	if a.rt != nil {
		pt = a.paneTelemetry(pane.ID)
	}
	snap := data.ResolveUsage(a.paneUsage(pt, pane.Text("harness")), cfg.budget)
	if a.rt != nil {
		if a.rt.live.paneHarness == nil {
			a.rt.live.paneHarness = map[string]string{}
		}
		a.rt.live.paneHarness[pane.ID] = snap.HarnessID
	}
	state, reason := data.EvaluatePaneBudget(snap, cfg.budget)
	facts := map[string]any{
		"budgetState":    state,
		"overBudget":     state == data.BudgetOver,
		"warnBudget":     state == data.BudgetWarn,
		"budgetReason":   reason,
		"model":          snap.Model,
		"promptCount":    snap.PromptCount,
		"turnCount":      snap.TurnCount,
		"contextPctUsed": snap.ContextPctUsed,
		"contextPctLeft": snap.ContextPctLeft,
		"deprecated":     data.IsPaneDeprecated(pane),
	}
	env := facts
	if !cfg.alert {
		env = map[string]any{"deprecated": facts["deprecated"], "budgetState": data.BudgetOK, "overBudget": false, "warnBudget": false}
	}
	for _, r := range cfg.rules {
		if r.cond.Eval(env) {
			if r.RowToken != "" {
				facts[views.FactRowToken] = r.RowToken
			}
			if r.BorderToken != "" {
				facts[views.FactBorderToken] = r.BorderToken
			}
			break
		}
	}
	return facts
}

// paneBudgetState is the budget state of a pane from its telemetry alone,
// for the telemetry fingerprint: a redraw is due when it changes.
func (a *App) paneBudgetState(paneID string, pt *daemon.PaneTelemetry) string {
	if pt == nil || pt.Usage == nil {
		return ""
	}
	state, _ := data.EvaluatePaneBudget(a.paneUsage(pt, a.rt.live.paneHarness[paneID]), a.paneAlerts().budget)
	return state
}
