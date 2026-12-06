package subsystems

import (
	"time"

	"ofam.dev/matomeru/subsystems/values"
)

// Settings of the debounced explorer preview, with their defaults.
const (
	// settingPreviewDelay ("explorer.previewDelayMs") is how long the
	// selection must rest before the preview loads. 0 loads at once, in the
	// same Step, with no debounce.
	settingPreviewDelay = "explorer.previewDelayMs"
	defaultPreviewDelay = 100
	// settingPreviewPageSize ("explorer.previewPageSize") is how many rows
	// the preview loads: page 1 of the noun, never more.
	settingPreviewPageSize = "explorer.previewPageSize"
)

func (p *Prototype) settingInt(key string, fallback int) int {
	if p.settings == nil {
		return fallback
	}
	return p.settings.Int(key, fallback)
}

// syncPreviews brings every debounced preview on screen in line with the
// selection it follows. No records are read: a warm cached page shows at
// once, any other noun becomes pending and yields one previewSettle Effect.
// With a zero delay the pending preview is settled here instead.
func (p *Prototype) syncPreviews(screen values.Screen) (values.Screen, []values.Effect) {
	delay := time.Duration(p.settingInt(settingPreviewDelay, defaultPreviewDelay)) * time.Millisecond
	screen, effects := screen.SyncPreviews(delay)
	if delay > 0 {
		return screen, effects
	}
	for _, fx := range effects {
		screen = p.settlePreview(screen, values.SettleEvent{RegionID: fx.NodeID, Kind: fx.Ref.Kind, Token: fx.Token})
	}
	return screen, nil
}

// settlePreview loads page 1 of ev.Kind into the preview region that is
// still waiting on ev.Token: one query, LIMIT page size OFFSET 0. An event
// whose token or kind is no longer the pending one is stale and is dropped
// without reading anything.
func (p *Prototype) settlePreview(screen values.Screen, ev values.SettleEvent) values.Screen {
	region, ok := screen.Top().Page().RegionByID(ev.RegionID)
	if !ok {
		return screen
	}
	kind, _, token, pending := region.PendingPreview()
	if !pending || kind != ev.Kind || token != ev.Token {
		return screen
	}
	size := p.settingInt(settingPreviewPageSize, values.DefaultPageSize)
	set, err := p.Records.Query(values.QuerySpec{Kind: ev.Kind, Page: &values.PageRequest{Number: 1, Size: size}})
	if err != nil {
		return screen.Notify(values.Toast{Message: err.Error(), Tone: "error"})
	}
	return screen.UpdateRegion(ev.RegionID, func(r values.Region) values.Region {
		settled, _ := r.SettlePreview(ev.Kind, ev.Token, set)
		return settled
	})
}
