package data

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"path"
	"strings"
)

// Budget states of a pane, from EvaluatePaneBudget.
const (
	BudgetOK   = "ok"
	BudgetWarn = "warn"
	BudgetOver = "over"
	// budgetMatchDefault is the match of the rule every pane falls back to.
	budgetMatchDefault = "default"
)

// UsageSnapshot is the model and context usage of one agent pane: what its
// harness hooks report, completed from its session transcript. A zero field
// is unknown. Harness (the hook adapter's canonical name, "claude") and
// HarnessID (the harnesses.json entry the pane was launched with,
// "claude-fable") are there so budget rules can match them.
type UsageSnapshot struct {
	Model          string  `json:"model,omitempty"`
	Harness        string  `json:"harness,omitempty"`
	HarnessID      string  `json:"harnessId,omitempty"`
	PromptCount    int     `json:"promptCount,omitempty"`    // user prompts
	TurnCount      int     `json:"turnCount,omitempty"`      // agent turns/steps
	ContextTokens  int64   `json:"contextTokens,omitempty"`  // tokens in the context window
	ContextLimit   int64   `json:"contextLimit,omitempty"`   // size of the context window
	ContextPctUsed float64 `json:"contextPctUsed,omitempty"` // 0..100
	ContextPctLeft float64 `json:"contextPctLeft,omitempty"` // 0..100
}

// HasContext reports whether the share of the context window in use is known.
func (u UsageSnapshot) HasContext() bool {
	return u.ContextPctUsed > 0 || u.ContextPctLeft > 0 || (u.ContextTokens > 0 && u.ContextLimit > 0)
}

// Merge lays over's known fields on u.
func (u UsageSnapshot) Merge(over UsageSnapshot) UsageSnapshot {
	if over.Model != "" {
		u.Model = over.Model
	}
	if over.Harness != "" {
		u.Harness = over.Harness
	}
	if over.HarnessID != "" {
		u.HarnessID = over.HarnessID
	}
	u.PromptCount = max(u.PromptCount, over.PromptCount)
	u.TurnCount = max(u.TurnCount, over.TurnCount)
	if over.ContextTokens > 0 {
		u.ContextTokens = over.ContextTokens
		u.ContextPctUsed, u.ContextPctLeft = over.ContextPctUsed, over.ContextPctLeft
	} else if over.ContextPctUsed > 0 || over.ContextPctLeft > 0 {
		u.ContextPctUsed, u.ContextPctLeft = over.ContextPctUsed, over.ContextPctLeft
	}
	if over.ContextLimit > 0 {
		u.ContextLimit = over.ContextLimit
	}
	return u
}

// BudgetThresholds are the limits of one rule. A zero threshold is not set.
// Every metric triggers when its value reaches the threshold, except
// ContextPctLeft, which triggers when the value falls to it.
type BudgetThresholds struct {
	WarnPrompts        int     `json:"warnPrompts,omitempty"`
	MaxPrompts         int     `json:"maxPrompts,omitempty"`
	WarnTurns          int     `json:"warnTurns,omitempty"`
	MaxTurns           int     `json:"maxTurns,omitempty"`
	WarnContextPctUsed float64 `json:"warnContextPctUsed,omitempty"`
	MaxContextPctUsed  float64 `json:"maxContextPctUsed,omitempty"`
	WarnContextPctLeft float64 `json:"warnContextPctLeft,omitempty"`
	MaxContextPctLeft  float64 `json:"maxContextPctLeft,omitempty"`
	WarnContextTokens  int64   `json:"warnContextTokens,omitempty"`
	MaxContextTokens   int64   `json:"maxContextTokens,omitempty"`
}

// BudgetRule is one row of the agent.budgets setting. Match is an exact
// model, a glob over the model ("*neon*"), a harness (its canonical name, or
// an exact name or glob over its harnesses.json id), or "default".
type BudgetRule struct {
	Match string `json:"match"`
	BudgetThresholds
}

