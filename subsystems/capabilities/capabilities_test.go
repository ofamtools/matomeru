package capabilities_test

import (
	"errors"
	"slices"
	"sync"
	"testing"

	"ofam.dev/matomeru/subsystems/capabilities"
	"ofam.dev/matomeru/subsystems/values"
)

type responder struct {
	kind string
	caps []values.Capability
}

func (r *responder) NounKind() string                  { return r.kind }
func (r *responder) LocalMode() string                 { return "" }
func (r *responder) Ref() values.Ref                   { return values.Ref{Kind: r.kind, ID: r.kind} }
func (r *responder) Capabilities() []values.Capability { return r.caps }

func newResponder(kind string, names ...string) *responder {
	r := &responder{kind: kind}
	for _, name := range names {
		r.caps = append(r.caps, values.Capability{
			Name:  name,
			Owner: r.Ref(),
			Apply: func(state values.RunState, args values.Args) values.RunState {
				return state.WithValue("owner", r.Ref()).WithValue("arg", args.String("arg", ""))
			},
		})
	}
	return r
}

func TestFocusedFirstResolution(t *testing.T) {
	focused := newResponder("textinput", "edit", "submit", "edit")
	chain := values.NewResponderChain([]values.Capable{
		focused,
		newResponder("record", "edit", "save"),
		newResponder("region", "submit", "move"),
		newResponder("page", "close", "save"),
		newResponder("app", "quit", "close"),
	}, nil, nil, nil)
	path := chain.Path()
	caps := capabilities.New(path)
	got := caps.Names()
	want := []string{"edit", "submit", "save", "move", "close", "quit"}
	if !slices.Equal(got, want) || !slices.Equal(capabilities.Names(path), want) {
		t.Fatalf("capability names = %q, want %q", got, want)
	}

	mapping := caps.Mapping()
	if len(mapping) != len(want) || mapping["edit"].Owner != focused.Ref() ||
		capabilities.Mapping(path)["edit"].Owner != focused.Ref() {
		t.Fatalf("wrong focused capability in %v", mapping)
	}
	mapping["edit"] = values.Capability{}
	got[0] = "overwritten"
	if c, ok := caps.Get("edit"); !ok || c.Owner != focused.Ref() || caps.Names()[0] != "edit" {
		t.Fatalf("modifying a returned collection affected edit: %+v, %t", c, ok)
	}
	if c, ok := capabilities.Get(path, "edit"); !ok || c.Owner != focused.Ref() {
		t.Fatalf("package Get(edit) = %+v, %t", c, ok)
	}
	if !caps.Has("edit") || !capabilities.Has(path, "edit") || caps.Has("missing") || capabilities.Has(path, "missing") {
		t.Fatal("Has disagreed with focused-first resolution")
	}

	state := values.NewRunState(values.Screen{}, values.Map{"seed": true})
	args := values.Args{"arg": "provided"}
	for _, result := range []values.RunState{caps.Invoke("edit", state, args), capabilities.Invoke(path, "edit", state, args)} {
		owner, _ := result.Value("$step.owner")
		arg, _ := result.Value("$step.arg")
		seed, _ := result.Value("seed")
		if result.Err() != nil || owner != focused.Ref() || arg != "provided" || seed != true {
			t.Fatalf("Invoke(edit) = %v, err %v", result.Values(), result.Err())
		}
	}
	path[0] = newResponder("replacement", "edit")
	if c, _ := caps.Get("edit"); c.Owner != focused.Ref() {
		t.Fatalf("changing the source slice changed the decorator's responder: %+v", c)
	}
	focused.caps = nil
	if c, _ := caps.Get("edit"); c.Owner.Kind != "record" {
		t.Fatalf("resolution failed to pick up the responder's live capabilities: %+v", c)
	}
}

func TestInvokeUnavailable(t *testing.T) {
	first := newResponder("record")
	first.caps = []values.Capability{{Name: "move"}}
	caps := capabilities.New([]values.Capable{first, newResponder("app", "move")})
	for _, action := range []string{"move", "unknown"} {
		if result := caps.Invoke(action, values.RunState{}, nil); result.Err() == nil {
			t.Errorf("Invoke(%q) discarded an unavailable action without an error", action)
		}
	}
	cause := errors.New("existing failure")
	if result := caps.Invoke("unknown", (values.RunState{}).Fail(cause), nil); !errors.Is(result.Err(), cause) {
		t.Fatalf("Invoke overwrote existing error: %v", result.Err())
	}
}

func TestConcurrentResolution(t *testing.T) {
	caps := capabilities.New([]values.Capable{newResponder("record", "edit", "save")})
	var workers sync.WaitGroup
	for range 24 {
		workers.Go(func() {
			for range 16 {
				delete(caps.Mapping(), "edit")
				if !caps.Has("edit") || len(caps.Names()) != 2 {
					t.Error("concurrent readers lost a capability")
					return
				}
			}
		})
	}
	workers.Wait()
}
