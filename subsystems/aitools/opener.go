package aitools

import (
	"fmt"
	"path/filepath"

	"ofam.dev/matomeru/subsystems/filesystem"
	"ofam.dev/matomeru/subsystems/values"
)

// OpenerSpec describes one way to open an artifact.
type OpenerSpec = filesystem.OpenerSpec

func (s settings) artifactTarget(uri, base string) (filesystem.FileHandle, error) {
	target := filesystem.HandleAt(uri, base, s.home)
	return target, target.Err()
}

func (e *engine) OpenersFor(uri string) []OpenerSpec {
	target, _ := e.cfg.artifactTarget(uri, "")
	return target.Openers(e.cfg.openerOptions()...)
}

func (s settings) openerOptions() []filesystem.OpenerOption {
	runner := s.exec
	if runner == nil {
		runner = artifactRunner{mtm: s.mtm}
	}
	return []filesystem.OpenerOption{
		filesystem.WithBinDir(s.binDir), filesystem.WithEditor(s.editor),
		filesystem.WithGOOS(s.goos), filesystem.WithExecRunner(runner),
	}
}

func (e *engine) Open(ref values.Ref, openerID string) (OpenerSpec, error) {
	artifact, openerID, err := e.resolveOpen(ref, openerID)
	if err != nil {
		return OpenerSpec{}, err
	}
	target, _ := e.cfg.artifactTarget(artifact.Field("uri").DisplayText(), "")
	return target.Open(openerID, e.cfg.openerOptions()...)
}

func (e *engine) resolveOpen(ref values.Ref, openerID string) (values.Record, string, error) {
	rec, err := e.Load(ref)
	if err != nil {
		return rec, "", err
	}
	switch ref.Kind {
	case ArtifactKind:
		return rec, openerID, nil
	case OpenerKind:
		artifact, _ := rec.Field("artifact").AsRef()
		openerID = firstText(openerID, rec.Field("openerId").DisplayText())
		rec, err := e.Load(artifact)
		return rec, openerID, err
	default:
		return rec, "", fmt.Errorf("aitools: %s is not an artifact or opener", ref)
	}
}

type artifactRunner struct{ mtm string }

func (artifactRunner) Run(argv []string) error {
	_, err := runProcess(argv)
	return err
}

func (r artifactRunner) RunInteractive(argv []string) error {
	_, err := spawnPane(r.mtm, filepath.Base(argv[0]), "zsh", "", "", argv)
	return err
}
