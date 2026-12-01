package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
)

// The Action Log page is a data page whose tree is bound to the action noun:
// entries start folded and unfold into their details; web.open with no file
// writes the page as Markdown (<details> per entry), and page.exportLive
// rewrites it after the next action (on) or leaves it (off).
func TestActionLogPageTreeAndExport(t *testing.T) {
	for _, live := range []bool{true, false} {
		cfg, dir := t.TempDir(), t.TempDir()
		settings := `{"page.exportDebounceMs": 1, "page.exportLive": ` + map[bool]string{true: "true", false: "false"}[live] + `}`
		if err := os.WriteFile(filepath.Join(cfg, "settings.json"), []byte(settings), 0o600); err != nil {
			t.Fatal(err)
		}
		a, d := newJobsTestApp(t, ":memory:", Options{ConfigDir: cfg, DataDir: dir})
		jobsTestRecord(t, a, data.KindTask, map[string]any{"title": "Queued work", "priority": "P5", "agentStatus": data.AgentStatusQueued})
		d.Keys("2")
		d.Keys("g", "P")
		d.Keys("g", ";")
		a.WaitBackground()
		a.Shell.Update(wakeMsg())
		frame := d.Frame()
		if a.Focus() != "actions.tree" || !strings.Contains(frame, CmdTaskPriorityCycle) || strings.Contains(frame, "Binding") {
			t.Fatalf("live=%v: focus %q; want a folded %s entry:\n%s", live, a.Focus(), CmdTaskPriorityCycle, frame)
		}
		d.Keys("j")
		d.Keys("j") // the group row, the page.open entry, then the g P entry
		d.Keys("z", "o")
		if frame := d.Frame(); !strings.Contains(frame, "Binding") || !strings.Contains(frame, "Change sets") {
			t.Fatalf("live=%v: unfolded entry lacks its details:\n%s", live, frame)
		}

		d.Keys("g", "=")
		file := filepath.Join(dir, "pages", "actions.md")
		first, err := os.ReadFile(file)
		if err != nil || !strings.Contains(string(first), "<details") || !strings.Contains(string(first), "**Binding**") {
			t.Fatalf("live=%v: exported page = %q, err %v", live, first, err)
		}
		d.Keys("2")
		d.Keys("g", "P")
		a.View(a.State())
		a.WaitBackground()
		a.Shell.Update(wakeMsg())
		a.WaitBackground()
		a.Shell.Update(wakeMsg())
		second, _ := os.ReadFile(file)
		if changed := string(second) != string(first); changed != live {
			t.Fatalf("live=%v: export rewritten = %v:\n%s", live, changed, second)
		}
	}
}
