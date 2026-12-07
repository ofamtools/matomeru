package mdweb

import (
	"strings"
	"testing"
)

func TestRenderedPageLayout(t *testing.T) {
	file := "docs/report.md"
	path := `/workspace/docs/report & "notes".md`
	source := "\n# Report\n\n#### Work\n\n<&>\n"
	page := RenderFullPage(PageRenderOptions{
		IR: ParseMarkdown(source, ParseOptions{File: file}), Source: source,
		Files: []string{file}, AbsolutePath: path,
	})

	if got := strings.Count(page, `role="tab"`); got != 3 {
		t.Errorf("tab count = %d, want 3", got)
	}
	for _, snippet := range []string{
		`role="tab" id="tab-rendered" aria-controls="pane-rendered" aria-selected="true">Rendered</button>`,
		`role="tab" id="tab-source" aria-controls="pane-source" aria-selected="false" tabindex="-1">Live .md Source</button>`,
		`role="tab" id="tab-actions" aria-controls="pane-actions" aria-selected="false" tabindex="-1">Action Stream</button>`,
		`role="tabpanel" id="pane-rendered" aria-labelledby="tab-rendered" tabindex="0">`,
		`role="tabpanel" id="pane-source" aria-labelledby="tab-source" tabindex="0" hidden>`,
		`role="tabpanel" id="pane-actions" aria-labelledby="tab-actions" tabindex="0" hidden>`,
		`id="action-list"`,
		`id="live-source">` + "\n" + escapeHTML(source),
		`id="toc-rail" open>`,
		`href="#work">Work</a>`,
		`data-copy-path="/workspace/docs/report &amp; &#34;notes&#34;.md" title="Copy absolute path"`,
	} {
		if !strings.Contains(page, snippet) {
			t.Errorf("page missing %q", snippet)
		}
	}
	_, afterPicker, foundPicker := strings.Cut(page, "</select>")
	if !foundPicker || !strings.HasPrefix(strings.TrimSpace(afterPicker), `<button type="button" class="bar-btn copy-path"`) {
		t.Error("the copy path button must immediately follow the file picker")
	}
	tocAt := strings.Index(page, `id="toc-rail"`)
	mainAt := strings.Index(page, "<main ")
	if tocAt < 0 || mainAt < 0 || tocAt > mainAt {
		t.Error("the TOC rail must precede the main document")
	}
	for _, snippet := range []string{"drawer-toggle", "with-drawer", `id="drawer"`, "Source &amp; Actions"} {
		if strings.Contains(page, snippet) {
			t.Errorf("page still has old drawer markup %q", snippet)
		}
	}
}

func TestRenderedPageHidesTOCWithOneHeading(t *testing.T) {
	ir := ParseMarkdown("# Report\n", ParseOptions{File: "/workspace/report.md"})
	page := RenderFullPage(PageRenderOptions{IR: ir})
	if !strings.Contains(page, `id="toc-rail" open hidden>`) || strings.Contains(page, `<nav class="toc"`) {
		t.Error("the TOC rail must stay hidden with fewer than two headings")
	}
	if !strings.Contains(page, `data-copy-path="/workspace/report.md"`) {
		t.Error("copy path must fall back to the IR file")
	}
}
