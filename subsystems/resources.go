package subsystems

import (
	"encoding/json"
	"fmt"

	"ofam.dev/matomeru/subsystems/values"
)

func (p *Prototype) stepRecordsQuery(rs values.RunState, args values.Args) values.RunState {
	var spec values.QuerySpec
	payload, err := json.Marshal(args)
	if err != nil {
		return rs.Fail(err)
	}
	if err := json.Unmarshal(payload, &spec); err != nil {
		return rs.Fail(err)
	}
	set, err := p.records.Query(spec)
	return withActionResult(rs, set, err)
}

func (p *Prototype) stepRecordsLoad(rs values.RunState, args values.Args) values.RunState {
	ref, ok := args.Ref("ref")
	if !ok {
		return rs.Fail(fmt.Errorf("records.load: expected a record ref"))
	}
	rec, err := p.records.Load(ref)
	return withActionResult(rs, rec, err)
}

func (p *Prototype) stepRecordsCreate(rs values.RunState, args values.Args) values.RunState {
	fields, _ := args["fields"].(values.Map)
	rec, err := p.records.Create(args.String("kind", ""), fields)
	if err == nil {
		rs = rs.WithScreen(rs.Screen().AtRev(p.records.Reader().Rev()))
	}
	return withActionResult(rs, rec, err)
}

func (p *Prototype) stepRegistryKinds(rs values.RunState, _ values.Args) values.RunState {
	return rs.WithValue("", p.registry.Kinds())
}

func (p *Prototype) stepRegistryPage(rs values.RunState, args values.Args) values.RunState {
	set, err := p.registry.PageForKind(args.String("kind", ""), args.Int("size", 0))
	number := args.Int("page", 1)
	if err == nil && number != 1 {
		set, err = set.GoToPage(number)
	}
	return withActionResult(rs, set, err)
}

func withActionResult(rs values.RunState, value any, err error) values.RunState {
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", value)
}

func (p *Prototype) stepRecordsPatchMany(rs values.RunState, args values.Args) values.RunState {
	patches, ok := args["patches"].([]values.PropertyPatch)
	if !ok {
		var err error
		patches, err = decodePropertyPatches(args["patches"])
		if err != nil {
			return rs.Fail(err)
		}
	}
	if err := p.records.PatchMany(patches); err != nil {
		return rs.Fail(err)
	}
	return rs
}

func decodePropertyPatches(input any) ([]values.PropertyPatch, error) {
	raw, ok := input.([]any)
	if !ok {
		return nil, fmt.Errorf("records.patchMany: expected a list of property patches")
	}
	patches := make([]values.PropertyPatch, 0, len(raw))
	for _, value := range raw {
		patch, _ := value.(values.Map)
		ref, ok := values.Args(patch).Ref("ref")
		fields, hasFields := patch["fields"].(values.Map)
		if !ok || !hasFields {
			return nil, fmt.Errorf("records.patchMany: each patch needs a ref and fields")
		}
		patches = append(patches, values.NewPropertyPatch(ref, fields))
	}
	return patches, nil
}
