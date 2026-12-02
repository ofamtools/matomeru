package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
)

// pageExports are the pages written as Markdown for mtm web (web.open with
// a page): the file each one went to, and the view generation last written,
// so page.exportLive rewrites them as they change.
type pageExports struct {
	files   map[string]string
	gen     uint64
	pending bool
}

// exportPage writes a page as Markdown to <dataDir>/pages/<page>.md and
// returns the file: a data page (by slug) rendered as the TUI renders it, or
// with no page the page in view, as drawn.
func (a *App) exportPage(s core.State, page string) (string, error) {
	page = strings.TrimSpace(page)
	root, ok := a.renderDataPage(page, s)
	if page == "" {
		page = s.ActivePage
		if root, ok = a.renderDataPage(page, s); !ok {
			root, ok = searchContentRoot(a.View(s)), true
		}
	}
	if !ok {
		return "", errors.New("page " + page + " is not a data page; open it and run web.open with no page")
	}
	file := filepath.Join(a.dataDir(), "pages", strings.ReplaceAll(page, string(filepath.Separator), "_")+".md")
	if err := writeFileAtomic(file, []byte(ui.ExportMarkdown(root))); err != nil {
		return "", err
	}
	if a.exports.files == nil {
		a.exports.files = map[string]string{}
	}
	a.exports.files[page] = file
	a.exports.gen = a.viewMemo.gen
	return file, nil
}

func writeFileAtomic(file string, body []byte) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), ".page-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(body); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), file)
}

// scheduleLiveExports rewrites the exported pages, debounced by
// page.exportDebounceMs, after the view generation moved (setting
// page.exportLive; off: pages are written only when web.open runs).
func (a *App) scheduleLiveExports() {
	if len(a.exports.files) == 0 || a.exports.pending || a.exports.gen == a.viewMemo.gen ||
		!a.cfg.Settings.Bool(SetPageExportLive, true) {
		return
	}
	a.exports.pending = true
	wait := time.Duration(a.cfg.Settings.Int(SetPageExportDebounceMs, 500)) * time.Millisecond
	a.background(func(ctx context.Context) func(core.State) core.State {
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(wait):
		}
		return func(s core.State) core.State {
			a.exports.pending = false
			for page := range a.exports.files {
				if _, isData := a.renderDataPage(page, s); isData {
					_, _ = a.exportPage(s, page)
				}
			}
			// A page drawn in Go is rewritten while it is in view.
			if _, exported := a.exports.files[s.ActivePage]; exported {
				_, _ = a.exportPage(s, "")
			}
			return s
		}
	})
}
