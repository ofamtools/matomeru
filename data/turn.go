package data

import (
	"strings"

	"ofam.dev/ochazuke/core"
)

const (
	// KindTurn is one agent prompt/response turn in a pane.
	KindTurn = "turn"
	// RelSpawnedBy links a record to the turn it was made on:
	// record --spawnedBy--> turn.
	RelSpawnedBy = "spawnedBy"
)

// LinkToTurn relates target to turn:turnID through RelSpawnedBy. It does
// nothing when turnID is empty or target is itself a turn, and relating an
// already-linked pair is a no-op (Store.Relate is idempotent).
func LinkToTurn(s *Store, target core.Ref, turnID string, actor core.Actor) error {
	turnID = strings.TrimSpace(turnID)
	if s == nil || turnID == "" || target.Kind == "" || target.ID == "" || target.Kind == KindTurn {
		return nil
	}
	_, _, err := s.Relate(RelateInput{From: target, Kind: RelSpawnedBy, To: core.Ref{Kind: KindTurn, ID: turnID}}, actor)
	return err
}

// NextTurnSequence is the 1-based number the next turn of paneID gets: one
// more than the turns already stored for it.
func NextTurnSequence(s *Store, paneID string) int {
	if s == nil || paneID == "" {
		return 1
	}
	pane := core.Ref{Kind: KindPane, ID: paneID}
	res, err := s.Query(Query{Kind: KindTurn, Parent: &pane, ParentField: "pane", IncludeArchived: true})
	if err != nil {
		return 1
	}
	return len(res.Items) + 1
}
