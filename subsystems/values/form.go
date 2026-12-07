package values

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

func (r Region) formCapabilities() []Capability {
	rec, ok := r.Selected()
	if !ok || len(rec.Fields()) == 0 {
		return nil
	}
	fields := rec.Fields()
	f := fields[min(r.formField, len(fields)-1)]
	return []Capability{
		{Name: "form.previousField", Hint: "previous field", Owner: r.Ref(), Apply: r.moveField(-1, len(fields))},
		{Name: "form.nextField", Hint: "next field", Owner: r.Ref(), Apply: r.moveField(1, len(fields))},
		{
			Name: "form.editField", Hint: "edit field", Owner: r.Ref(),
			Apply: func(rs RunState, a Args) RunState { return r.editField(rs, rec, f, a.String("picker", "")) },
		},
	}
}

func (r Region) moveField(delta, total int) func(RunState, Args) RunState {
	return func(rs RunState, _ Args) RunState {
		return rs.WithScreen(rs.Screen().UpdateRegion(r.ID(), func(region Region) Region {
			region.formField = (region.formField + total + delta) % total
			return region
		}))
	}
}

func (r Region) editField(rs RunState, rec Record, field Field, picker string) RunState {
	if field.Kind == FieldRef && field.RefKind != "" && picker != "" {
		return r.pickReference(rs, rec, field, picker)
	}
	input := NewTextInput(r.ID()+".field", field.Name, field.DisplayText(), "insert",
		func(state RunState, text string) RunState {
			value, err := parseFieldText(field, text)
			if err != nil {
				return state.Fail(err)
			}
			return r.saveField(state, rec, field.Name, value)
		},
		func(state RunState) RunState {
			return state.WithScreen(state.Screen().UpdateRegion(r.ID(), Region.CloseInput))
		},
	)
	return rs.WithScreen(rs.Screen().UpdateRegion(r.ID(), func(region Region) Region { return region.WithInput(input) }))
}

func (r Region) pickReference(rs RunState, rec Record, field Field, view string) RunState {
	screen := rs.Screen()
	page, err := screen.Top().Page().Loader().Open(Route{View: view, SetSpec: &QuerySpec{Kind: field.RefKind}})
	if err != nil {
		return rs.Fail(err)
	}
	page = page.UpdateRegion(page.FocusID(), func(region Region) Region {
		return region.WithSelection(func(state RunState, picked Record) RunState {
			state = state.WithScreen(state.Screen().Pop())
			return r.saveField(state, rec, field.Name, picked.Ref())
		})
	})
	return rs.WithScreen(screen.Push(page))
}

func (r Region) saveField(rs RunState, rec Record, field string, value any) RunState {
	saved, err := rec.Set(field, value)
	if err != nil {
		return rs.Fail(err)
	}
	screen := rs.Screen().UpdateRegion(r.ID(), func(region Region) Region {
		region.nav = NewNav(region.nav.Title(), NewRecordSet([]Record{saved.Record()}, rs.Screen().Top().Page().Reader()))
		return region.CloseInput()
	})
	return rs.WithScreen(screen.AtRev(saved.Rev()))
}

func parseFieldText(field Field, text string) (any, error) {
	switch field.Kind {
	case FieldBool:
		return strconv.ParseBool(text)
	case FieldNumber:
		return strconv.ParseFloat(text, 64)
	case FieldRef:
		if text == "" {
			return nil, nil
		}
		if ref, ok := ParseRef(text); ok {
			return ref, nil
		}
		return nil, fmt.Errorf("enter a reference as kind:id")
	case FieldList:
		if text == "" {
			return []string{}, nil
		}
		parts := strings.Split(text, ",")
		for i := range parts {
			parts[i] = strings.TrimSpace(parts[i])
		}
		return parts, nil
	case FieldObject:
		if text == "" {
			return nil, nil
		}
		var object Map
		err := json.Unmarshal([]byte(text), &object)
		return object, err
	default:
		return text, nil
	}
}
