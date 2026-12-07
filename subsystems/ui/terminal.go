package ui

import (
	"fmt"

	"ofam.dev/matomeru/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func terminalContents(in values.ViewInput) ([]string, values.Map, []ochazukeui.Badge) {
	cursor := values.Map{"x": 0, "y": 0, "shape": "hidden"}
	var badges []ochazukeui.Badge
	switch {
	case in.TerminalInput:
		badges = append(badges, ochazukeui.Badge{Text: "INPUT", Tone: "accent"})
	case values.Args(in.Params).String("terminalMode", "") == values.TerminalLeaderMode:
		badges = append(badges, ochazukeui.Badge{Text: "LEADER", Tone: "accent"})
	}
	buffer := in.Terminal
	if buffer == nil {
		lines := []string{"Waiting for the pane's terminal."}
		if in.Record != nil {
			if status := in.Record.Field("runStatus").DisplayText(); status != "" {
				lines = append(lines, "Pane status: "+status)
			}
		}
		return append(lines, "Press i to type or n to launch a shell."), cursor, badges
	}
	switch {
	case buffer.Error() != "":
		badges = append(badges, ochazukeui.Badge{Text: "ERROR", Tone: "error"})
	case buffer.Running():
		badges = append(badges, ochazukeui.Badge{Text: "LIVE", Tone: "success"})
	default:
		badges = append(badges, ochazukeui.Badge{Text: "EXITED", Tone: "muted"})
	}
	if hook := buffer.HookState(); hook != "" {
		badges = append(badges, ochazukeui.Badge{Text: hook, Tone: "muted"})
	}
	if offset := buffer.ScrollOffset(); offset > 0 {
		badges = append(badges, ochazukeui.Badge{Text: fmt.Sprintf("SCROLL -%d", offset), Tone: "warning"})
	}
	height := in.TerminalSize.Height
	if height <= 0 {
		height = buffer.Size().Height
	}
	lines := buffer.VisibleLines(height)
	if buffer.Error() != "" && !buffer.HasContent() {
		return []string{buffer.Error(), "Press n to launch a shell."}, cursor, badges
	}
	if !buffer.Running() && !buffer.HasContent() {
		return []string{"The pane has exited.", "Press n to launch a shell."}, cursor, badges
	}
	width := in.TerminalSize.Width
	if width <= 0 {
		width = buffer.Size().Width
	}
	if x, y, visible := buffer.VisibleCursor(height); visible && x >= 0 && x < width && in.TerminalInput {
		cursor = values.Map{"x": x, "y": y, "shape": "block"}
	}
	return lines, cursor, badges
}
