package config

import (
	"cmp"
	"os"
	"path/filepath"
	"strings"

	"ofam.dev/ochazuke/config"
)

// QueueDispatchSegmentKey names the prompt segment every queue dispatch is
// composed with when the queue record names none. The built-in
// "queue_orchestration" segment tells the agent it orchestrates the batch and
// groups related tasks before dispatching subagents. Blank sends the handoff
// as it is.
const (
	QueueDispatchSegmentKey     = "queue.dispatchSegment"
	DefaultQueueDispatchSegment = "queue_orchestration"
)

// QueueDispatchSegment reads the setting through any string lookup.
func QueueDispatchSegment(str func(string, string) string) string {
	if str == nil {
		return DefaultQueueDispatchSegment
	}
	return strings.TrimSpace(str(QueueDispatchSegmentKey, DefaultQueueDispatchSegment))
}

// LoadQueueDispatch reads dir's agent catalogs and queue.dispatchSegment
// setting; an empty dir gives the built-ins and the default segment.
func LoadQueueDispatch(dir string) (AgentCatalogs, string) {
	cats, _ := LoadAgentCatalogs(dir)
	var raw []byte
	if strings.TrimSpace(dir) != "" {
		if b, err := os.ReadFile(filepath.Join(dir, "settings.json")); err == nil {
			raw = b
		}
	}
	settings, err := config.LoadSettings(raw, nil)
	if err != nil {
		return cats, DefaultQueueDispatchSegment
	}
	return cats, QueueDispatchSegment(settings.String)
}

// QueueDispatchPrompt is the one composer of a queue batch prompt: the
// queue's own segment (else the setting's segment), profile and override
// over the handoff body. With no segment, profile or override the body comes
// back unchanged.
func (c AgentCatalogs) QueueDispatchPrompt(settingSegment, queueSegment string, selection PromptSelection, body string) ComposedDispatch {
	segment := cmp.Or(strings.TrimSpace(queueSegment), strings.TrimSpace(settingSegment))
	if cmp.Or(segment, selection.ProfileID, selection.Override) == "" {
		return ComposedDispatch{Prompt: body}
	}
	d, _ := c.ComposeSelected(segment, nil, body, selection)
	return d
}
