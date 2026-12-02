package app

import (
	"ofam.dev/matomeru/data"
)

func newTerminalBindingArgs() map[string]any {
	return map[string]any{
		"kind":     data.KindPane,
		"defaults": map[string]any{"harness": "zsh"},
		"submit":   true,
	}
}

func newAgentBindingArgs() map[string]any {
	return map[string]any{
		"kind":           data.KindPane,
		"title":          "New Agent",
		"excludeChoices": map[string]any{"harness": []string{"zsh"}},
	}
}
