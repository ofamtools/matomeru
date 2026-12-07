package decks

import (
	"encoding/json"
	"fmt"
	"strings"

	"ofam.dev/matomeru/subsystems/values"
)

func entryProperties(spec EntrySpec, defaultActions []ActionChoice, position int) (values.Map, error) {
	if err := validateActions(spec.Actions); err != nil {
		return nil, err
	}
	choices := spec.Actions
	if len(choices) == 0 {
		choices = defaultActions
	}
	if err := validateDecision(choices, spec.Decision); err != nil {
		return nil, err
	}
	actions, err := json.Marshal(spec.Actions)
	if err != nil {
		return nil, err
	}
	meta, err := json.Marshal(spec.Meta)
	if err != nil {
		return nil, fmt.Errorf("%w: entry metadata: %w", ErrInvalid, err)
	}
	fields := values.Map{
		"title": spec.Title, "subtitle": spec.Subtitle, "description": spec.Description,
		"groupKey": spec.GroupKey, "position": position, "meta": string(meta),
		"actions": string(actions), "decision": spec.Decision, "notes": spec.Notes,
		"addedByOwner": spec.AddedByOwner,
	}
	if spec.ID != "" {
		fields["id"] = spec.ID
	}
	return fields, nil
}

func (patch EntryPatch) properties(deck Deck, entry DeckEntry) (values.Map, error) {
	if patch.GroupKey != nil && !deck.hasGroup(*patch.GroupKey) {
		return nil, unknownGroup(*patch.GroupKey)
	}
	if patch.Decision != nil {
		if err := validateDecision(entry.Actions(), *patch.Decision); err != nil {
			return nil, err
		}
	}
	fields := values.Map{}
	for field, value := range map[string]*string{
		"title": patch.Title, "groupKey": patch.GroupKey,
		"decision": patch.Decision, "notes": patch.Notes,
	} {
		if value != nil && entry.record.Field(field).DisplayText() != *value {
			fields[field] = *value
		}
	}
	return fields, nil
}

func validateActions(choices []ActionChoice) error {
	seen := make(map[string]bool, len(choices))
	for _, choice := range choices {
		if strings.TrimSpace(choice.ID) == "" || seen[choice.ID] {
			return fmt.Errorf("%w: empty or duplicate action ID %q", ErrInvalid, choice.ID)
		}
		seen[choice.ID] = true
	}
	return nil
}

func validateDecision(choices []ActionChoice, decision string) error {
	if decision == "" {
		return nil
	}
	if _, valid := actionByID(choices, decision); !valid {
		return fmt.Errorf("%w: unknown action %q", ErrInvalid, decision)
	}
	return nil
}

func validateGroup(group GroupSpec, exists bool) error {
	if strings.TrimSpace(group.Key) == "" || exists {
		return fmt.Errorf("%w: empty or duplicate group key %q", ErrInvalid, group.Key)
	}
	return nil
}

func unknownGroup(group string) error {
	return fmt.Errorf("%w: unknown group %q", ErrInvalid, group)
}
