package aitools

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"ofam.dev/matomeru/subsystems/filesystem"
	"ofam.dev/matomeru/subsystems/values"
)

func (e *engine) RecordArtifact(runID, uri, title string) (values.Record, error) {
	runRef := values.Ref{Kind: RunKind, ID: runID}
	run, err := e.Load(runRef)
	if err != nil {
		return values.Record{}, err
	}
	target, err := e.cfg.artifactTarget(uri, run.Field("baseDir").DisplayText())
	if err != nil {
		return values.Record{}, err
	}
	if target.LocalPath() != "" {
		title = firstText(title, filepath.Base(target.LocalPath()))
	}
	tool, _ := run.Field("tool").AsRef()
	fields := values.Map{"title": firstText(title, target.URI()), "runId": runRef, "tool": tool}
	choices := target.Openers(e.cfg.openerOptions()...)
	describeArtifact(fields, target, choices)

	e.mu.Lock()
	defer e.mu.Unlock()
	ref := values.Ref{Kind: ArtifactKind, ID: e.nextID("artifact-")}
	e.put(ref, fields)
	e.storeOpeners(ref, choices)
	runFields := e.rows[runRef]
	count, _ := runFields["artifactCount"].(int)
	runFields["artifactCount"] = count + 1
	e.put(runRef, runFields)
	return e.record(ref, fields), nil
}

func describeArtifact(fields values.Map, target filesystem.FileHandle, choices []OpenerSpec) {
	ids := make([]string, 0, len(choices))
	for _, choice := range choices {
		ids = append(ids, choice.ID())
	}
	fields["uri"], fields["mediaKind"], fields["openers"] = target.URI(), target.MediaKind(), strings.Join(ids, ", ")
	fields["optimalOpener"] = ""
	if len(ids) > 0 {
		fields["optimalOpener"] = ids[0]
	}
}

// storeOpeners refreshes the available opener records of artifact. The caller holds mu.
func (e *engine) storeOpeners(artifact values.Ref, choices []OpenerSpec) {
	prefix := artifact.ID + "/"
	retained := map[values.Ref]bool{}
	for i, choice := range choices {
		ref := values.Ref{Kind: OpenerKind, ID: prefix + choice.ID()}
		e.put(ref, values.Map{
			"label": choice.Label(), "openerId": choice.ID(), "artifact": artifact,
			"argv": choice.Argv(), "optimal": i == 0,
		})
		retained[ref] = true
	}
	e.order[OpenerKind] = slices.DeleteFunc(e.order[OpenerKind], func(ref values.Ref) bool {
		if !strings.HasPrefix(ref.ID, prefix) || retained[ref] {
			return false
		}
		delete(e.rows, ref)
		return true
	})
}

func (e *engine) patchArtifactURI(ref values.Ref, next values.Map) error {
	run, _ := (values.Args(next)).Ref("runId")
	base, _ := e.rows[run]["baseDir"].(string)
	uri, ok := next["uri"].(string)
	if !ok {
		return fmt.Errorf("aitools: artifact URI must be text")
	}
	target, err := e.cfg.artifactTarget(uri, base)
	if err != nil {
		return err
	}
	choices := target.Openers(e.cfg.openerOptions()...)
	describeArtifact(next, target, choices)
	e.storeOpeners(ref, choices)
	return nil
}
