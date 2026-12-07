package refiner

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"ofam.dev/matomeru/subsystems/values"
)

type snapshotNode struct {
	Ref    values.Ref `json:"ref"`
	Parent values.Ref `json:"parent"`
	Fields values.Map `json:"fields"`
}

func (e *engine) dispatch(spec RefineSpec) (Proposal, error) {
	spec.TargetPane = strings.TrimSpace(spec.TargetPane)
	spec.Agent = strings.TrimSpace(spec.Agent)
	if err := e.deliveryReady(spec); err != nil {
		return Proposal{}, err
	}
	selection, err := e.collect(spec.Roots, true)
	if err != nil {
		return Proposal{}, err
	}
	title, body, originals, err := snapshot(selection, spec.Prompt)
	if err != nil {
		return Proposal{}, err
	}
	proposal, err := e.createRequest(title, body, originals)
	if err != nil {
		return proposal, err
	}
	prompt := fmt.Sprintf("Refinement proposal: %s\nSnapshot: %s\n\n%s", proposal.Ref(), proposal.Snapshot(), body)
	if err := e.deliver(spec, prompt); err != nil {
		return e.deliveryFailed(proposal, err)
	}
	e.emit("refiner.dispatched", proposal)
	return proposal, nil
}

func (e *engine) deliveryReady(spec RefineSpec) error {
	switch {
	case spec.TargetPane != "" && spec.Agent != "":
		return errors.New("refiner: choose a recipient pane or an agent to spawn")
	case spec.TargetPane != "" && e.mail != nil:
		return nil
	case spec.Agent != "" && e.spawner != nil:
		return nil
	default:
		return errors.New("refiner: select an available mailbox or agent spawner")
	}
}

func snapshot(selection Selection, instructions string) (string, string, []values.Ref, error) {
	nodes := selection.Nodes()
	if len(nodes) == 0 {
		return "", "", nil, errors.New("refiner: select at least one node")
	}
	title := "Refine " + nodes[0].Record().Title()
	originals := make([]values.Ref, 0, len(nodes))
	forest := make([]snapshotNode, 0, len(nodes))
	for _, node := range nodes {
		record := node.Record()
		originals = append(originals, record.Ref())
		forest = append(forest, snapshotNode{Ref: record.Ref(), Parent: node.Parent(), Fields: record.Raw()})
	}
	snapshot := struct {
		Instructions string         `json:"instructions"`
		Nodes        []snapshotNode `json:"nodes"`
	}{Instructions: instructions, Nodes: forest}
	raw, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		return "", "", nil, fmt.Errorf("refiner: encode subtree snapshot: %w", err)
	}
	body := "# " + title + "\n\n" +
		"Refine the selected forest and return a JSON list of replacements. " +
		"Each replacement has an originals list of refs and a fields object containing its desired properties. " +
		"Give the original that anchors the replacement's position first. " +
		"These are new records. Omit id to generate a new one. " +
		"Account for every original across the replacements. Preserve everything the new records need to carry forward.\n\n" +
		"## Original snapshot\n\n```json\n" + string(raw) + "\n```\n"
	return title, body, originals, nil
}

func (e *engine) createRequest(title, body string, originals []values.Ref) (Proposal, error) {
	doc, err := e.creator.Create("document", values.Map{"title": title, "body": body})
	if err != nil {
		return Proposal{}, err
	}
	rec, err := e.creator.Create(Kind, values.Map{
		"title": title, statusField: StatusDispatched, snapshotField: doc.Ref(), originalsField: originals,
	})
	if err != nil {
		_, archiveErr := e.writer.Archive(doc.Ref())
		return Proposal{}, errors.Join(err, archiveErr)
	}
	proposal := Proposal{record: rec}
	if _, err := e.writer.Relate(snapshotField, proposal.Ref(), doc.Ref()); err != nil {
		return e.deliveryFailed(proposal, err)
	}
	for _, original := range originals {
		if _, err := e.writer.Relate(originalsField, proposal.Ref(), original); err != nil {
			return e.deliveryFailed(proposal, err)
		}
	}
	return proposal, nil
}

func (e *engine) deliver(spec RefineSpec, prompt string) error {
	if spec.TargetPane != "" {
		_, err := e.mail.Send(spec.FromPane, spec.TargetPane, "request", prompt, spec.LaneRef)
		return err
	}
	return e.spawner.Spawn(spec.Agent, prompt)
}

func (e *engine) deliveryFailed(proposal Proposal, cause error) (Proposal, error) {
	transitions.Lock()
	defer transitions.Unlock()
	current, err := e.open(proposal.Ref())
	if err == nil && current.Status() == StatusDispatched {
		current, err = e.update(current, values.Map{statusField: StatusDispatchFailed, errorField: cause.Error()})
	}
	return current, errors.Join(fmt.Errorf("refiner: dispatch %s: %w", proposal.Ref(), cause), err)
}
