package rendering

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"ofam.dev/matomeru/subsystems/values"
	"ofam.dev/matomeru/subsystems/viewtree"
	"ofam.dev/ochazuke/buffer"
	"ofam.dev/ochazuke/layout"
	"ofam.dev/ochazuke/ui"
)

type focusSetting struct {
	choice string
}

func (s *focusSetting) String(key, fallback string) string {
	if key == "focus.color" {
		return s.choice
	}
	return fallback
}
func (s *focusSetting) Bool(_ string, fallback bool) bool { return fallback }
func (s *focusSetting) Int(_ string, fallback int) int    { return fallback }

func TestPaintRestylesOnlyTheFocusedWidgetOnSettingChange(t *testing.T) {
	size := values.Size{Width: 42, Height: 16}
	root := ui.ViewNode{ID: "root", Kind: ui.KindPanel, Title: "Focus", Children: []ui.ViewNode{
		{ID: "list", Kind: ui.KindTree, Focusable: true, Box: layout.Constraints{FixedH: 2},
			Props: map[string]any{"nodes": []ui.TreeNode{{Label: "First list row"}, {Label: "Second list row"}}, "selected": 1}},
		{ID: "table", Kind: ui.KindTable, Focusable: true, Box: layout.Constraints{FixedH: 4},
			Props: map[string]any{"columns": []string{"List"}, "rows": [][]string{{"First table row"}, {"Second table row"}}, "selected": 1}},
		{ID: "card", Kind: ui.KindCard, Title: "Card", Focusable: true, CacheKey: 1},
		{ID: "input", Kind: ui.KindInput, Focusable: true, Props: map[string]any{"value": "Input"}},
	}}
	for _, target := range []struct{ id, row string }{
		{id: "list", row: "Second list row"},
		{id: "table", row: "Second table row"},
		{id: "card"},
		{id: "input"},
	} {
		t.Run(target.id, func(t *testing.T) {
			active := &focusSetting{}
			screen := values.NewScreen(values.NewPage(values.PageSpec{}), "", size)
			tree := viewtree.New(root, target.id, nil, nil, screen)
			engine := NewWithSettings(active)
			for _, preset := range []string{"theme", "cyan", "violet", "theme"} {
				active.choice = preset
				frame, err := engine.Paint(tree, values.RenderTarget{Surface: values.SurfaceTerminal, Size: size})
				if err != nil {
					t.Fatal(err)
				}
				want := ui.DefaultDarkTheme().WithFocusColor(preset).Color("focus")
				drawn := assertColorWithin(t, frame, want, target.id, target.row)
				if drawn == 0 {
					t.Errorf("preset %s did not color focused %s", preset, target.id)
				}
			}
		})
	}
}

func assertColorWithin(t *testing.T, frame values.Frame, rgb, widgetID, rowText string) int {
	t.Helper()
	rect, ok := frame.Layout().RectOf(widgetID)
	if !ok {
		t.Fatalf("no rectangle for %q", widgetID)
	}
	width := frame.Size().Width
	fg, bg := rgbSGR(t, "38", rgb), rgbSGR(t, "48", rgb)
	count := 0
	for y, line := range frame.Lines() {
		row := buffer.New(width, 1)
		row.SetLine(0, line)
		for x := range width {
			cell := focusCell(row, x, width)
			if !strings.Contains(cell, fg) && !strings.Contains(cell, bg) {
				continue
			}
			count++
			if x < rect.X || x >= rect.X+rect.W || y < rect.Y || y >= rect.Y+rect.H ||
				(rowText != "" && !strings.Contains(StripEscapes(line), rowText)) {
				t.Fatalf("exclusive color %s escaped %s %q at (%d, %d)", rgb, widgetID, rowText, x, y)
			}
		}
	}
	return count
}

func TestPaintInputFocusKeepsTransparentGutterAndTextGeometry(t *testing.T) {
	size := values.Size{Width: 20, Height: 1}
	node := ui.ViewNode{ID: "input", Kind: ui.KindInput, Focusable: true, Props: map[string]any{"value": "Alice", "cursor": 2}}
	active := &focusSetting{choice: "cyan"}
	screen := values.NewScreen(values.NewPage(values.PageSpec{}), "", size)
	result := NewWithSettings(active)
	theme := ui.DefaultDarkTheme().WithFocusColor(active.choice)
	for _, focused := range []bool{false, true} {
		focusID, gutter, bodyTone := "", " ", "input"
		if focused {
			focusID, gutter, bodyTone = node.ID, "▎", "input.focus"
		}
		tree := viewtree.New(node, focusID, nil, nil, screen)
		frame, err := result.Paint(tree, values.RenderTarget{Surface: values.SurfaceTerminal, Size: size})
		if err != nil {
			t.Fatal(err)
		}
		plain := strings.TrimRight(StripEscapes(frame.String()), " ")
		if plain != gutter+"Alice" {
			t.Errorf("focused=%t: text shifted, got %q", focused, plain)
		}
		row := buffer.New(size.Width, 1)
		row.SetLine(0, frame.String())
		if got := focusCell(row, 0, size.Width); !focused && got != " " {
			t.Errorf("unfocused gutter is not transparent: %q", got)
		}
		if got, expected := focusCell(row, 1, size.Width), rgbSGR(t, "48", theme.Tone(bodyTone).Bg); !strings.Contains(got, expected) {
			t.Errorf("focused=%t: input background %q lacks %s", focused, got, expected)
		}
		x, y, shape := frame.Cursor()
		if focused && (x != 3 || y != 0 || shape != "bar") || !focused && shape != "hidden" {
			t.Errorf("focused=%t: cursor at %d,%d (%s)", focused, x, y, shape)
		}
	}
}

func focusCell(row *buffer.Buffer, x, width int) string {
	cell := buffer.New(1, 1)
	cell.Blit(row, layout.Rect{X: -x, W: width, H: 1})
	return cell.String()
}

func rgbSGR(t *testing.T, channel, rgb string) string {
	t.Helper()
	n, err := strconv.ParseUint(strings.TrimPrefix(rgb, "#"), 16, 24)
	if err != nil {
		t.Fatalf("invalid theme RGB %q: %v", rgb, err)
	}
	return fmt.Sprintf("%s;2;%d;%d;%d", channel, n>>16, n>>8&255, n&255)
}