// ContextLimitRule is one row of the agent.contextLimits setting: the context
// window of the models or harness Match names (matched as a BudgetRule is).
type ContextLimitRule struct {
	Match string `json:"match"`
	Limit int64  `json:"limit"`
}

// BudgetConfig is the budget rules and context window sizes in use.
type BudgetConfig struct {
	Rules  []BudgetRule       `json:"budgets"`
	Limits []ContextLimitRule `json:"contextLimits"`
}

//go:embed budget_defaults.json
var budgetDefaultsJSON []byte

// DefaultBudgetSettings returns the default agent.budgets and
// agent.contextLimits rows as plain JSON values, the shape settings.json
// holds them in.
func DefaultBudgetSettings() (budgets, contextLimits []any) {
	var raw struct {
		Budgets       []any `json:"budgets"`
		ContextLimits []any `json:"contextLimits"`
	}
	if err := json.Unmarshal(budgetDefaultsJSON, &raw); err != nil {
		panic("data: budget_defaults.json: " + err.Error())
	}
	return raw.Budgets, raw.ContextLimits
}

// ParseBudgetConfig reads the agent.budgets and agent.contextLimits setting
// values. A value that is not a list of rules yields no rules.
func ParseBudgetConfig(budgets, contextLimits any) BudgetConfig {
	var cfg BudgetConfig
	decodeSetting(budgets, &cfg.Rules)
	decodeSetting(contextLimits, &cfg.Limits)
	return cfg
}

func decodeSetting(v, into any) {
	if v == nil {
		return
	}
	if b, err := json.Marshal(v); err == nil {
		_ = json.Unmarshal(b, into)
	}
}

// matchBudget picks the index of the row that fits snap best among matches:
// exact model, then a glob over the model, then the harness, then "default".
// It returns -1 when none fits.
func matchBudget(snap UsageSnapshot, matches []string) int {
	who := budgetSubject{model: lowerTrim(snap.Model), harness: lowerTrim(snap.Harness), harnessID: lowerTrim(snap.HarnessID)}
	best, bestRank := -1, budgetRankNone
	for i, raw := range matches {
		if rank := who.rank(lowerTrim(raw)); rank < bestRank {
			best, bestRank = i, rank
		}
	}
	return best
}

// budgetRankNone is the rank of a match row that does not fit.
const budgetRankNone = 4

// budgetSubject is the lower-cased model and harness names a match row is
// checked against.
type budgetSubject struct{ model, harness, harnessID string }

// rank is how well the match row m fits: 0 exact model, 1 model glob,
// 2 harness, 3 "default", budgetRankNone otherwise.
func (w budgetSubject) rank(m string) int {
	glob := strings.ContainsAny(m, "*?[")
	switch {
	case m == "":
		return budgetRankNone
	case w.model != "" && m == w.model:
		return 0
	case w.model != "" && glob && globMatch(m, w.model):
		return 1
	case w.matchesHarness(m, glob):
		return 2
	case m == budgetMatchDefault:
		return 3
	}
	return budgetRankNone
}

// matchesHarness reports whether m names the hook adapter's harness, or the
// harnesses.json entry exactly or by glob.
func (w budgetSubject) matchesHarness(m string, glob bool) bool {
	if w.harness != "" && m == w.harness {
		return true
	}
	return w.harnessID != "" && (m == w.harnessID || (glob && globMatch(m, w.harnessID)))
}

