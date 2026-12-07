// Package decks creates grouped review cards and submits answered batches.
package decks

import (
	"ofam.dev/matomeru/subsystems/events"
	"ofam.dev/matomeru/subsystems/messaging"
	"ofam.dev/matomeru/subsystems/values"
)

// Decks is the record-backed entry point for review decks.
type Decks struct {
	engine *engine
}

// New uses the same read, write, mail and event services as the host.
func New(reader values.GraphReader, writer values.RecordWriter, creator values.RecordCreator,
	mail *messaging.Messaging, bus *events.Events, spawner Spawner,
) *Decks {
	return &Decks{engine: &engine{reader: reader, writer: writer, creator: creator, mail: mail, bus: bus, spawner: spawner}}
}

func (d *Decks) Create(spec DeckSpec) (Deck, error) { return d.engine.create(spec) }
func (d *Decks) Open(ref values.Ref) (Deck, error)  { return d.engine.open(ref) }
func (d *Decks) Submit(ref values.Ref, target SubmitTarget) (Submission, error) {
	return d.engine.submit(ref, target)
}
