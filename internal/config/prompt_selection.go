package config

import (
	"fmt"
	"strings"
)

// PromptSelection configures a prompt for a caller that opts into individual
// catalog entries, with no implicit default segment or profile.
type PromptSelection struct {
	ProfileID string
	Override  string
}

// ComposeSelected applies the selected segment and profile to an existing
// handoff. The template may position the handoff, and plain text goes before it.
func (c AgentCatalogs) ComposeSelected(segmentID string, tags []string, rawPrompt string, selection PromptSelection) (ComposedDispatch, error) {
	var d ComposedDispatch
	var seg PromptSegment
	var err error
	if segmentID = strings.TrimSpace(segmentID); segmentID != "" {
		if selected, ok := c.Segments.Get(segmentID); ok && !selected.Disabled {
			seg = selected
		} else {
			err = fmt.Errorf("%w %q", ErrUnknownSegment, segmentID)
			d.Warnings = append(d.Warnings, err.Error())
		}
	}
	if seg.PromptTemplate != "" && !strings.Contains(seg.PromptTemplate, PlaceholderPrompt) {
		seg.PromptTemplate = joinNonEmpty(seg.PromptTemplate, PlaceholderPrompt)
	}
	if override := strings.TrimSpace(selection.Override); override != "" {
		if strings.Contains(override, PlaceholderPrompt) {
			seg.PromptTemplate = override
		} else {
			template := seg.PromptTemplate
			if template == "" {
				template = PlaceholderPrompt
			}
			seg.PromptTemplate = joinNonEmpty(override, template)
		}
	}
	return composeSegment(seg, tags, rawPrompt, c.Segments, c.Profiles, false, selection.ProfileID, d), err
}
