package agenthook_test

import (
	"bytes"
	"strings"
	"testing"

	"ofam.dev/matomeru/agenthook"
)

func TestPreInvocationForwardsSoftNudge(t *testing.T) {
	sock, events := startFakeDaemon(t, func(ev agenthook.HookEvent) agenthook.DaemonResponse {
		return agenthook.DaemonResponse{OK: true, InjectSteps: []agenthook.InvocationStep{{EphemeralMessage: "delegate"}}}
	})
	env := func(key string) string {
		return map[string]string{"MTM_SOCKET": sock, "MTM_PANE_ID": "architect", "MTM_AGENT_PROFILE": "custom-architect"}[key]
	}
	for _, tc := range []struct {
		args    []string
		payload string
		want    string
	}{
		{[]string{"antigravity"}, `{"hookEventName":"PreInvocation","initialNumSteps":50}`, "{\"injectSteps\":[{\"ephemeralMessage\":\"delegate\"}]}\n"},
		{[]string{"antigravity", "--event", "PreInvocation"}, `{"initialNumSteps":75}`, "{\"injectSteps\":[{\"ephemeralMessage\":\"delegate\"}]}\n"},
		{nil, `{"conversationId":"c1","initialNumSteps":50}`, "{\"injectSteps\":[{\"ephemeralMessage\":\"delegate\"}]}\n"},
		{[]string{"antigravity"}, `{"hookEventName":"PostInvocation","initialNumSteps":50}`, "{}\n"},
	} {
		var stdout, stderr bytes.Buffer
		if code := agenthook.RunWithEnv(tc.args, env, strings.NewReader(tc.payload), &stdout, &stderr); code != 0 || stdout.String() != tc.want {
			t.Fatalf("payload %s: code=%d stdout=%q stderr=%s", tc.payload, code, stdout.String(), stderr.String())
		}
	}
	for _, ev := range events() {
		if ev.Payload["profileId"] != "custom-architect" {
			t.Errorf("explicit profile lost: %+v", ev)
		}
	}
}
