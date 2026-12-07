package refiner

import (
	"errors"
	"fmt"
	"sync"

	"ofam.dev/matomeru/subsystems/events"
	"ofam.dev/matomeru/subsystems/messaging"
	"ofam.dev/matomeru/subsystems/values"
)

type engine struct {
	reader  values.GraphReader
	writer  values.RecordWriter
	creator values.RecordCreator
	mail    *messaging.Messaging
	bus     *events.Events
	spawner Spawner
}

// A read-check-write transition takes this lock, including when two named
// refiner instances share a store. Store transactions govern visibility to
// other readers. Delivery and event callbacks run outside this lock.
var transitions sync.Mutex

func (e *engine) open(ref values.Ref) (Proposal, error) {
	if ref.Kind != Kind || ref.ID == "" {
		return Proposal{}, fmt.Errorf("refiner: expected a %s reference, got %s", Kind, ref)
	}
	rec, err := e.reader.Load(ref)
	return Proposal{record: rec}, err
}

func (e *engine) update(proposal Proposal, fields values.Map) (Proposal, error) {
	saved, err := e.writer.Patch(proposal.Ref(), fields)
	if err != nil {
		return proposal, err
	}
	return Proposal{record: saved.Record()}, nil
}

func (e *engine) batch(action string, proposal Proposal, patches []Patch) (Proposal, error) {
	writer, ok := e.writer.(AtomicWriter)
	if !ok {
		return proposal, errors.New("refiner: configure a transaction writer for approval and restoration")
	}
	if err := writer.PatchMany(action, patches); err != nil {
		return proposal, fmt.Errorf("refiner: %s %s: %w", action, proposal.Ref(), err)
	}
	return e.open(proposal.Ref())
}

func (e *engine) emit(topic string, proposal Proposal) {
	if e.bus != nil {
		e.bus.Emit(events.Event{
			Topic: topic, Subject: proposal.Ref(),
			Payload: values.Map{snapshotField: proposal.Snapshot(), statusField: proposal.Status()},
		})
	}
}
