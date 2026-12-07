package decks

import (
	"embed"
	"html/template"
	"net/url"
	"strings"
)

//go:embed deck.html deck.css deck.js
var deckAssets embed.FS

var deckTemplates = template.Must(template.New("review-deck").Funcs(template.FuncMap{
	"sheet":   func() template.CSS { return template.CSS(deckAsset("deck.css")) },
	"script":  func() template.JS { return template.JS(deckAsset("deck.js")) },
	"apiPath": func(deck Deck) string { return "/api/deck/" + url.PathEscape(deck.Ref().ID) },
	"card":    entryCard,
	"hasUngrouped": func(groups []DeckGroup) bool {
		for _, group := range groups {
			if group.Key() == "" {
				return true
			}
		}
		return false
	},
	"emptyGroup": func() emptyGroupHTML { return emptyGroupHTML{Label: "Ungrouped"} },
	"draft":      func(deck Deck) cardHTML { return cardHTML{Actions: deck.DefaultActions(), Custom: true} },
}).ParseFS(deckAssets, "deck.html"))

func deckAsset(name string) string {
	asset, err := deckAssets.ReadFile(name)
	if err != nil {
		panic(err)
	}
	return string(asset)
}

type emptyGroupHTML struct {
	Key, Label, Description  string
	DecidedCount, TotalCount int
	Entries                  DeckEntries
}

// cardHTML gives saved entries and the inline draft the same controls.
type cardHTML struct {
	ID          string
	Group       string
	Title       string
	Subtitle    string
	Description string
	Actions     []ActionChoice
	Decision    string
	Notes       string
	Custom      bool
	Submitted   bool
	Pending     bool
}

func entryCard(entry DeckEntry) cardHTML {
	decision, _ := entry.Decision()
	return cardHTML{
		ID: entry.ID(), Group: entry.GroupKey(), Title: entry.Title(),
		Subtitle: entry.Subtitle(), Description: entry.Description(),
		Actions: entry.Actions(), Decision: decision.ID, Notes: entry.Notes(),
		Custom: entry.IsOwnerAdded(), Submitted: entry.IsSubmitted(), Pending: entry.IsPendingSubmit(),
	}
}

// ToHTML renders a complete review deck with the shared shell and controls.
func (deck Deck) ToHTML() (string, error) { return renderDeckHTML("document", deck) }

// ToHTML renders the card fragment shared by deck and group pages.
func (entry DeckEntry) ToHTML() (string, error) { return renderDeckHTML("entry", entry) }

// ToHTML renders the group heading and its entry fragments.
func (group DeckGroup) ToHTML() (string, error) { return renderDeckHTML("group", group) }

// ToHTML renders the entries as a list of cards.
func (entries DeckEntries) ToHTML() (string, error) { return renderDeckHTML("entries", entries) }

func renderDeckHTML(name string, value any) (string, error) {
	var result strings.Builder
	if err := deckTemplates.ExecuteTemplate(&result, name, value); err != nil {
		return "", err
	}
	return result.String(), nil
}
