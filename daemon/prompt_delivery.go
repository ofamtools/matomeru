package daemon

import (
	"context"
	"path/filepath"
	"time"

	"ofam.dev/matomeru/harness"
)

// PromptDelivery returns the submit function mcpui.PaneTools uses (pane.send,
// pane.spawn fallback): harness.DeliverPrompt with the harness's delivery data
// from configDir's harnesses.json, aborting before Enter when ctx is done.
func PromptDelivery(configDir string) func(ctx context.Context, harnessID, text string, write func([]byte) error) error {
	return func(ctx context.Context, harnessID, text string, write func([]byte) error) error {
		d := loadDelivery(configDir, harnessID)
		d.Check = ctx.Err
		sleep := func(dur time.Duration) {
			select {
			case <-time.After(dur):
			case <-ctx.Done():
			}
		}
		return harness.DeliverPrompt(write, sleep, text, d)
	}
}

func loadDelivery(configDir, harnessID string) harness.Delivery {
	var cfg harness.FileConfig
	if configDir != "" {
		if loaded, err := harness.LoadFile(filepath.Join(configDir, "harnesses.json")); err == nil {
			cfg = loaded
		}
	}
	return harness.DeliveryForID(harnessID, cfg)
}

// deliverPrompt is the daemon's one way to hand a prompt to a live agent pane
// (see harness.DeliverPrompt).
func (s *Server) deliverPrompt(paneID, harnessID, text string) error {
	return harness.DeliverPrompt(func(b []byte) error { return s.host.Write(paneID, b) }, time.Sleep, text, loadDelivery(s.cfg.ConfigDir, harnessID))
}

// paneHarnessID is the harness telemetry last reported for paneID ("" when
// unknown, which resolves to the default submit delay).
func (s *Server) paneHarnessID(paneID string) string {
	tel, _ := s.telemetry.snapshot("")
	if pt := tel[paneID]; pt != nil {
		return pt.Harness
	}
	return ""
}
