package data

import (
	"slices"
	"strings"

	"ofam.dev/ochazuke/core"
)

// Prompt status and source values for KindPrompt records.
const (
	PromptStatusDraft = "draft"
	PromptStatusReady = "ready"

	PromptSourceCompose    = "compose"
	PromptSourceDictation  = "dictation"
	PromptSourceDerive     = "derive"
	PromptSourceGenerated  = "generated"
	PromptSourceSchedule   = "schedule"
	PromptSourceHook       = "hook"
	PromptSourceTranscript = "transcript"

	promptTitleMaxRunes = 72
)

// PromptSources lists the valid prompt origins.
var PromptSources = []string{PromptSourceCompose, PromptSourceDictation, PromptSourceDerive, PromptSourceGenerated,
	PromptSourceSchedule, PromptSourceHook, PromptSourceTranscript}

// Delivery status and mode values for KindDelivery records.
const (
	DeliveryStatusQueued     = "queued"
	DeliveryStatusDispatched = "dispatched"
	DeliveryStatusDelivered  = "delivered"
	DeliveryStatusFailed     = "failed"
	DeliveryStatusCancelled  = "cancelled"

	DeliveryModeImmediate = "immediate"
	DeliveryModeQueued    = "queued"
	DeliveryModeSpawn     = "spawn"
	DeliveryModeInterrupt = "interrupt"
	DeliveryModeTyped     = "typed"
)

// CaptureTitleFromBody is the old name of PromptTitleFromBody, kept for one release.
func CaptureTitleFromBody(body string) string { return PromptTitleFromBody(body) }

// PromptTitleFromBody derives a concise single-line title from a prompt's body.
func PromptTitleFromBody(body string) string {
	for _, raw := range strings.Split(body, "\n") {
		line := strings.TrimSpace(raw)
		line = strings.TrimLeft(line, "#*- ")
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		rs := []rune(line)
		if len(rs) > promptTitleMaxRunes {
			return strings.TrimSpace(string(rs[:promptTitleMaxRunes-1])) + "…"
		}
		return line
	}
	return "Untitled prompt"
}

// SortPinnedPanes filters to pinned panes and sorts them deterministically:
// newest pinnedAt first, then newest promptedAt, then CreatedAt, then ID.
func SortPinnedPanes(records []Record) []Record {
	var pinned []Record
	for _, rec := range records {
		if rec.Bool("pinned") {
			pinned = append(pinned, rec)
		}
	}
	slices.SortStableFunc(pinned, func(a, b Record) int {
		if cmp := b.Time("pinnedAt").Compare(a.Time("pinnedAt")); cmp != 0 {
			return cmp
		}
		if cmp := b.Time("promptedAt").Compare(a.Time("promptedAt")); cmp != 0 {
			return cmp
		}
		if cmp := b.CreatedAt.Compare(a.CreatedAt); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.ID, b.ID)
	})
	return pinned
}

// IsPaneRef reports whether ref addresses a pane record.
func IsPaneRef(ref core.Ref) bool { return ref.Kind == KindPane && ref.ID != "" }

// IsTaskRef reports whether ref addresses a task record.
func IsTaskRef(ref core.Ref) bool { return ref.Kind == KindTask && ref.ID != "" }

// IsPromptRef reports whether ref addresses a prompt record.
func IsPromptRef(ref core.Ref) bool { return ref.Kind == KindPrompt && ref.ID != "" }
