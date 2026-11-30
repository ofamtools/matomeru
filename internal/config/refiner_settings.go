package config

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"ofam.dev/ochazuke/config"
)

const RefinerPreviewPromptKey = "refiner.previewPrompt"
const DefaultRefinerPreviewPrompt = true

// The refiner setting keys and defaults: the one source the app's settings
// registry and headless clients (CLI, MCP) both read.
const (
	RefinerAgentProfileKey  = "refiner.agentProfile"
	RefinerPromptSegmentKey = "refiner.promptSegment"
	RefinerAutoAcceptKey    = "refiner.autoAccept"
	RefinerFoldOriginalsKey = "refiner.foldOriginals"

	DefaultRefinerAgentProfile  = "refiner-default"
	DefaultRefinerPromptSegment = "refiner"
	DefaultRefinerAutoAccept    = false
	DefaultRefinerFoldOriginals = true
)

// DefaultRefinerSettings returns the refiner settings with every default.
func DefaultRefinerSettings() RefinerSettings {
	return RefinerSettings{
		AgentProfile:  DefaultRefinerAgentProfile,
		PromptSegment: DefaultRefinerPromptSegment,
		AutoAccept:    DefaultRefinerAutoAccept,
		FoldOriginals: DefaultRefinerFoldOriginals,
	}
}

// RefinerSettings holds the dispatch and settlement settings for headless clients.
type RefinerSettings struct {
	AgentProfile  string
	PromptSegment string
	AutoAccept    bool
	FoldOriginals bool
}

// LoadRefinerSettings reads the refiner settings from dir/settings.json.
func LoadRefinerSettings(dir string) (RefinerSettings, error) {
	var raw []byte
	if dir != "" {
		var err error
		raw, err = os.ReadFile(filepath.Join(dir, "settings.json"))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return RefinerSettings{}, err
		}
	}
	settings, err := config.LoadSettings(raw, nil)
	if err != nil {
		return RefinerSettings{}, err
	}
	def := DefaultRefinerSettings()
	return RefinerSettings{
		AgentProfile:  cmp.Or(strings.TrimSpace(settings.String(RefinerAgentProfileKey, "")), def.AgentProfile),
		PromptSegment: settings.String(RefinerPromptSegmentKey, def.PromptSegment),
		AutoAccept:    settings.Bool(RefinerAutoAcceptKey, def.AutoAccept),
		FoldOriginals: settings.Bool(RefinerFoldOriginalsKey, def.FoldOriginals),
	}, nil
}

// CompleteRefinerDispatch checks that the requested profile was selected and
// uses its own system prompt when no segment was requested.
func CompleteRefinerDispatch(dispatch ComposedDispatch, profileID string) (ComposedDispatch, error) {
	if dispatch.Profile.ID != profileID || strings.TrimSpace(dispatch.Profile.Harness) == "" {
		return dispatch, fmt.Errorf("refiner: profile %q must exist and specify an agent harness", profileID)
	}
	if dispatch.SegmentID == "" {
		dispatch.Prompt = joinNonEmpty(dispatch.SystemPrompt, dispatch.Prompt)
	}
	return dispatch, nil
}
