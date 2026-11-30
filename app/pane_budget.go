package app

import (
	_ "embed"
	"encoding/json"
	"strings"

	"ofam.dev/matomeru/daemon"
	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/harness"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/config"
	"ofam.dev/ochazuke/expr"
)

const (
	// Read from settings.json only (lists have no row in the settings form).
	setAgentBudgets       = "agent.budgets"       // []data.BudgetRule
	setAgentContextLimits = "agent.contextLimits" // []data.ContextLimitRule
	setPaneStyleRules     = "ui.paneStyleRules"   // []paneStyleRule

	// paneStateField is the pane field D7e writes; paneStateDeprecated marks
	// a pane kept for reading that takes no new work.
	paneStateField      = "paneState"
	paneStateDeprecated = "deprecated"
)

//go:embed theme_tokens.json
var defaultThemeTokens []byte

//go:embed pane_style_rules.json
var defaultPaneStyleRules []byte

// paneStyleRule maps a pane's facts to theme tokens: the first rule whose
// When holds names the token of the pane's nav rows and of its border.
type paneStyleRule struct {
	When        string `json:"when"`
	RowToken    string `json:"rowToken,omitempty"`
	BorderToken string `json:"borderToken,omitempty"`
	cond        expr.Expr
}

// paneAlertDefaultSettings are the defaults of the list settings above,
// decoded afresh so no caller shares another's lists.
func paneAlertDefaultSettings() map[string]any {
	budgets, limits := data.DefaultBudgetSettings()
	var rules []any
	if err := json.Unmarshal(config.StripJSONC(defaultPaneStyleRules), &rules); err != nil {
		panic("app: pane_style_rules.json: " + err.Error())
	}
	return map[string]any{setAgentBudgets: budgets, setAgentContextLimits: limits, setPaneStyleRules: rules}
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
				return paneAlertDefaultSettings()[key]
			}
			v, _ := s.Raw(key)
			return v
		}
		c.budget = data.ParseBudgetConfig(raw(setAgentBudgets), raw(setAgentContextLimits))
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
		"deprecated":     pane.Text(paneStateField) == paneStateDeprecated,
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
