package decks

import (
	"encoding/json"
	"fmt"
	"iter"
	"slices"
	"strconv"
	"strings"

	"ofam.dev/matomeru/subsystems/values"
)

// OpenPage opens the review deck for an authored page. The page's tree remains
// the source of the original content. Review choices are stored on deck entries.
func (d *Decks) OpenPage(ref values.Ref) (Deck, error) {
	deck, created, err := d.engine.openPage(ref)
	if created {
		d.engine.emitCreated(deck)
	}
	return deck, err
}

func (e *engine) openPage(ref values.Ref) (Deck, bool, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	page, err := e.reader.Load(ref)
	if err != nil {
		return Deck{}, false, err
	}
	if linked := fieldRef(page, DeckKind); !linked.IsZero() {
		deck, err := e.load(linked)
		return deck, false, err
	}
	deck, err := e.authoredDeck(page)
	if err != nil || !deck.Ref().IsZero() {
		return deck, false, err
	}
	spec, err := authoredDeckSpec(page)
	if err != nil {
		return Deck{}, false, err
	}
	deck, err = e.storeDeckLocked(spec, page.Ref())
	return deck, err == nil, err
}

func (e *engine) authoredDeck(page values.Record) (Deck, error) {
	matches, err := e.reader.Related(page.Ref(), DeckKind)
	if err != nil {
		return Deck{}, err
	}
	for _, record := range matches {
		if record.Field("archiveStatus").DisplayText() != "archived" && fieldRef(record, "sourcePage") == page.Ref() {
			return e.load(record.Ref())
		}
	}
	return Deck{}, nil
}

func authoredDeckSpec(page values.Record) (DeckSpec, error) {
	root, err := decodeAuthoredNode(page.Field("root").Value)
	if err != nil {
		return DeckSpec{}, fmt.Errorf("%w: root of %s: %w", ErrInvalid, page.Ref(), err)
	}
	spec := DeckSpec{
		Title: page.Title(), Description: page.Field("summary").DisplayText(),
		Task: fieldRef(page, "task"), Lane: fieldRef(page, "lane"), OriginPane: fieldRef(page, "pane"),
	}
	root.entries(page.Ref(), &spec.Entries)
	if len(spec.Entries) == 0 {
		entry := root.entry(page.Ref(), 1, nil)
		entry.Title = page.Title()
		if entry.Description == "" {
			entry.Description = authoredPageBody(page)
		}
		spec.Entries = []EntrySpec{entry}
	}
	return spec, nil
}

func authoredPageBody(page values.Record) string {
	for _, name := range []string{"markdown", "body", "summary"} {
		if text := page.Field(name).DisplayText(); strings.TrimSpace(text) != "" {
			return text
		}
	}
	return ""
}

// authoredNode reads the existing ViewNode JSON vocabulary using only the
// properties a review card projects. Its original data travels with the entry.
type authoredNode values.Map

