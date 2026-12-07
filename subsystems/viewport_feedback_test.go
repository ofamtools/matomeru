package subsystems_test

import (
	"encoding/json"
	"fmt"
	"testing"

	"ofam.dev/matomeru/subsystems/values"
)

func TestViewportChordAndResizeReturnFrameMatchingState(t *testing.T) {
	_, prototype := openPrototypeStore(t)
	titles := make([]string, 100)
	for i := range titles {
		titles[i] = fmt.Sprintf("row %02d", i)
	}
	initial := vimStep(t, prototype, vimScreen(values.NewNav("rows", vimRows(titles...))), "f12", "ctrl+f", "ctrl+d")
	for _, keys := range [][]string{{"z", "z"}, {"z", "b"}, {"g", "L"}} {
		t.Run(keys[0]+keys[1], func(t *testing.T) {
			screen := vimStep(t, prototype, initial, keys[0])
			for _, step := range []struct {
				key    string
				height int
			}{{keys[1], 24}, {"f12", 30}} {
				next, frame, _, err := prototype.Step(screen, values.KeyEvent{Key: step.key, Text: step.key}, values.RenderTarget{Surface: values.SurfaceJSON, Size: values.Size{Width: 80, Height: step.height}})
				if err != nil {
					t.Fatal(err)
				}
				assertViewportFrame(t, next, frame)
				region, _ := next.Top().Page().FocusedRegion()
				_, changed := region.Reflow(frame.Layout())
				if changed {
					t.Fatal("returned frame still requires viewport reflow")
				}
				screen = next
			}
		})
	}
}

type viewportJSONNode struct {
	Props    map[string]any     `json:"props"`
	Children []viewportJSONNode `json:"children"`
}

func assertViewportFrame(t *testing.T, screen values.Screen, frame values.Frame) {
	t.Helper()
	var document struct {
		Root viewportJSONNode `json:"root"`
	}
	if err := json.Unmarshal(frame.Bytes(), &document); err != nil {
		t.Fatal(err)
	}
	var table *viewportJSONNode
	var walk func(*viewportJSONNode)
	walk = func(node *viewportJSONNode) {
		if _, ok := node.Props["rowRefs"]; ok {
			table = node
		}
		for i := range node.Children {
			walk(&node.Children[i])
		}
	}
	walk(&document.Root)
	if table == nil {
		t.Fatal("frame has no collection table")
	}
	window := vimWindow(t, screen)
	refs := table.Props["rowRefs"].([]any)
	want := fmt.Sprintf("task:%d", window.Offset)
	if len(refs) == 0 || refs[0] != want {
		t.Fatalf("frame starts at %v; state offset=%d", refs, window.Offset)
	}
	if selected := int(table.Props["selected"].(float64)); selected != window.Cursor-window.Offset {
		t.Fatalf("frame selected=%d; state=%+v", selected, window)
	}
	if len(refs) != min(window.Height, window.Total-window.Offset) {
		t.Fatalf("frame row count=%d; state=%+v", len(refs), window)
	}
}
