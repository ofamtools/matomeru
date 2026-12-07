package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "ofam.dev/matomeru/ext/bubbletea"
	"ofam.dev/matomeru/subsystems"
	"ofam.dev/matomeru/subsystems/config"
	"ofam.dev/matomeru/subsystems/filesystem"
	"ofam.dev/matomeru/subsystems/records"
	"ofam.dev/matomeru/subsystems/terminal"
	"ofam.dev/matomeru/subsystems/values"
)

func TestSmokeWalksAllPagesAndPalette(t *testing.T) {
	dir := t.TempDir()
	filesystem.Register(filesystem.DefaultKey, filesystem.New(dir))
	t.Cleanup(func() { filesystem.Remove(filesystem.DefaultKey) })

	store, err := records.OpenStore(filepath.Join(dir, "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	cfg, err := config.New("")
	if err != nil {
		t.Fatal(err)
	}
	proto := subsystems.NewConfiguredPrototype(store, nil, cfg)
	seedDemo(proto)

	m, err := newModel(proto, "", "demo")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(m.lastEvt, "ctrl+q:Quit") {
		t.Fatalf("footer missing safe-quit binding: %s", m.lastEvt)
	}
	if err := runSmoke(m); err != nil {
		t.Fatalf("runSmoke: %v", err)
	}

	send := func(ch rune) {
		next, _ := m.Update(tea.KeyPressMsg{Code: ch, Text: string(ch)})
		m = next.(model)
	}
	send('?')
	region, _ := m.screen.Top().Page().FocusedRegion()
	if m.screen.ActiveRoute().View != "help" || region.Kind() != values.RegionList || region.ViewKey() != "table" {
		t.Fatalf("? did not open the help collection: %s", m.screen.FormatSummary())
	}
	if want := []string{"scope", "key", "verb", "owner", "hint"}; !slices.Equal(region.Columns(), want) {
		t.Fatalf("help columns %v, want %v", region.Columns(), want)
	}
	send('j')
	region, _ = m.screen.Top().Page().FocusedRegion()
	if region.Nav().Window().Cursor != 1 {
		t.Fatalf("help cursor = %d after j", region.Nav().Window().Cursor)
	}
	send('/')
	for _, ch := range "app.help" {
		send(ch)
	}
	region, _ = m.screen.Top().Page().FocusedRegion()
	if n := region.Nav().VisibleItems().Len(); n != 1 {
		t.Fatalf("help filter returned %d rows, want 1", n)
	}
}

func TestServeOnlyHostsMCPAndReviewDeckOnSamePort(t *testing.T) {
	for _, base := range []string{"", "https://review.example.invalid/"} {
		name, bind := "listener origin", ":0"
		if base != "" {
			name, bind = "public origin", "127.0.0.1:0"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			t.Cleanup(func() { terminal.Remove(terminal.DefaultKey) })
			address := startHeadless(t, []string{
				"--db", filepath.Join(dir, "mtm.db"), "--socket", filepath.Join(dir, "no-daemon.sock"),
				"--serve-mcp", bind, "--serve-only", "--base-url", base,
			})
			id, deckURL := createHeadlessDeck(t, address)
			origin := address
			if base != "" {
				origin = strings.TrimRight(base, "/")
			}
			if want := origin + "/deck/" + id; deckURL != want {
				t.Fatalf("created deck URL = %q, want %q", deckURL, want)
			}

			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, address+"/deck/"+id, nil)
			if err != nil {
				t.Fatal(err)
			}
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			html, err := io.ReadAll(res.Body)
			if err != nil || res.StatusCode != http.StatusOK ||
				!strings.HasPrefix(res.Header.Get("Content-Type"), "text/html") || !strings.Contains(string(html), "Headless Deck") {
				t.Fatalf("GET deck got %s (%v)", res.Status, err)
			}
		})
	}
}

type headlessOutput chan string

func (out headlessOutput) Write(p []byte) (int, error) {
	out <- string(p)
	return len(p), nil
}

func startHeadless(t *testing.T, args []string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	output := make(headlessOutput, 2)
	stopped := make(chan error, 1)
	go func() { stopped <- run(ctx, args, output) }()
	t.Cleanup(func() {
		cancel()
		if err := <-stopped; err != nil {
			t.Errorf("headless mtm-next: %v", err)
		}
	})
	select {
	case line := <-output:
		address, ok := strings.CutPrefix(strings.TrimSpace(line), "serving mtm-next on ")
		if !ok || !strings.HasPrefix(address, "http://127.0.0.1:") && !strings.HasPrefix(address, "http://[::1]:") {
			t.Fatalf("invalid startup line: %q", line)
		}
		return address
	case <-ctx.Done():
		t.Fatal("headless mtm-next did not announce its listening URL")
		return ""
	}
}

func createHeadlessDeck(t *testing.T, address string) (id, webURL string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	body := strings.NewReader(`{"jsonrpc":"2.0","id":"create","method":"tools/call","params":{"name":"decks.create","arguments":{"title":"Headless Deck"}}}`)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, address+"/mcp", body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()

	var reply struct {
		Error  json.RawMessage
		Result struct {
			IsError           bool
			StructuredContent struct {
				Result struct {
					ID     string
					WebURL string
				}
			}
		}
	}
	if err := json.NewDecoder(res.Body).Decode(&reply); err != nil {
		t.Fatal(err)
	}
	deck := reply.Result.StructuredContent.Result
	if res.StatusCode != http.StatusOK || reply.Error != nil || reply.Result.IsError || deck.ID == "" {
		t.Fatalf("decks.create got %s: %+v", res.Status, reply)
	}
	return deck.ID, deck.WebURL
}
