package actions

import "ofam.dev/matomeru/subsystems/values"

// DefaultKey names the instance this package's shorthand functions use.
const DefaultKey = values.DefaultKey

// instances holds the named Actions instances of this process.
var instances = values.NewNamed[Actions]("actions", nil)

// Get returns the instance under key (DefaultKey when key is empty).
func Get(key string) (*Actions, bool) { return instances.Get(key) }

// Remove drops the instance under key and reports whether there was one.
func Remove(key string) bool { return instances.Remove(key) }

// Keys lists the registered keys, sorted.
func Keys() []string { return instances.Keys() }

// Register puts inst under key (DefaultKey when key is empty), replacing any
// earlier instance.
func Register(key string, inst *Actions) { instances.Register(key, inst) }

// Evaluate is Actions.Evaluate on the DefaultKey instance.
func Evaluate(ev values.InputEvent, screen values.Screen) (values.Evaluation, error) {
	a, err := instances.Default()
	if err != nil {
		return values.Evaluation{}, err
	}
	return a.Evaluate(ev, screen), nil
}

// Execute is Actions.Execute on the DefaultKey instance.
func Execute(eval values.Evaluation) (values.ActionRun, error) {
	a, err := instances.Default()
	if err != nil {
		return values.ActionRun{}, err
	}
	return a.Execute(eval), nil
}

// Cancel is Actions.Cancel on the DefaultKey instance.
func Cancel(run values.ActionRun) (values.ActionRun, error) {
	a, err := instances.Default()
	if err != nil {
		return values.ActionRun{}, err
	}
	return a.Cancel(run), nil
}
