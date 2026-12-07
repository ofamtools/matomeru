package subsystems

import (
	"fmt"

	"ofam.dev/matomeru/subsystems/aitools"
	"ofam.dev/matomeru/subsystems/values"
)

func (p *Prototype) stepAIPrepare(rs values.RunState, args values.Args) values.RunState {
	tool, _ := args.Ref("tool")
	draft, err := p.aiTools.Prepare(aitools.RunSpec{
		Tool: tool, Mode: args.String("mode", ""), BaseDir: args.String("baseDir", ""),
		Subdirs: args.Strings("subdirs"), Harness: args.String("harness", ""),
		Model: args.String("model", ""), Prompt: args.String("prompt", ""),
	})
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", draft)
}

func (p *Prototype) stepAIInvoke(rs values.RunState, args values.Args) values.RunState {
	run, ok := args.Ref("run")
	if !ok {
		run = rs.Screen().Top().Page().Record().Ref()
	}
	record, err := p.aiTools.Start(run)
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", record)
}

func (p *Prototype) stepLaunchHandler(rs values.RunState, args values.Args) values.RunState {
	ref, ok := args.Ref("ref")
	if !ok {
		return rs.Fail(fmt.Errorf("select an artifact or file handler"))
	}
	handler, err := p.aiTools.LaunchHandler(ref, args.String("handler", ""))
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", handler.ID())
}

func (p *Prototype) stepRecordArtifact(rs values.RunState, args values.Args) values.RunState {
	run, ok := args.Ref("run")
	if !ok {
		return rs.Fail(fmt.Errorf("select a run"))
	}
	if uri := args.String("uri", ""); uri != "" {
		return p.saveArtifact(rs, run, uri, args.String("title", ""))
	}
	region, ok := rs.Screen().Top().Page().FocusedRegion()
	if !ok {
		return rs.Fail(fmt.Errorf("select a run in a region"))
	}
	input := values.NewTextInput(region.ID()+".artifact", "Artifact path or URL", "", "insert",
		func(state values.RunState, uri string) values.RunState {
			next := p.saveArtifact(state, run, uri, "")
			if next.Err() != nil {
				return next
			}
			return next.WithScreen(next.Screen().UpdateRegion(region.ID(), values.Region.CloseInput))
		},
		func(state values.RunState) values.RunState {
			return state.WithScreen(state.Screen().UpdateRegion(region.ID(), values.Region.CloseInput))
		},
	)
	return rs.WithScreen(rs.Screen().UpdateRegion(region.ID(), func(r values.Region) values.Region { return r.WithInput(input) }))
}

func (p *Prototype) saveArtifact(rs values.RunState, run values.Ref, uri, title string) values.RunState {
	if run.Kind != aitools.RunKind {
		return rs.Fail(fmt.Errorf("expected an AI run, got %s", run))
	}
	record, err := p.aiTools.RecordArtifact(run.ID, uri, title)
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", record)
}
