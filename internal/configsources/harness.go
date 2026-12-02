package configsources

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"time"

	"ofam.dev/matomeru/harness"
)

// HarnessSourceName is the record source the harness noun file names.
const HarnessSourceName = "harness"

// HarnessPath returns dir/harnesses.json.
func HarnessPath(dir string) string { return filepath.Join(dir, "harnesses.json") }

// Harness writes harness records to harnesses.json through the harness
// package's writers (harness.Edit, SetDefault), so a field is checked the way
// `mtm harness edit` checks it. Archive sets "disabled".
type Harness struct {
	Path string
	Now  func() time.Time
}

// Current serves id as harness.List lists it (installed state left out) and
// owns id's entry of harnesses.json plus "default" when the file names it.
func (h Harness) Current(_, id string) (map[string]any, map[string]any, bool, error) {
	cfg, err := harness.LoadFile(h.Path)
	if err != nil {
		return nil, nil, false, err
	}
	var served map[string]any
	for _, l := range harness.List(nil, cfg, h.Path) {
		if l.ID == id {
			if served, err = jsonMap(l); err != nil {
				return nil, nil, false, err
			}
		}
	}
	owned := map[string]any{}
	if entry, ok := harness.UserEntry(cfg, id); ok {
		if owned, err = jsonMap(entry); err != nil {
			return nil, nil, false, err
		}
		delete(owned, "name")
	}
	if cfg.Default != "" && cfg.Default == id {
		owned["default"] = true
	}
	return served, owned, served != nil, nil
}

// Write sets and removes fields of id's harnesses.json entry; "default"
// makes id the file's default (false clears it when it is id).
func (h Harness) Write(_, id string, set map[string]any, unset []string) error {
	cfg, err := harness.LoadFile(h.Path)
	if err != nil {
		return err
	}
	for k, v := range set {
		if err := h.apply(&cfg, id, k, v, true); err != nil {
			return err
		}
	}
	for _, k := range unset {
		if err := h.apply(&cfg, id, k, nil, false); err != nil {
			return err
		}
	}
	if entry, ok := harness.UserEntry(cfg, id); ok {
		if fields, err := jsonMap(entry); err == nil && len(fields) <= 1 {
			harness.RemoveUserEntry(&cfg, id)
		}
	}
	_, err = harness.SaveWithBackup(h.Path, cfg, now(h.Now))
	return err
}

func (Harness) apply(cfg *harness.FileConfig, id, field string, v any, has bool) error {
	if field == "default" {
		if has && truthy(v) {
			return harness.SetDefault(cfg, id)
		}
		if cfg.Default == id {
			cfg.Default = ""
		}
		return nil
	}
	if !has {
		return harness.Edit(cfg, id, field, "")
	}
	text, err := json.Marshal(refID(v))
	if err != nil {
		return fmt.Errorf("harness %s: %w", field, err)
	}
	return harness.Edit(cfg, id, field, string(text))
}

// ArchiveField is "disabled": an archived harness leaves the launch pickers.
func (Harness) ArchiveField(string) string { return "disabled" }
