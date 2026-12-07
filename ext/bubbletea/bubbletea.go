// Package bubbletea connects standalone subsystem hosts to Bubble Tea v2.
package bubbletea

import (
	"time"

	tea "charm.land/bubbletea/v2"
	ochazuketea "ofam.dev/ochazuke/tea"
)

type (
	Cmd           = tea.Cmd
	Cursor        = tea.Cursor
	KeyPressMsg   = tea.KeyPressMsg
	Model         = tea.Model
	Msg           = tea.Msg
	PasteMsg      = tea.PasteMsg
	View          = tea.View
	WindowSizeMsg = tea.WindowSizeMsg
)

// KeyName returns the canonical binding key as named by Ochazuke.
func KeyName(msg KeyPressMsg) string { return ochazuketea.KeyName(tea.Key(msg)) }

func NewView(content string) View { return tea.NewView(content) }

// NewCursor maps a rendered cursor shape onto the host terminal cursor.
func NewCursor(x, y int, shape string) *Cursor {
	cursor := tea.NewCursor(x, y)
	switch shape {
	case "block":
		cursor.Shape = tea.CursorBlock
	case "bar":
		cursor.Shape = tea.CursorBar
	case "underline":
		cursor.Shape = tea.CursorUnderline
	default:
		return nil
	}
	return cursor
}

func Batch(cmds ...Cmd) Cmd { return tea.Batch(cmds...) }

func Tick(delay time.Duration, fn func(time.Time) Msg) Cmd { return tea.Tick(delay, fn) }

func Quit() Msg { return tea.Quit() }

// Run hosts the model until the program exits.
func Run(model Model) (Model, error) { return tea.NewProgram(model).Run() }
