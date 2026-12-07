package aitools

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"ofam.dev/matomeru/subsystems/filesystem"
	"ofam.dev/matomeru/subsystems/values"
)

// FileHandler describes one way to launch a file or URL.
type FileHandler = filesystem.FileHandler

func (s settings) handlerTarget(uri, base string) (filesystem.FileHandle, error) {
	target := filesystem.HandleAt(uri, base, s.home)
	return target, target.Err()
}

func (e *engine) HandlersFor(uri string) []FileHandler {
	target, _ := e.cfg.handlerTarget(uri, "")
	return target.Handlers(e.cfg.handlerOptions()...)
}

func (s settings) handlerOptions() []filesystem.HandlerOption {
	runner := s.exec
	if runner == nil {
		runner = handlerRunner{mtm: s.mtm}
	}
	return []filesystem.HandlerOption{
		filesystem.WithBinDir(s.binDir), filesystem.WithEditor(s.editor),
		filesystem.WithGOOS(s.goos), filesystem.WithExecRunner(runner),
	}
}

func (e *engine) LaunchURI(uri, handlerID string) (FileHandler, error) {
	target, _ := e.cfg.handlerTarget(uri, "")
	return target.Launch(handlerID, e.cfg.handlerOptions()...)
}

func (e *engine) LaunchHandler(ref values.Ref, handlerID string) (FileHandler, error) {
	rec, err := e.Load(ref)
	if err != nil {
		return FileHandler{}, err
	}
	if ref.Kind != ArtifactKind && ref.Kind != FileHandlerKind {
		return FileHandler{}, fmt.Errorf("aitools: %s does not name an artifact or file handler", ref)
	}
	return e.LaunchURI(rec.Field("uri").DisplayText(), firstText(handlerID, rec.Field("handlerId").DisplayText()))
}

func (e *engine) HandlerChoices(ref values.Ref, uri string) (values.RecordSet, error) {
	target, err := e.cfg.handlerTarget(uri, "")
	if err != nil {
		return values.RecordSet{}, err
	}
	choices := target.Handlers(e.cfg.handlerOptions()...)
	e.mu.Lock()
	defer e.mu.Unlock()
	return values.NewRecordSet(e.storeHandlers(ref, target.URI(), choices), e), nil
}

// storeHandlers refreshes the choices for a target. The caller holds mu.
func (e *engine) storeHandlers(target values.Ref, uri string, choices []FileHandler) []values.Record {
	prefix := target.String() + "/"
	rows := make([]values.Record, 0, len(choices))
	retained := make(map[values.Ref]bool, len(choices))
	for i, choice := range choices {
		ref := values.Ref{Kind: FileHandlerKind, ID: prefix + choice.ID()}
		fields := values.Map{
			"label": choice.Label(), "handlerId": choice.ID(), "target": target, "uri": uri,
			"argv": choice.Argv(), "optimal": i == 0, "terminal": choice.Terminal(),
		}
		e.put(ref, fields)
		rows = append(rows, e.record(ref, fields))
		retained[ref] = true
	}
	e.order[FileHandlerKind] = slices.DeleteFunc(e.order[FileHandlerKind], func(ref values.Ref) bool {
		if !strings.HasPrefix(ref.ID, prefix) || retained[ref] || e.rows[ref]["target"] != target {
			return false
		}
		delete(e.rows, ref)
		e.rev++
		return true
	})
	return rows
}

type handlerRunner struct{ mtm string }

func (handlerRunner) Run(argv []string) error {
	_, err := runProcess(argv)
	return err
}

func (r handlerRunner) RunInteractive(argv []string) error {
	_, err := spawnPane(r.mtm, filepath.Base(argv[0]), "zsh", "", "", argv)
	return err
}
