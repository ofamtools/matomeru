package subsystems

import (
	"fmt"

	"ofam.dev/matomeru/subsystems/values"
)

func (p *Prototype) globalSteps() map[string]func(values.RunState, values.Args) values.RunState {
	steps := p.baseSteps()
	steps["record.property"] = p.stepRecordProperty
	steps["filesystem.cd"] = func(rs values.RunState, args values.Args) values.RunState {
		return rs.Fail(p.filesystem.CD(args.String("path", "")))
	}
	steps["filesystem.parentDir"] = func(rs values.RunState, _ values.Args) values.RunState {
		return rs.Fail(p.filesystem.ParentDir())
	}
	steps["filesystem.rootDir"] = func(rs values.RunState, _ values.Args) values.RunState {
		return rs.Fail(p.filesystem.RootDir())
	}
	steps["filesystem.homeDir"] = func(rs values.RunState, _ values.Args) values.RunState {
		return rs.Fail(p.filesystem.HomeDir())
	}
	steps["filesystem.toggleHidden"] = func(rs values.RunState, _ values.Args) values.RunState {
		return rs.WithValue("", p.filesystem.ToggleHidden())
	}
	steps["filesystem.handleFile"] = p.stepHandleFile
	steps["filesystem.handlers"] = p.stepFileHandlers
	return steps
}

func (p *Prototype) stepRecordProperty(rs values.RunState, args values.Args) values.RunState {
	rec, err := p.readStepRecord(args, "record")
	return rs.WithValue("", rec.Field(args.String("property", "")).Value).Fail(err)
}

func (p *Prototype) readStepRecord(args values.Args, key string) (values.Record, error) {
	if rec, ok := args[key].(values.Record); ok {
		return rec, nil
	}
	ref, ok := args.Ref(key)
	if !ok {
		return values.Record{}, fmt.Errorf("select a record")
	}
	return p.reader.Load(ref)
}

func (p *Prototype) stepHandleFile(rs values.RunState, args values.Args) values.RunState {
	uri := args.String("uri", "")
	if uri == "" {
		rec, err := p.readStepRecord(args, "ref")
		if err != nil {
			return rs.Fail(err)
		}
		uri = rec.Field("uri").DisplayText()
	}
	handler, err := p.aiTools.LaunchURI(uri, args.String("handler", ""))
	return rs.WithValue("", handler.ID()).Fail(err)
}

func (p *Prototype) stepFileHandlers(rs values.RunState, args values.Args) values.RunState {
	ref, ok := args.Ref("ref")
	if !ok {
		return rs.Fail(fmt.Errorf("filesystem.handlers: select a target"))
	}
	rows, err := p.aiTools.HandlerChoices(ref, args.String("uri", ""))
	return rs.WithValue("", rows).Fail(err)
}
