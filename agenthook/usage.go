package agenthook

import (
	"encoding/json"
	"strconv"
	"strings"
)

// UsageSnapshot is the typed model and context usage one hook payload
// reports. A zero field means the payload did not say. It is read from the
// raw payload before sanitizePayload drops the usage blobs, and it has the
// same JSON shape as data.UsageSnapshot on the daemon side.
type UsageSnapshot struct {
	Model          string  `json:"model,omitempty"`
	PromptCount    int     `json:"promptCount,omitempty"`
	TurnCount      int     `json:"turnCount,omitempty"`
	ContextTokens  int64   `json:"contextTokens,omitempty"`
	ContextLimit   int64   `json:"contextLimit,omitempty"`
	ContextPctUsed float64 `json:"contextPctUsed,omitempty"`
	ContextPctLeft float64 `json:"contextPctLeft,omitempty"`
}

// usagePaths names, per metric, the dotted payload paths that may hold it.
// The first path that resolves wins.
type usagePaths struct {
	Model, ContextTokens, ContextLimit, PctUsed, PctLeft, Prompts, Turns []string
}

// harnessUsagePaths is where each harness reports usage; a harness's own
// paths are tried before the shared ones under "". A contextTokens path may
// name a number or an Anthropic-style usage object, whose input-side counters
// (contextTokenKeys) are summed.
var harnessUsagePaths = map[string]usagePaths{
	"": {
		Model:         []string{"model.id", "model", "model_id", "modelId", "modelName"},
		ContextTokens: []string{"context_window.current_usage", "context_tokens", "contextTokens", "usage", "token_usage", "tokens"},
		ContextLimit:  []string{"context_window.context_window_size", "model_context_window", "context_limit", "contextLimit"},
		PctUsed:       []string{"context_window.used_percentage", "context_pct_used", "contextPctUsed"},
		PctLeft:       []string{"context_window.remaining_percentage", "context_pct_left", "contextPctLeft"},
		Prompts:       []string{"prompt_count", "promptCount"},
		Turns:         []string{"turn_count", "turnCount", "step_count", "stepCount"},
	},
	"codex": {
		ContextTokens: []string{"info.last_token_usage.total_tokens", "last_token_usage.total_tokens"},
		ContextLimit:  []string{"info.model_context_window"},
	},
	"gemini": {
		Model:         []string{"llm_request.model"},
		ContextTokens: []string{"llm_response.usageMetadata.promptTokenCount", "usageMetadata.promptTokenCount"},
	},
	"antigravity": {
		ContextTokens: []string{"usageMetadata.promptTokenCount", "contextWindow.usedTokens"},
		ContextLimit:  []string{"contextWindow.maxTokens"},
		Turns:         []string{"stepIndex", "stepCount", "numSteps"},
	},
	"omp": {
		ContextTokens: []string{"context.tokens", "contextUsage.tokens"},
		ContextLimit:  []string{"context.window", "contextUsage.contextWindow", "model.contextWindow"},
		PctUsed:       []string{"context.percent", "contextUsage.percent"},
	},
}

// contextTokenKeys are the input-side counters of an Anthropic-style usage
// object: together they are what the next request sends as context.
var contextTokenKeys = []string{"input_tokens", "cache_creation_input_tokens", "cache_read_input_tokens"}

// withUsage attaches the payload's usage snapshot to a translated event.
func withUsage(res Result, harness string, payload map[string]any) Result {
	if res.SkipReason == "" {
		res.Event.Usage = extractUsage(harness, payload)
	}
	return res
}

// extractUsage reads the typed usage snapshot harness reports in payload, or
// nil when the payload names none of the metrics.
func extractUsage(harness string, payload map[string]any) *UsageSnapshot {
	if len(payload) == 0 {
		return nil
	}
	own, shared := harnessUsagePaths[harness], harnessUsagePaths[""]
	find := func(own, shared []string) any {
		for _, list := range [][]string{own, shared} {
			for _, path := range list {
				if v := payloadPath(payload, path); v != nil {
					return v
				}
			}
		}
		return nil
	}
	u := UsageSnapshot{
		PromptCount:    int(usageNumber(find(own.Prompts, shared.Prompts))),
		TurnCount:      int(usageNumber(find(own.Turns, shared.Turns))),
		ContextTokens:  int64(usageTokens(find(own.ContextTokens, shared.ContextTokens))),
		ContextLimit:   int64(usageNumber(find(own.ContextLimit, shared.ContextLimit))),
		ContextPctUsed: usageNumber(find(own.PctUsed, shared.PctUsed)),
		ContextPctLeft: usageNumber(find(own.PctLeft, shared.PctLeft)),
	}
	if s, ok := find(own.Model, shared.Model).(string); ok {
		u.Model = strings.TrimSpace(s)
	}
	if u == (UsageSnapshot{}) {
		return nil
	}
	return &u
}

// payloadPath resolves a dotted path through nested JSON objects.
func payloadPath(m map[string]any, path string) any {
	var cur any = m
	for _, key := range strings.Split(path, ".") {
		obj, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		if cur, ok = obj[key]; !ok {
			return nil
		}
	}
	return cur
}

func usageNumber(v any) float64 {
	switch t := v.(type) {
	case float64:
		return t
	case json.Number:
		f, _ := t.Float64()
		return f
	case string:
		f, _ := strconv.ParseFloat(strings.TrimSpace(t), 64)
		return f
	}
	return 0
}

// usageTokens reads a context token count: a number, or the sum of the
// input-side counters of a usage object.
func usageTokens(v any) float64 {
	obj, ok := v.(map[string]any)
	if !ok {
		return usageNumber(v)
	}
	sum := 0.0
	for _, key := range contextTokenKeys {
		sum += usageNumber(obj[key])
	}
	return sum
}

// sanitizePayload copies payload fields while intentionally dropping
// statusline/token/usage metadata and cwd overrides. The typed UsageSnapshot
// (extractUsage) is what carries usage to the daemon.
func sanitizePayload(in map[string]any) map[string]any {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]any, len(in))
	for k, v := range in {
		switch strings.ToLower(k) {
		case "cwd", "agent_cwd", "statusline", "status_line", "tokens", "usage", "token_usage", "cost", "cost_usd", "context_window":
			continue
		default:
			out[k] = v
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
