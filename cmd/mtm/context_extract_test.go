package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestContextExtractCLI: `mtm context extract` on the clipboard (fake) and
// a file, and `mtm note extract-context`, print what they found as text,
// --json gives the result, and a second run adds nothing.
func TestContextExtractCLI(t *testing.T) {
	t.Setenv("MTM_PANE_ID", "")
	t.Setenv("MTM_TASK_ID", "")
	t.Setenv("MTM_CONFIG_DIR", t.TempDir())
	orig := cliClipboardText
	t.Cleanup(func() { cliClipboardText = orig })
	cliClipboardText = func() (string, error) { return "see https://example.com/clip", nil }

	c := cli{t: t, db: filepath.Join(t.TempDir(), "mtm.db")}
	note := decode[record](t, c.json("note", "create", "--title", "Review", "--field", "body=fixes https://github.com/o/r/issues/7"))
	file := filepath.Join(t.TempDir(), "log.txt")
	if err := os.WriteFile(file, []byte("On branch main\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	out := c.ok("context", "extract", "--target", "clipboard")
	if !strings.Contains(out, "extracted 1 from clipboard clipboard: 1 new") || !strings.Contains(out, "https://example.com/clip") {
		t.Errorf("clipboard text output:\n%s", out)
	}
	out = c.ok("note", "extract-context", note.ID)
	if !strings.Contains(out, "issue") || !strings.Contains(out, "https://github.com/o/r/issues/7") || !strings.Contains(out, "new") {
		t.Errorf("note text output:\n%s", out)
	}
	type result struct {
		TargetKind string `json:"targetKind"`
		Found      int    `json:"found"`
		Created    int    `json:"created"`
		Related    int    `json:"related"`
	}
	first := decode[result](t, c.json("context", "extract", file))
	if first.TargetKind != "file" || first.Found != 1 || first.Created != 2 {
		t.Errorf("file run = %+v (want 1 found; the file and the branch created)", first)
	}
	for _, args := range [][]string{{"context", "extract", file}, {"note", "extract-context", note.ID}, {"context", "extract", "--target", "clipboard"}} {
		if again := decode[result](t, c.json(args...)); again.Created != 0 || again.Related != 0 {
			t.Errorf("mtm %s again = %+v", strings.Join(args, " "), again)
		}
	}
}
