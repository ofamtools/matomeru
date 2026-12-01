package app

import (
	"slices"
	"testing"

	"ofam.dev/ochazuke/core"
)

func TestActionsOfListsAliasKeys(t *testing.T) {
	rows := []core.Binding{
		{Mode: ModeNormal, Keys: []string{"esc"}, Command: "test.close"},
		{Keys: []string{"ctrl+["}, As: "esc", Widget: true},
	}
	for _, info := range ActionsOf(rows, []core.CommandSpec{{ID: "test.close", Description: "close"}}) {
		if info.ID == "test.close" {
			if !slices.Contains(info.Keys, "esc") || !slices.Contains(info.Keys, "ctrl+[") {
				t.Fatalf("keys = %v, want esc and ctrl+[", info.Keys)
			}
			return
		}
	}
	t.Fatal("test.close not listed")
}
