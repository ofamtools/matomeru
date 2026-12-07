package subsystems

import (
	"time"

	"ofam.dev/matomeru/subsystems/notifications"
	"ofam.dev/matomeru/subsystems/records"
	"ofam.dev/matomeru/subsystems/scheduling"
	"ofam.dev/matomeru/subsystems/values"
)

// Settings of the debounced explorer preview, with their defaults.
const (
	// A zero delay loads at once in the same turn.
	settingPreviewDelay    = "explorer.previewDelayMs"
	defaultPreviewDelay    = 100
	settingPreviewPageSize = "explorer.previewPageSize"
)

// PreviewBridge connects preview scheduling to the first-page records query.
type PreviewBridge struct {
	records  *records.Records
	settings values.SettingsReader
}

func (p *Prototype) previewBridge() PreviewBridge {
	return PreviewBridge{records: p.Records(), settings: p.settings}
}

func (b PreviewBridge) settingInt(key string, fallback int) int {
	if b.settings == nil {
		return fallback
	}
	return b.settings.Int(key, fallback)
}

func (p *Prototype) syncPreviews(screen values.Screen) (values.Screen, []values.Effect) {
	return p.previewBridge().Sync(screen)
}

func (p *Prototype) settlePreview(screen values.Screen, ev values.SettleEvent) values.Screen {
	return p.previewBridge().Settle(screen, ev)
}

// Sync updates followers and delivers their settle effects in this turn when
// there is no delay.
func (b PreviewBridge) Sync(screen values.Screen) (values.Screen, []values.Effect) {
	delay := time.Duration(b.settingInt(settingPreviewDelay, defaultPreviewDelay)) * time.Millisecond
	screen, effects := screen.SyncPreviews(delay)
	effects = scheduling.DeliverImmediate(effects, func(effect values.Effect) {
		screen = b.Settle(screen, effect.AsSettleEvent())
	})
	return screen, effects
}

// Settle loads the first page only while the request still matches the follower.
func (b PreviewBridge) Settle(screen values.Screen, ev values.SettleEvent) values.Screen {
	if !screen.AcceptsPreviewSettle(ev) {
		return screen
	}
	set, err := b.firstPage(ev.Kind)
	return showPreview(screen, ev, set, err)
}

func (b PreviewBridge) firstPage(kind string) (values.RecordSet, error) {
	size := b.settingInt(settingPreviewPageSize, values.DefaultPageSize)
	return b.records.Query(values.QuerySpec{Kind: kind, Page: values.NewPagination(1, size)})
}

func showPreview(screen values.Screen, ev values.SettleEvent, set values.RecordSet, err error) values.Screen {
	if err != nil {
		return screen.Notify(notifications.ErrorToast(err))
	}
	return screen.SettlePreview(ev, set)
}
