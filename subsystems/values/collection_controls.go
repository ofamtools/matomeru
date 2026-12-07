package values

import (
	"fmt"
	"maps"
	"slices"
	"strings"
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

// FilterSource supplies all source rows for property discovery and value counts.
func (n Nav) FilterSource() (RecordSet, error) {
	if len(n.groupSources) > 0 {
		groups := slices.Clone(n.groupSources)
		for i, group := range groups {
			all, err := group.Items.All()
			if err != nil {
				return RecordSet{}, err
			}
			groups[i] = NewGroup(group.Label, all)
		}
		return flattenGroups(groups), nil
	}
	if n.querySource != nil {
		return n.querySource.All()
	}
	return n.items.All()
}

// FilterValues reads complementary predicates through the collection's query,
// so option counts use exactly the same candidate scope as selecting the field.
func (n Nav) FilterValues(field string) (RecordSet, error) {
	sources := []RecordSet{n.items}
	if n.querySource != nil {
		sources = []RecordSet{*n.querySource}
	}
	if len(n.groupSources) > 0 {
		sources = nil
		for _, group := range n.groupSources {
			sources = append(sources, group.Items)
		}
	}
	vocabulary := n.items.AllFields()
	for _, source := range sources {
		all, err := source.All()
		if err != nil {
			return RecordSet{}, err
		}
		vocabulary = append(vocabulary, all.AllFields()...)
	}
	context := n.filter.resolved(vocabulary).withoutField(field)
	var rows []Record
	var fields []Field
	seen := map[Ref]bool{}
	for _, source := range sources {
		for _, op := range []string{"empty", "nonempty"} {
			set, err := source.WithFields(vocabulary).FilterAll(context.WithPredicate(PropertyPredicate{Field: field, Op: op}))
			if err != nil {
				return RecordSet{}, err
			}
			fields = append(fields, set.AllFields()...)
			for _, record := range set.Items() {
				if !seen[record.Ref()] {
					rows = append(rows, record)
					seen[record.Ref()] = true
				}
			}
		}
	}
	return NewRecordSet(rows, nil).WithFields(fields), nil
}

// FilterPredicates returns the active structured and recognized inline predicates.
func (n Nav) FilterPredicates() []PropertyPredicate {
	fields := n.items.AllFields()
	if n.querySource != nil {
		fields = append(fields, n.querySource.AllFields()...)
	}
	return n.filter.PropertyPredicates(fields)
}

// ClearFilter clears text and property comparisons together.
func (n Nav) ClearFilter() Nav { return n.WithFilter(FilterSpec{}) }

func (r Region) filterByCapability() Capability {
	return Capability{Name: "collection.filterBy", Hint: "filter by property", Owner: r.Ref(), Apply: func(rs RunState, args Args) RunState {
		if field := args.String("field", ""); field != "" {
			predicate := PropertyPredicate{Field: field, Op: args.String("op", "eq"), Value: args.String("value", "")}
			return rs.WithScreen(rs.Screen().UpdateRegion(r.ID(), func(current Region) Region {
				current.nav = current.nav.WithFilter(current.nav.Filter().TogglePredicate(predicate))
				return current
			}))
		}
		source, err := r.nav.FilterSource()
		if err != nil {
			return rs.Fail(err)
		}
		return r.pickFilterProperty(rs, source, args.String("picker", ""))
	}}
}

func (r Region) pickFilterProperty(rs RunState, source RecordSet, picker string) RunState {
	fields := source.WithFields(append(source.AllFields(), r.nav.items.AllFields()...)).AllFields()
	slices.SortFunc(fields, func(a, b Field) int { return strings.Compare(a.Name, b.Name) })
	rows := make([]Record, 0, len(fields))
	for _, field := range fields {
		rows = append(rows, NewRecord(Ref{Kind: "field", ID: field.Name}, Schema{}, Map{
			"title": field.Name, "description": field.Label, "field": field.Name,
		}, nil, nil))
	}
	return r.pickCollectionValue(rs, picker, "Filter by property", rows, func(state RunState, picked Record) RunState {
		state = state.WithScreen(state.Screen().Pop())
		return r.pickFilterValue(state, picked.Field("field").DisplayText(), picker)
	})
}

func (r Region) pickFilterValue(rs RunState, field, picker string) RunState {
	source, err := r.nav.FilterValues(field)
	if err != nil {
		return rs.Fail(err)
	}
	options := source.PossibleValuesWithEmpty(field)
	empty := source.Filter(FilterSpec{}.WithPredicate(PropertyPredicate{Field: field, Op: "empty"})).Len()
	rows := make([]Record, 0, len(options)+2)
	add := func(op, value, label string, count int) {
		rows = append(rows, NewRecord(Ref{Kind: "field", ID: fmt.Sprintf("%s/%d", field, len(rows))}, Schema{}, Map{
			"title": label, "description": fmt.Sprintf("%d records", count), "field": field, "op": op, "value": value, "count": count,
		}, nil, nil))
	}
	add("empty", "", "(empty)", empty)
	add("nonempty", "", "(non-empty)", source.Len()-empty)
	for _, option := range options {
		if option.Value != "" {
			add("eq", option.Value, option.Label, option.Count)
		}
	}
	return r.pickCollectionValue(rs, picker, "Filter "+field, rows, func(state RunState, picked Record) RunState {
		predicate := PropertyPredicate{Field: field, Op: picked.Field("op").DisplayText(), Value: picked.Field("value").DisplayText()}
		screen := state.Screen().Pop().UpdateRegion(r.ID(), func(current Region) Region {
			current.nav = current.nav.WithFilter(current.nav.Filter().TogglePredicate(predicate))
			return current
		})
		return state.WithScreen(screen)
	})
}

// pickCollectionValue composes a configured page with ordinary records and a selection action.
func (r Region) pickCollectionValue(rs RunState, view, title string, rows []Record, choose func(RunState, Record) RunState) RunState {
	loader := rs.Screen().Top().Page().Loader()
	if loader == nil {
		return rs.Fail(fmt.Errorf("collection picker requires a page loader"))
	}
	page, err := loader.Open(Route{View: view, Params: Map{"title": title, "items": rows}})
	if err != nil {
		return rs.Fail(err)
	}
	page = page.UpdateRegion(page.FocusID(), func(region Region) Region { return region.WithSelection(choose) })
	return rs.WithScreen(rs.Screen().Push(page))
}
