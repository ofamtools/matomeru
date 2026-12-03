package app

import (
	"path/filepath"
	"testing"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

type openCountHost struct {
	captureTestHost
	opens []string
}

func (h *openCountHost) Open(id, cmd, cwd string, c, r int) error {
	h.opens = append(h.opens, id)
	return h.captureTestHost.Open(id, cmd, cwd, c, r)
}

// Archiving a pane from the Project Portal nav stops its live session and
// clears the embedded child pane; the wake cycle then starts nothing and
// creates no pane.
func TestPortalArchivePaneStopsSessionAndStartsNothing(t *testing.T) {
	store, err := data.Open(filepath.Join(t.TempDir(), "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	proj, _, _ := store.Create(data.CreateInput{Kind: data.KindTask, Fields: map[string]any{"title": "P", "workStatus": "active", "defaultDir": "/tmp/p"}}, User)
	pane, _, _ := store.Create(data.CreateInput{Kind: data.KindPane, Fields: map[string]any{"title": "claude: w", "harness": "claude", "task": proj.Ref(), "cwd": "/tmp/p", "runStatus": "running", "promptedAt": time.Now().UTC().Format(data.TimeFormat)}}, User)
	host := &openCountHost{}
	a, err := New(store, Options{FS: smokeFS(), Host: host})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	d := NewDriver(a, 165, 36)
	a.cfg.userSettings[SetConfirmArchive] = false // these tests cover archiving, not the prompt
	a.reloadSettings()
	a.ensureProjectTabOpen(proj.ID)
	a.Shell.State = a.openSpace(a.State(), projectTabID(proj.ID))
	a.viewMemo.gen++
	node := projectNavNodePrefix + "panes." + pane.ID
	a.Shell.State = withFocus(a.State(), projectNavPrefix+"panes")
	_ = d.Frame()
	d.Keys("l")
	a.Shell.State = withFocus(a.State(), node)
	_ = d.Frame()
	d.Keys("l", "l") // commit the child pane, then attach its terminal
	d.Keys("ctrl+a", "d")
	if !host.sessions[pane.ID] {
		t.Fatalf("no live session before archive: opens=%v", host.opens)
	}
	a.Shell.State = withMode(withFocus(a.State(), node), ModeNormal)
	_ = d.Frame()
	d.Keys("a")
	for i := 0; i < 3; i++ {
		a.wakeUp(a.State(), core.Command{})
		_ = d.Frame()
	}
	if host.sessions[pane.ID] {
		t.Fatal("archived pane's session is still running")
	}
	if a.activeChildPaneID(a.State()) != "" {
		t.Fatal("archived pane is still the portal's child pane")
	}
	if len(host.opens) != 1 {
		t.Fatalf("a session was started after archive: %v", host.opens)
	}
	res, _ := store.Query(data.Query{Kind: data.KindPane, IncludeArchived: true})
	if len(res.Items) != 1 || !res.Items[0].IsArchived() {
		t.Fatalf("panes after archive: %+v", res.Items)
	}
}
