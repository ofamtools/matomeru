package subsystems_test

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"ofam.dev/matomeru/subsystems/config"
	"ofam.dev/matomeru/subsystems/rendering"
	"ofam.dev/matomeru/subsystems/values"
)

func TestFocusPreviewOpensFromPagePickerAndAppliesPreset(t *testing.T) {
	configDir := t.TempDir()
	proto, _ := openConfiguredPrototype(t, configDir)
	origin := mountPickerOrigin(t, proto)
	picker := listKeys(t, proto, origin, "ctrl+p", "/")
	picker = prototypeKey(t, proto, picker, "paste", "Focus Presets Preview")
	assertTitles(t, collectionRegion(t, picker).Nav(), "Focus Presets Preview")
	screen := listKeys(t, proto, picker, "enter")
	assertRouteLayer(t, screen, "focus_preview", 0)

	route := mustLoad(t, proto.Config(), values.Ref{Kind: "route", ID: "app.focus-preview"})
	if got := route.Field("pageTemplate").DisplayText(); got != screen.ActiveRoute().View {
		t.Fatalf("registered route points to %q, opened %q", got, screen.ActiveRoute().View)
	}

	setting := mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "focus.color"})
	presets := values.Args(setting.Raw()).Strings("options")
	choices := collectionRegion(t, screen).Nav().VisibleItems().Items()
	if len(choices) != len(presets) || len(choices) == 0 {
		t.Fatalf("selector has %d choices, setting declares %d", len(choices), len(presets))
	}
	for i, choice := range choices {
		if got := choice.Field("id").DisplayText(); got != presets[i] {
			t.Errorf("choice %d is %q, want %q", i+1, got, presets[i])
		}
	}

	target := values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: 80, Height: 34}}
	before, err := proto.Rendering().Paint(proto.UI().Project(screen), target)
	if err != nil {
		t.Fatal(err)
	}
	beforeText := rendering.StripEscapes(before.String())
	for _, label := range []string{"Card", "List row", "Dim", "Bright"} {
		if !strings.Contains(beforeText, label) {
			t.Errorf("preview lacks %q column:\n%s", label, beforeText)
		}
	}
	base := rendering.ResolveTheme(target.Theme)
	regionID := values.RegionViewID(screen.Top().Z(), collectionRegion(t, screen).ID())
	for i, preset := range presets {
		label := choices[i].Title()
		if strings.Count(beforeText, label) < 2 {
			t.Errorf("%q lacks a selector item or a comparison row in the default frame", label)
		}
		rgb := previewFocusColor(t, base.WithFocusColor(preset).Color("focus"))
		row := fmt.Sprintf("%s/preview/%d", regionID, i)
		assertPreviewSample(t, before, row+"/0", rgb, "Card", true)
		assertPreviewSample(t, before, row+"/1", rgb, "Row", true)
		assertPreviewSample(t, before, row+"/2", rgb, " Text", false)
		assertPreviewSample(t, before, row+"/3", rgb, "▎Text", true)
	}

	short := target
	short.Size = values.Size{Width: 64, Height: 12}
	screen, frame, _, err := proto.Step(screen, values.KeyEvent{Key: "G"}, short)
	if err != nil {
		t.Fatal(err)
	}
	last := presets[len(presets)-1]
	lastColor := previewFocusColor(t, base.WithFocusColor(last).Color("focus"))
	lastLabel := choices[len(choices)-1].Title()
	lastInput := fmt.Sprintf("%s/preview/%d/3", regionID, len(presets)-1)
	assertPreviewSample(t, frame, lastInput, lastColor, "▎Text", true)

	screen, frame, _, err = proto.Step(screen, values.KeyEvent{Key: "enter"}, target)
	if err != nil {
		t.Fatal(err)
	}
	if got := proto.Config().Settings().String("focus.color", ""); got != last {
		t.Fatalf("Enter applied %q, want %q; notifications = %v", got, last, screen.Notifications())
	}
	assertPreviewSample(t, frame, regionID+"/selector", lastColor, lastLabel, true)
	assertPreviewSample(t, frame, regionID+"/preview/0/3", previewFocusColor(t, base.Color("focus")), "▎Text", true)

	activePreset := "• " + lastLabel
	if !strings.Contains(rendering.StripEscapes(frame.String()), activePreset) {
		t.Errorf("live preview did not mark %q as applied", activePreset)
	}
	if rows := readRows(t, filepath.Join(configDir, "settings.json")); len(rows) != 1 {
		t.Fatalf("setting write persisted %d rows, want one", len(rows))
	}
	reloaded, err := config.New(configDir)
	if err != nil {
		t.Fatal(err)
	}
	if got := reloaded.Settings().String("focus.color", ""); got != last {
		t.Errorf("reopened config applied %q, want %q", got, last)
	}
}

// The frame uses SGR runs and single-column glyphs throughout this preview.
var previewLineTokens = regexp.MustCompile(`\x1b\[[0-9;]*m|[^\x1b]+`)

func assertPreviewSample(t *testing.T, frame values.Frame, id, focus, label string, wantFocus bool) {
	t.Helper()
	rect, ok := frame.Layout().RectOf(id)
	if !ok || rect.W == 0 || rect.H == 0 {
		t.Fatalf("preview cell %q has no geometry", id)
	}
	var text strings.Builder
	hasFocus := false
	for y, line := range frame.Lines() {
		if y < rect.Y || y >= rect.Y+rect.H {
			continue
		}
		part, colored := previewLine(line, rect.X, rect.X+rect.W, focus)
		text.WriteString(part)
		text.WriteByte('\n')
		hasFocus = hasFocus || colored
	}
	if got := text.String(); !strings.Contains(got, label) || hasFocus != wantFocus {
		t.Errorf("preview cell %q = %q with focus color %v, want text %q, focus color %v", id, got, hasFocus, label, wantFocus)
	}
}

func previewLine(line string, left, right int, focus string) (string, bool) {
	var text strings.Builder
	var style string
	column := 0
	hasFocus := false
	for _, token := range previewLineTokens.FindAllString(line, -1) {
		if token[0] == 27 {
			style = token
			continue
		}
		runes := []rune(token)
		start, end := max(0, left-column), min(len(runes), right-column)
		if start < end {
			text.WriteString(string(runes[start:end]))
			hasFocus = hasFocus || strings.Contains(style, focus+"m") || strings.Contains(style, focus+";")
		}
		column += len(runes)
	}
	return text.String(), hasFocus
}

func previewFocusColor(t *testing.T, hex string) string {
	t.Helper()
	value, err := strconv.ParseUint(strings.TrimPrefix(hex, "#"), 16, 24)
	if err != nil {
		t.Fatalf("invalid focus role %q: %v", hex, err)
	}
	return fmt.Sprintf("38;2;%d;%d;%d", value>>16, value>>8&255, value&255)
}
