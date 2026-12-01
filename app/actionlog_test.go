package app

import (
	"os"
	"path/filepath"
	"testing"

	"ofam.dev/matomeru/data"
)

// actionLog.dispatchFields copies the mode, change sets and context chain the
// dispatch already holds into the entry (on), or keeps the old shape (off).
func TestActionLogDispatchFields(t *testing.T) {
	for _, on := range []bool{true, false} {
		cfg := t.TempDir()
		if !on {
			if err := os.WriteFile(filepath.Join(cfg, "settings.json"), []byte(`{"actionLog.dispatchFields": false}`), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		a, d := newJobsTestApp(t, ":memory:", Options{ConfigDir: cfg})
		jobsTestRecord(t, a, data.KindTask, map[string]any{"title": "Queued work", "priority": "P5", "agentStatus": data.AgentStatusQueued})
		d.Keys("2")
		d.Keys("g", "P")
		entry := a.actionLog.List(1)[0]
		if entry.Command != CmdTaskPriorityCycle {
			t.Fatalf("on=%v: newest entry %+v", on, entry)
		}
		has := entry.Mode != "" && len(entry.ChangeSets) == 1 && entry.Context != nil && len(entry.Context.Subjects) > 0
		empty := entry.Mode == "" && entry.ChangeSets == nil && entry.Context == nil && entry.Args == nil
		if (on && !has) || (!on && !empty) {
			t.Fatalf("on=%v: dispatch fields = mode %q changeSets %v context %+v args %v", on, entry.Mode, entry.ChangeSets, entry.Context, entry.Args)
		}
	}
}
