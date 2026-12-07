package decks

import "ofam.dev/matomeru/subsystems/values"

const DefaultKey = values.DefaultKey

var instances = values.NewNamed[Decks]("decks", nil)

func Register(key string, inst *Decks) *Decks { return instances.Register(key, inst) }
func Get(key string) (*Decks, bool)           { return instances.Get(key) }
func Remove(key string) bool                  { return instances.Remove(key) }
func Keys() []string                          { return instances.Keys() }

func Create(spec DeckSpec) (Deck, error) {
	d, err := instances.Default()
	if err != nil {
		return Deck{}, err
	}
	return d.Create(spec)
}

func Open(ref values.Ref) (Deck, error) {
	d, err := instances.Default()
	if err != nil {
		return Deck{}, err
	}
	return d.Open(ref)
}

func Submit(ref values.Ref, target SubmitTarget) (Submission, error) {
	d, err := instances.Default()
	if err != nil {
		return Submission{}, err
	}
	return d.Submit(ref, target)
}
