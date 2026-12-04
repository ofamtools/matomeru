package app

import (
	_ "embed"
	"encoding/json"
	"slices"
	"strings"
	"sync"

	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/layout"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/bindings"
	"ofam.dev/ochazuke/widgets/modal"
	"ofam.dev/ochazuke/widgets/picker"
)

// helpTreeID is the bindings help outline's node and filter ID.
const helpTreeID = "bindings.help"

//go:embed help_labels.json
var helpLabelsJSON []byte

// helpLabels are ochazuke's section labels with app/help_labels.json on top.
var helpLabels = sync.OnceValue(func() bindings.HelpLabels {
	var over bindings.HelpLabels
	if err := json.Unmarshal(helpLabelsJSON, &over); err != nil {
		panic("app/help_labels.json: " + err.Error()) // embedded; TestHelpOutline reads it
	}
	return bindings.DefaultHelpLabels().Merge(over)
})

// helpOptions reads the help settings (ui.helpGroupByVerb, ui.helpOrder,
// ui.helpShowOverridden).
func (a *App) helpOptions() bindings.HelpOptions {
	o := bindings.DefaultHelpOptions()
	if a.cfg == nil || a.cfg.Settings == nil {
		return o
	}
	o.GroupByVerb = a.cfg.Settings.Bool(SetHelpGroupByVerb, o.GroupByVerb)
	o.Order = a.cfg.Settings.String(SetHelpOrder, o.Order)
	o.ShowOverridden = a.cfg.Settings.Bool(SetHelpShowOverridden, o.ShowOverridden)
	return o
}

// helpSources are the queries a key press resolves with here: the current
// context chain and mode, and in the terminal also the leader layer, its
// trigger keys in front.
func (a *App) helpSources(s core.State) []bindings.HelpSource {
	modalID := ""
	if n := len(s.Modals); n > 0 {
		modalID = s.Modals[n-1].ID
	}
	q := core.KeyQuery{
		Chain: ui.ContextChain(a.View(s), s.ActiveFrame().FocusID, a.Shell.AppFacts(s)),
		Mode:  a.Engine.Mode(s),
		Input: core.InputState{Count: s.Input.Count},
		Modal: modalID,
	}
	sources := []bindings.HelpSource{{Query: q}}
	if q.Mode == ModeTerminal {
		if lb, ok := terminalLayerBinding(a.bind.bindings); ok {
			lq := q
			lq.Input.Layer = lb.Layer
			sources = append(sources, bindings.HelpSource{Query: lq, KeyPrefix: strings.Join(lb.Keys, " ") + " "})
		}
	}
	return sources
}

// helpOpen opens the bindings help: an outline of every key that applies
// here, sections in context-chain order (bindings.NewHelp), in the one
// content modal. enter (picker.confirm) runs the focused row's verb; /
// (picker.filter.start) filters the outline with the app's filter.
func (a *App) helpOpen(s core.State, _ core.Command) core.StepResult {
	h := bindings.NewHelp(a.bind.Keymap, a.helpSources(s), helpLabels(), a.helpOptions())
	a.nav.help = h
	title := "Bindings · " + a.bind.Keymap.ModeLabel(a.Engine.Mode(s))
	return core.Next(a.pushModal(s, modal.NewContent(modal.ContentSpec{
		ID:    "help",
		Scope: "help",
		ModeFunc: func() string {
			if a.nav != nil && a.nav.filterTarget == helpTreeID {
				return ModeFilter
			}
			return ModePicker
		},
		Title:        title,
		WidthPct:     80,
		HeightPct:    80,
		InitialFocus: helpTreeID,
		Render: func(_, height int, _ string) []ui.ViewNode {
			if height > 4 {
				h.Tree.PageSize = height - 4
			}
			a.registerTreeFilterable(helpTreeID, h.Tree)
			v := h.View(helpTreeID)
			v.Box = layout.Constraints{Flex: 1}
			return []ui.ViewNode{v}
		},
		OnCommand: func(cmd core.Command, _ string) modal.Result {
			return a.helpCommand(h, cmd)
		},
		OnClose: func(modal.CloseReason) {
			if a.nav.filterTarget == helpTreeID {
				a.nav.filterTarget, a.nav.filterSpec = "", nil
			}
			a.clearFilter(helpTreeID)
			a.nav.help = nil
		},
	})))
}

// helpCommand runs the picker verbs the help's mode (picker) binds on the
// outline: enter runs the focused row's verb, / starts the app's filter on
// it, tab cycles the match mode; motions, folds and marks go to the tree.
func (a *App) helpCommand(h *bindings.Help, cmd core.Command) modal.Result {
	switch {
	case cmd.ID == picker.CmdConfirm:
		e, ok := h.Focused()
		if !ok || e.Binding.Command == "" {
			return modal.Result{Handled: true}
		}
		return modal.Result{Handled: true, Close: true, CloseReason: modal.CloseSubmit,
			Emit: []core.Command{{ID: e.Binding.Command, Args: staticBindingArgs(e.Binding.Args), Source: "help", Actor: User}}}
	case cmd.ID == picker.CmdFilterStart:
		return modal.Result{Handled: true, Emit: []core.Command{{ID: CmdFilterStart, Source: "help", Actor: User}}}
	case cmd.ID == picker.CmdModeCycle:
		h.Tree.CycleMatchMode()
		return modal.Result{Handled: true}
	case cmd.ID == modal.CmdCancel:
		return modal.Result{}
	}
	if h.Tree.HandleCommand(cmd) {
		return modal.Result{Handled: true}
	}
	return modal.Result{}
}

// helpLists reports whether the open help has a row, not overridden, that
// runs command on keys.
func (a *App) helpLists(keys, command string) bool {
	if a.nav == nil || a.nav.help == nil {
		return false
	}
	_, ok := a.nav.help.Find(func(e bindings.HelpEntry) bool {
		return !e.Overridden && e.Binding.Command == command && slices.Contains(e.Keys, keys)
	})
	return ok
}
