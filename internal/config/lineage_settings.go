package config

import (
	"errors"
	"os"
	"path/filepath"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/config"
)

// The lineage setting keys and defaults: where rewritten, split, joined and
// refined tasks land, and whether the authoring pane is related.
const (
	LineageJoinPlacementKey     = "lineage.joinPlacement"
	LineagePlaceAtSourceKey     = "lineage.placeAtSource"
	LineageRelateAuthorPaneKey  = "lineage.relateAuthorPane"
	DefaultLineageJoinPlacement = data.JoinPlacementFirst
	DefaultLineagePlaceAtSource = true
	DefaultLineageRelateAuthor  = true
)

// LineageJoinPlacements lists the values of lineage.joinPlacement, default first.
var LineageJoinPlacements = []string{data.JoinPlacementFirst, data.JoinPlacementShared}

// LineageSettings are the lineage settings for headless clients.
type LineageSettings struct {
	JoinPlacement    string
	PlaceAtSource    bool
	RelateAuthorPane bool
}

// DefaultLineageSettings returns every lineage setting at its default.
func DefaultLineageSettings() LineageSettings {
	return LineageSettings{JoinPlacement: DefaultLineageJoinPlacement, PlaceAtSource: DefaultLineagePlaceAtSource, RelateAuthorPane: DefaultLineageRelateAuthor}
}

// LoadLineageSettings reads the lineage settings from dir/settings.json.
func LoadLineageSettings(dir string) (LineageSettings, error) {
	var raw []byte
	if dir != "" {
		var err error
		raw, err = os.ReadFile(filepath.Join(dir, "settings.json"))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return LineageSettings{}, err
		}
	}
	settings, err := config.LoadSettings(raw, nil)
	if err != nil {
		return LineageSettings{}, err
	}
	return NewLineageSettings(settings.String, settings.Bool), nil
}

// NewLineageSettings reads the settings through any string and bool lookup.
func NewLineageSettings(str func(string, string) string, flag func(string, bool) bool) LineageSettings {
	def := DefaultLineageSettings()
	return LineageSettings{
		JoinPlacement:    str(LineageJoinPlacementKey, def.JoinPlacement),
		PlaceAtSource:    flag(LineagePlaceAtSourceKey, def.PlaceAtSource),
		RelateAuthorPane: flag(LineageRelateAuthorPaneKey, def.RelateAuthorPane),
	}
}

// Options returns the data-layer options for one write: fold is
// refiner.foldOriginals, pane the authoring pane.
func (s LineageSettings) Options(fold bool, pane string) data.LineageOptions {
	if !s.RelateAuthorPane {
		pane = ""
	}
	return data.LineageOptions{PlaceAtSource: s.PlaceAtSource, JoinPlacement: s.JoinPlacement, Fold: fold, Pane: pane}
}
