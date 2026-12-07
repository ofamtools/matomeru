package values

import (
	"fmt"
	"maps"
	"slices"
)

// WithOutline projects this collection through the configured hierarchy.
func (n Nav) WithOutline(config OutlineConfig) Nav {
	outline := NewOutline(n.items, config.Parent, config.Order)
	n.outline = &outline
	return n.rebuild()
}

// Outline returns the hierarchy corresponding to the current filter.
func (n Nav) Outline() (Outline, bool) {
	if n.outline == nil {
		return Outline{}, false
	}
	if !n.filter.Active() && n.sortField == "" {
		return *n.outline, true
	}
	outline := *n.outline
	if n.sortField != "" {
		outline.orderField = ""
	}
	return outline.WithRecords(n.projectItems(n.items)), true
}

func (n Nav) changeOutline(change func(Outline, Ref) Outline) Nav {
	n.viewportIntent = nil
	selected, _ := n.Selected()
	next := change(*n.outline, selected.Ref())
	n.outline = &next
	n = n.rebuild()
	visible := n.visible.Items()
	for ref := selected.Ref(); !ref.IsZero(); ref = next.Parent(ref) {
		if slices.ContainsFunc(visible, func(rec Record) bool { return rec.Ref() == ref }) {
			return n.restoreSelection(ref)
		}
	}
	return n
}

func (r Region) cycleView(args Args) Region {
	index := slices.Index(r.viewKeys, r.viewKey)
	if index < 0 {
		r.viewKey = r.viewKeys[0]
		return r
	}
	size := len(r.viewKeys)
	direction := args.Int("dir", 1) % size
	r.viewKey = r.viewKeys[(index+direction+size)%size]
	return r
}

func (r Region) outlineCapabilities() []Capability {
	return []Capability{
		r.collectionCapability("collection.fold", "fold outline", Region.foldOutline),
		r.collectionCapability("collection.focus", "focus subtree", Region.focusOutline),
		{
			Name: "collection.planHierarchy", Hint: "plan hierarchy edit", Owner: r.Ref(),
			Apply: func(rs RunState, args Args) RunState {
				patches, err := r.hierarchyPatches(rs.Screen().Top().Page().Reader(), args.String("action", ""))
				return rs.WithValue("", patches).Fail(err)
			},
		},
	}
}

func (r Region) hierarchyPatches(reader GraphReader, action string) ([]PropertyPatch, error) {
	record, ok := r.Selected()
	if !ok {
		return nil, nil
	}
	outline := *r.nav.outline
	if reader != nil {
		rows, err := reader.Query(QuerySpec{Kind: record.Kind()})
		if err != nil {
			return nil, err
		}
		outline = outline.WithRecords(rows)
	}
	return outline.Plan(record.Ref(), action), nil
}

func (r Region) foldOutline(args Args) Region {
	r.nav = r.nav.changeOutline(func(outline Outline, selected Ref) Outline {
		return outline.Fold(selected, args.String("action", "toggle"))
	})
	return r
}

func (r Region) focusOutline(args Args) Region {
	r.nav = r.nav.changeOutline(func(outline Outline, selected Ref) Outline {
		if args.Bool("exit", false) {
			selected = Ref{}
		}
		return outline.Focus(selected)
	})
	return r
}

func (r Region) inputCapability() Capability {
	region := r.ID()
	return Capability{
		Name: "input.open", Hint: "edit inline", Owner: r.Ref(),
		Apply: func(rs RunState, args Args) RunState {
			command := args.String("submitVerb", "")
			field := args.String("submitField", "")
			if command == "" || field == "" {
				return rs.Fail(fmt.Errorf("inline input requires a submit verb and field"))
			}
			submitArgs := maps.Clone(args)
			for _, option := range []string{"submitVerb", "submitField", "label", "initial"} {
				delete(submitArgs, option)
			}
			close := func(rs RunState) RunState {
				return rs.WithScreen(rs.Screen().UpdateRegion(region, Region.CloseInput))
			}
			submit := func(rs RunState, text string) RunState {
				next := maps.Clone(submitArgs)
				next[field] = text
				return close(rs).Invoke(Command{Verb: command, Args: next})
			}
			input := NewTextInput(region+"/input", args.String("label", "Text"), args.String("initial", ""), "insert", submit, close)
			screen := rs.Screen().UpdateRegion(region, func(cur Region) Region { return cur.WithInput(input) })
			return rs.WithScreen(screen)
		},
	}
}
