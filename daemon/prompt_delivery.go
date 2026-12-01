package daemon

import (
	"path/filepath"
	"time"

	"ofam.dev/matomeru/harness"
)

// deliverPrompt is the daemon's one way to hand a prompt to a live agent pane:
// a bracketed paste, then Enter as a separate write after the harness's
// submitDelayMs (see harness.DeliverPrompt).
func (s *Server) deliverPrompt(paneID, harnessID, text string) error {
	var cfg harness.FileConfig
	if dir := s.cfg.ConfigDir; dir != "" {
		if loaded, err := harness.LoadFile(filepath.Join(dir, "harnesses.json")); err == nil {
			cfg = loaded
		}
	}
	return harness.DeliverPrompt(func(b []byte) error { return s.host.Write(paneID, b) }, time.Sleep, text, harness.SubmitDelayFor(harnessID, cfg))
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
