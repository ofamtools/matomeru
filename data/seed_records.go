package data

import (
	"errors"
	"strings"

	"ofam.dev/ochazuke/core"
)

// SeedRecord is a record a noun file ships with: its ID and fields.
type SeedRecord struct {
	ID     string         `json:"id"`
	Fields map[string]any `json:"fields,omitempty"`
}

// SeedAction is the change set action of a seed write.
const SeedAction = "records.seed"

// EnsureSeedRecords makes, in one change set, every seed record of the
// registered nouns the store keeps no record of yet (an archived record
// counts as kept, so archiving a seed sticks). It is idempotent: once every
// seed is stored it writes nothing. It returns the records it made.
func (s *Store) EnsureSeedRecords(actor core.Actor) ([]core.Ref, error) {
	var missing []CreateInput
	for _, schema := range s.reg.List() {
		for _, seed := range schema.SeedRecords {
			id := strings.TrimSpace(seed.ID)
			if id == "" {
				continue
			}
			_, err := s.Get(core.Ref{Kind: schema.Kind, ID: id})
			if err == nil {
				continue
			}
			if !errors.Is(err, ErrNotFound) {
				return nil, err
			}
			missing = append(missing, CreateInput{Kind: schema.Kind, ID: id, Fields: seed.Fields})
		}
	}
	if len(missing) == 0 {
		return nil, nil
	}
	refs := make([]core.Ref, len(missing))
	for i, in := range missing {
		refs[i] = core.Ref{Kind: in.Kind, ID: in.ID}
	}
	_, err := s.write(actor, SeedAction, "seed records", 0, false, func(t *txn) error {
		for i, in := range missing {
			if err := t.createRouted(refs[i], in, actor); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return refs, nil
}