func decodeAuthoredNode(value any) (authoredNode, error) {
	var root authoredNode
	if encoded, ok := value.(string); ok {
		if strings.TrimSpace(encoded) == "" {
			return nil, nil
		}
		err := json.Unmarshal([]byte(encoded), &root)
		return root, err
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	err = json.Unmarshal(encoded, &root)
	return root, err
}

func (n authoredNode) text(name string) string {
	return values.Args(n).String(name, "")
}

func (n authoredNode) properties() values.Args {
	props, _ := n["props"].(values.Map)
	return props
}

func (n authoredNode) children() iter.Seq[authoredNode] {
	return authoredNodes(n["children"])
}

func authoredNodes(value any) iter.Seq[authoredNode] {
	items, _ := value.([]any)
	return func(yield func(authoredNode) bool) {
		for _, item := range items {
			if fields, ok := item.(values.Map); ok && !yield(fields) {
				return
			}
		}
	}
}

func (n authoredNode) entries(page values.Ref, entries *[]EntrySpec) {
	switch n.text("kind") {
	case "card", "form", "input":
		*entries = append(*entries, n.entry(page, len(*entries)+1, n.cardChoices(nil)))
		for child := range n.children() {
			child.nestedCards(page, entries)
		}
	default:
		if choices := n.actions(nil); len(choices) > 0 {
			*entries = append(*entries, n.entry(page, len(*entries)+1, choices))
		}
		for child := range n.children() {
			child.entries(page, entries)
		}
	}
}

func (n authoredNode) nestedCards(page values.Ref, entries *[]EntrySpec) {
	if n.text("kind") == "card" {
		n.entries(page, entries)
		return
	}
	for child := range n.children() {
		child.nestedCards(page, entries)
	}
}

func (n authoredNode) entry(page values.Ref, ordinal int, choices []authoredChoice) EntrySpec {
	title := n.text("title")
	if title == "" {
		title = n.properties().String("label", n.text("id"))
	}
	if title == "" {
		title = fmt.Sprintf("Item %d", ordinal)
	}
	entry := EntrySpec{Title: title, Description: n.description()}
	metadata := values.Map{"sourcePage": page, "sourceNode": n}
	if len(choices) > 0 {
		sources := make(values.Map, len(choices))
		for _, choice := range choices {
			entry.Actions = append(entry.Actions, choice.option)
			sources[choice.option.ID] = choice.source
		}
		metadata["sourceActions"] = sources
	}
	entry.Meta = metadata
	return entry
}

func (n authoredNode) description() string {
	props := n.properties()
	for _, name := range []string{"summary", "description", "markdown", "text", "body"} {
		if text := props.String(name, ""); strings.TrimSpace(text) != "" {
			return text
		}
	}
	var text []string
	for child := range n.children() {
		if body := child.description(); body != "" {
			text = append(text, body)
		}
	}
	return strings.Join(text, "\n\n")
}

type authoredChoice struct {
	option ActionChoice
	source authoredNode
}

func (n authoredNode) actions(choices []authoredChoice) []authoredChoice {
	for _, raw := range []any{n["actions"], n.properties()["actions"]} {
		for action := range authoredNodes(raw) {
			choices = appendAuthoredChoice(choices, action)
		}
	}
	return choices
}

func (n authoredNode) cardChoices(choices []authoredChoice) []authoredChoice {
	choices = n.actions(choices)
	if n.text("kind") == "form" {
		choices = n.formChoices(choices)
	}
	for child := range n.children() {
		if child.text("kind") != "card" {
			choices = child.cardChoices(choices)
		}
	}
	return choices
}

func (n authoredNode) formChoices(choices []authoredChoice) []authoredChoice {
	for field := range authoredNodes(n.properties()["fields"]) {
		for _, option := range values.Args(field).Strings("enum") {
			if option != "" {
				choices = appendAuthoredChoice(choices, authoredNode{
					"id": option, "label": option,
					"command": n.properties().String("onSubmit", ""),
					"args":    values.Map{field.text("name"): option},
				})
			}
		}
	}
	return choices
}

func appendAuthoredChoice(choices []authoredChoice, action authoredNode) []authoredChoice {
	id := strings.TrimSpace(action.text("id"))
	if id == "" {
		id = strings.TrimSpace(action.text("value"))
	}
	if id == "" {
		id = strings.TrimSpace(action.text("command"))
	}
	label := strings.TrimSpace(action.text("label"))
	if id == "" && label == "" {
		return choices
	}
	if id == "" {
		id = "action-" + strconv.Itoa(len(choices)+1)
	}
	for base, n := id, 2; slices.ContainsFunc(choices, func(c authoredChoice) bool { return c.option.ID == id }); n++ {
		id = base + "-" + strconv.Itoa(n)
	}
	if label == "" {
		label = id
	}
	return append(choices, authoredChoice{
		option: ActionChoice{ID: id, Label: label, Description: action.text("description"), Tone: action.text("tone")},
		source: action,
	})
}