func lowerTrim(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// globMatch is path.Match, plus a literal reading of "*text*": a model name
// may hold glob characters of its own ("claude-opus-4[1m]").
func globMatch(pattern, s string) bool {
	if ok, err := path.Match(pattern, s); err == nil && ok {
		return true
	}
	inner := strings.Trim(pattern, "*")
	return inner != "" && strings.HasPrefix(pattern, "*") && strings.HasSuffix(pattern, "*") && strings.Contains(s, inner)
}

// ResolveUsage completes snap from cfg: the context window of its model when
// the harness did not report one, and the used and remaining shares.
func ResolveUsage(snap UsageSnapshot, cfg BudgetConfig) UsageSnapshot {
	if snap.ContextLimit <= 0 {
		matches := make([]string, len(cfg.Limits))
		for i, l := range cfg.Limits {
			matches[i] = l.Match
		}
		if i := matchBudget(snap, matches); i >= 0 {
			snap.ContextLimit = cfg.Limits[i].Limit
		}
	}
	switch {
	case snap.ContextPctUsed > 0:
		snap.ContextPctLeft = 100 - snap.ContextPctUsed
	case snap.ContextPctLeft > 0:
		snap.ContextPctUsed = 100 - snap.ContextPctLeft
	case snap.ContextTokens > 0 && snap.ContextLimit > 0:
		used := math.Min(100, float64(snap.ContextTokens)*100/float64(snap.ContextLimit))
		snap.ContextPctUsed = math.Round(used*10) / 10
		snap.ContextPctLeft = math.Round((100-snap.ContextPctUsed)*10) / 10
	}
	return snap
}

// budgetCheck is one metric of a rule: its value, whether the value is
// known, and its warn and max thresholds. falls marks the one metric that
// triggers when the value falls to the threshold.
type budgetCheck struct {
	label, unit string
	value       float64
	known       bool
	warn, max   float64
	falls       bool
}

func (c budgetCheck) crossed(threshold float64) bool {
	if !c.known || threshold <= 0 {
		return false
	}
	if c.falls {
		return c.value <= threshold
	}
	return c.value >= threshold
}

func (c budgetCheck) reason(threshold float64) string {
	op := "≥"
	if c.falls {
		op = "≤"
	}
	return fmt.Sprintf("%s %s%s %s %s%s", c.label, formatBudgetNumber(c.value), c.unit, op, formatBudgetNumber(threshold), c.unit)
}

func formatBudgetNumber(f float64) string {
	return strings.TrimSuffix(fmt.Sprintf("%.1f", f), ".0")
}

// EvaluatePaneBudget checks snap against the rule of cfg that fits it best
// and returns the pane's budget state (BudgetOK, BudgetWarn or BudgetOver)
// and why: every threshold crossed at that state. Any max threshold crossed
// is over; otherwise any warn threshold crossed is warn.
func EvaluatePaneBudget(snap UsageSnapshot, cfg BudgetConfig) (state, reason string) {
	matches := make([]string, len(cfg.Rules))
	for i, r := range cfg.Rules {
		matches[i] = r.Match
	}
	i := matchBudget(snap, matches)
	if i < 0 {
		return BudgetOK, ""
	}
	t := cfg.Rules[i].BudgetThresholds
	snap = ResolveUsage(snap, cfg)
	ctx := snap.HasContext()
	checks := []budgetCheck{
		{label: "context used", unit: "%", value: snap.ContextPctUsed, known: ctx, warn: t.WarnContextPctUsed, max: t.MaxContextPctUsed},
		{label: "context left", unit: "%", value: snap.ContextPctLeft, known: ctx, warn: t.WarnContextPctLeft, max: t.MaxContextPctLeft, falls: true},
		{label: "context tokens", value: float64(snap.ContextTokens), known: snap.ContextTokens > 0, warn: float64(t.WarnContextTokens), max: float64(t.MaxContextTokens)},
		{label: "turns", value: float64(snap.TurnCount), known: snap.TurnCount > 0, warn: float64(t.WarnTurns), max: float64(t.MaxTurns)},
		{label: "prompts", value: float64(snap.PromptCount), known: snap.PromptCount > 0, warn: float64(t.WarnPrompts), max: float64(t.MaxPrompts)},
	}
	var over, warn []string
	for _, c := range checks {
		switch {
		case c.crossed(c.max):
			over = append(over, c.reason(c.max))
		case c.crossed(c.warn):
			warn = append(warn, c.reason(c.warn))
		}
	}
	switch {
	case len(over) > 0:
		return BudgetOver, strings.Join(over, ", ")
	case len(warn) > 0:
		return BudgetWarn, strings.Join(warn, ", ")
	}
	return BudgetOK, ""
}
