package app

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/traits"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/table"
)

const (
	promptsPage  = "prompts"
	promptsTable = "prompts.table"
)

func promptRows(a *App) []table.Row { return a.records(promptsTable, data.KindPrompt).Rows }

// The Prompts page is data (defaults/pages/prompts.json): both keys open it,
// its table lists the prompt records and declares the filter trait.
func TestPromptsPageOpensListsAndFilters(t *testing.T) {
	f := setupCaptureFixture(t)
	f.mk(data.KindPrompt, map[string]any{"title": "Older idea", "body": "Older idea", "task": f.proj.Ref()})
	f.mk(data.KindPrompt, map[string]any{"title": "Newer dictation", "body": "Newer dictation\nLine two", "source": data.PromptSourceDictation})

	for _, keys := range [][]string{{"g", "\""}, {"g", "L"}} {
		f.app.Shell.State = f.app.openSpace(f.app.State(), SpaceRuns)
		f.driver.Keys(keys...)
		if f.app.Space() != promptsPage {
			t.Fatalf("%v opened %q, want %q", keys, f.app.Space(), promptsPage)
		}
	}

	// The page is standalone: it takes no numbered top tab.
	if slices.ContainsFunc(f.app.topTabs(), func(tb topTabDef) bool { return tb.id == promptsPage }) {
		t.Fatalf("Prompts holds a numbered top tab: %+v", f.app.topTabs())
	}

	root := f.app.View(f.app.State())
	node := root.Find(promptsTable)
	if node == nil || node.Kind != ui.KindTable || !slices.Contains(node.Traits, traits.TraitFilter) {
		t.Fatalf("prompts table node = %+v, want a table with the filter trait", node)
	}
	if rows := promptRows(f.app); len(rows) != 2 {
		t.Fatalf("prompt rows = %d, want 2", len(rows))
	}
	if frame := f.driver.Frame(); !strings.Contains(frame, "Older idea") || !strings.Contains(frame, "Newer dictation") {
		t.Fatalf("Prompts page does not list both prompts:\n%s", frame)
	}

	f.driver.Keys("/")
	f.driver.Type("Older")
	f.driver.Keys("enter")
	if filtered := f.driver.Frame(); f.app.Mode() != ModeNormal || !strings.Contains(filtered, "Older idea") || strings.Contains(filtered, "Newer dictation") {
		t.Fatalf("filter failed: mode=%s\n%s", f.app.Mode(), filtered)
	}
}

// On the Prompts page n starts a prompt, enter edits the focused one in the
// composer, and the universal record keys (y, d) work on a prompt row.
func TestPromptsPageKeys(t *testing.T) {
	f := setupCaptureFixture(t)
	prompt := f.mk(data.KindPrompt, map[string]any{"title": "Draft plan", "body": "Draft plan"})
	f.driver.Keys("g", "\"")

	f.driver.Keys("n")
	if f.app.Modal() != captureComposeModalID {
		t.Fatalf("n modal = %q, want %q", f.app.Modal(), captureComposeModalID)
	}
	f.driver.Keys("esc")

	f.driver.Keys("enter")
	if f.app.Modal() != captureComposeModalID {
		t.Fatalf("enter modal = %q, want %q", f.app.Modal(), captureComposeModalID)
	}
	f.driver.Type(" + edited")
	f.driver.Keys("alt+s")
	got, err := f.app.Store.Get(prompt.Ref())
	if err != nil || !strings.Contains(got.Text("body"), "Draft plan + edited") {
		t.Fatalf("edited prompt body = %q (err=%v)", got.Text("body"), err)
	}
	if res, _ := f.app.Store.Query(data.Query{Kind: data.KindPrompt}); len(res.Items) != 1 {
		t.Fatalf("editing made a second prompt: %d records", len(res.Items))
	}

	// Sending the edited prompt keeps one prompt and adds a delivery to it.
	f.driver.Send(core.CommandEvent{Command: core.Command{ID: CmdPanePin, Args: map[string]any{"pane": f.paneA.ID}, Actor: User}})
	f.driver.Keys("enter")
	f.driver.Keys("ctrl+s")
	f.app.WaitBackground()
	got, _ = f.app.Store.Get(prompt.Ref())
	if got.Text("promptStatus") != data.PromptStatusReady || len(f.deliveriesOf(*got)) != 1 {
		t.Fatalf("after send: promptStatus=%q deliveries=%d, want ready and 1", got.Text("promptStatus"), len(f.deliveriesOf(*got)))
	}

	f.driver.Keys("d")
	if got, _ = f.app.Store.Get(prompt.Ref()); !got.IsArchived() {
		t.Fatalf("d did not archive the prompt (status %q)", f.app.Status())
	}
}
