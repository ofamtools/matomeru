package daemon

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestPreInvocationNudgeResponse(t *testing.T) {
	t.Setenv("MTM_CONFIG_DIR", t.TempDir())
	_, client := startTestServer(t, Config{DisableMCP: true})
	for _, step := range []int{49, 50, 75} {
		resp, err := client.HookEvent(context.Background(), HookEvent{PaneID: "architect", Harness: "antigravity", Kind: HookKindState, State: StateRunning,
			Payload: map[string]any{"hookEventName": "PreInvocation", "initialNumSteps": float64(step)},
		})
		if err != nil {
			t.Fatal(err)
		}
		if !resp.OK || (len(resp.InjectSteps) != 0) != (step != 49) {
			t.Fatalf("step=%d: %+v", step, resp)
		}
		if step == 50 {
			raw, _ := json.Marshal(resp)
			for _, want := range []string{`"injectSteps":[{"ephemeralMessage":`, "mtm pane spawn", "neon-handoff"} {
				if !strings.Contains(string(raw), want) {
					t.Errorf("response missing %q: %s", want, raw)
				}
			}
		}
	}
}
