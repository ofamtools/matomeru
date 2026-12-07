package aitools

import (
	"fmt"
	"path/filepath"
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
	target, err := e.cfg.handlerTarget(uri, run.Field("baseDir").DisplayText())
	if err != nil {
		return values.Record{}, err
	}
	if target.LocalPath() != "" {
		title = firstText(title, filepath.Base(target.LocalPath()))
	}
	tool, _ := run.Field("tool").AsRef()
	fields := values.Map{"title": firstText(title, target.URI()), "runId": runRef, "tool": tool}
	choices := target.Handlers(e.cfg.handlerOptions()...)
	describeArtifact(fields, target, choices)

	e.mu.Lock()
	defer e.mu.Unlock()
	ref := values.Ref{Kind: ArtifactKind, ID: e.nextID("artifact-")}
	e.put(ref, fields)
	e.storeHandlers(ref, target.URI(), choices)
	runFields := e.rows[runRef]
	count, _ := runFields["artifactCount"].(int)
	runFields["artifactCount"] = count + 1
	e.put(runRef, runFields)
	return e.record(ref, fields), nil
}

func describeArtifact(fields values.Map, target filesystem.FileHandle, choices []FileHandler) {
	ids := make([]string, 0, len(choices))
	for _, choice := range choices {
		ids = append(ids, choice.ID())
	}
	fields["uri"], fields["mediaKind"], fields["handlers"] = target.URI(), target.MediaKind(), strings.Join(ids, ", ")
	fields["optimalHandler"] = ""
	if len(ids) > 0 {
		fields["optimalHandler"] = ids[0]
	}
}

func (e *engine) patchArtifactURI(ref values.Ref, next values.Map) error {
	run, _ := (values.Args(next)).Ref("runId")
	base, _ := e.rows[run]["baseDir"].(string)
	uri, ok := next["uri"].(string)
	if !ok {
		return fmt.Errorf("aitools: artifact URI must be text")
	}
	target, err := e.cfg.handlerTarget(uri, base)
	if err != nil {
		return err
	}
	choices := target.Handlers(e.cfg.handlerOptions()...)
	describeArtifact(next, target, choices)
	e.storeHandlers(ref, target.URI(), choices)
	return nil
}
