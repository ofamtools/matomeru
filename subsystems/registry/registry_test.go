package registry_test

import (
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"

	"ofam.dev/matomeru/subsystems/registry"
	"ofam.dev/matomeru/subsystems/values"
)

// thing is a minimal Instance; rev tells two snapshots of one Ref apart.
type thing struct {
	kind, id string
	rev      int
}

func (t thing) Ref() values.Ref  { return values.Ref{Kind: t.kind, ID: t.id} }
func (t thing) NounKind() string { return t.kind }
func (t thing) Title() string    { return fmt.Sprintf("%s#%d", t.id, t.rev) }

func thingBuilder(kind string) registry.Builder {
	return func(props values.Map) (values.Instance, error) {
		id, _ := props["id"].(string)
		if id == "" {
			return nil, errors.New("id required")
		}
		return thing{kind: kind, id: id}, nil
	}
}

// sliceSource serves items lazily and counts how often it is asked.
func sliceSource(items []values.Instance, calls *int) registry.Source {
	return func(offset, limit int) ([]values.Instance, int, error) {
		*calls++
		if offset >= len(items) {
			return nil, len(items), nil
		}
		end := min(offset+limit, len(items))
		return items[offset:end], len(items), nil
	}
}

func things(kind string, ids ...string) []values.Instance {
	out := make([]values.Instance, len(ids))
	for i, id := range ids {
		out[i] = thing{kind: kind, id: id}
	}
	return out
}

func ids(items []values.Instance) []string {
	out := make([]string, len(items))
	for i, inst := range items {
		out[i] = inst.Ref().ID
	}
	return out
}

func wantEqual(t *testing.T, what string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%s = %v, want %v", what, got, want)
	}
}

func TestKindsActiveKindsAndCounts(t *testing.T) {
	e := registry.New()
	calls := 0
	e.Register("zebra", thingBuilder("zebra"))
	e.Register("apple", thingBuilder("apple"))
	e.Register("apple", thingBuilder("apple"))
	e.RegisterSource("mango", sliceSource(things("mango", "m1", "m2"), &calls))
	e.RegisterSource("empty", sliceSource(nil, &calls))
	e.Track(thing{kind: "loose", id: "l1"})
	if _, err := e.Make("zebra", values.Map{"id": "z1"}); err != nil {
		t.Fatalf("Make: %v", err)
	}

	wantEqual(t, "Kinds", e.Kinds(), []string{"apple", "empty", "loose", "mango", "zebra"})
	wantEqual(t, "ActiveKinds", e.ActiveKinds(), []string{"loose", "mango", "zebra"})
	wantEqual(t, "Counts", e.Counts(), []values.KindCount{
		{Kind: "apple", Count: 0}, {Kind: "empty", Count: 0}, {Kind: "loose", Count: 1},
		{Kind: "mango", Count: 2}, {Kind: "zebra", Count: 1},
	})

	// A kind known only through a tracked instance goes when the instance does.
	e.Release(values.Ref{Kind: "loose", ID: "l1"})
	wantEqual(t, "Kinds after release", e.Kinds(), []string{"apple", "empty", "mango", "zebra"})
}

func TestMakeTrackReleaseGet(t *testing.T) {
	e := registry.New()
	e.Register("thing", thingBuilder("thing"))

	if _, err := e.Make("ghost", nil); err == nil {
		t.Fatal("Make of a kind with no builder: want error")
	}
	if _, err := e.Make("thing", values.Map{}); err == nil {
		t.Fatal("Make with a failing builder: want error")
	}
	if all, _ := e.AllForKind("thing"); len(all) != 0 {
		t.Fatalf("failed Make tracked %d instances", len(all))
	}

	a, err := e.Make("thing", values.Map{"id": "a"})
	if err != nil {
		t.Fatalf("Make: %v", err)
	}
	if _, err := e.Make("thing", values.Map{"id": "b"}); err != nil {
		t.Fatalf("Make: %v", err)
	}
	if got, ok := e.Get(a.Ref()); !ok || got != a {
		t.Fatalf("Get(%v) = %v, %v", a.Ref(), got, ok)
	}

	// A new snapshot of the same Ref replaces the old one in place.
	e.Track(thing{kind: "thing", id: "a", rev: 7})
	e.Track(nil)
	all, _ := e.AllForKind("thing")
	wantEqual(t, "ids after re-Track", ids(all), []string{"a", "b"})
	wantEqual(t, "replaced snapshot", all[0].Title(), "a#7")
	wantEqual(t, "Counts", e.Counts(), []values.KindCount{{Kind: "thing", Count: 2}})

	if !e.Release(a.Ref()) {
		t.Fatal("Release of a live ref = false")
	}
	if e.Release(a.Ref()) || e.Release(values.Ref{Kind: "nope", ID: "x"}) {
		t.Fatal("Release of an absent ref = true")
	}
	if _, ok := e.Get(a.Ref()); ok {
		t.Fatal("Get after Release still finds the instance")
	}
	all, _ = e.AllForKind("thing")
	wantEqual(t, "ids after Release", ids(all), []string{"b"})
}

func TestAllForKindLiveAndSource(t *testing.T) {
	e := registry.New()
	if all, err := e.AllForKind("unknown"); err != nil || len(all) != 0 {
		t.Fatalf("AllForKind(unknown) = %v, %v", all, err)
	}

	for _, id := range []string{"c", "a", "b"} {
		e.Track(thing{kind: "live", id: id})
	}
	all, err := e.AllForKind("live")
	if err != nil {
		t.Fatalf("AllForKind(live): %v", err)
	}
	wantEqual(t, "live order", ids(all), []string{"c", "a", "b"})

	// A source bigger than one read chunk is read whole.
	big := make([]string, 450)
	for i := range big {
		big[i] = fmt.Sprintf("s%03d", i)
	}
	calls := 0
	e.RegisterSource("stored", sliceSource(things("stored", big...), &calls))
	all, err = e.AllForKind("stored")
	if err != nil || len(all) != 450 {
		t.Fatalf("AllForKind(stored) = %d items, %v", len(all), err)
	}

	// Live instances merge in: one the source holds is listed once (as the
	// live snapshot), one it lacks follows the source's.
	e.Track(thing{kind: "stored", id: "s001", rev: 9})
	e.Track(thing{kind: "stored", id: "extra"})
	all, _ = e.AllForKind("stored")
	if len(all) != 451 || all[1].Title() != "s001#9" || all[450].Ref().ID != "extra" {
		t.Fatalf("merged: %d items, [1]=%s, last=%s", len(all), all[1].Title(), all[len(all)-1].Ref().ID)
	}
	wantEqual(t, "merged count", e.Counts()[1], values.KindCount{Kind: "stored", Count: 451})

	boom := errors.New("boom")
	e.RegisterSource("broken", func(int, int) ([]values.Instance, int, error) { return nil, 0, boom })
	if _, err := e.AllForKind("broken"); !errors.Is(err, boom) {
		t.Fatalf("AllForKind(broken) err = %v", err)
	}
	if _, err := e.PageForKind("broken", 2); !errors.Is(err, boom) {
		t.Fatalf("PageForKind(broken) err = %v", err)
	}
}

type pageWant struct {
	number  int
	ids     []string
	hasPrev bool
	hasNext bool
}

func checkPage(t *testing.T, step string, p values.PagedSet, err error, want pageWant) values.PagedSet {
	t.Helper()
	if err != nil {
		t.Fatalf("%s: %v", step, err)
	}
	got := pageWant{number: p.PageNumber(), ids: ids(p.Items()), hasPrev: p.HasPrev(), hasNext: p.HasNext()}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%s = %+v, want %+v", step, got, want)
	}
	if p.TotalPages() != 3 || p.TotalItems() != 5 || p.PageSize() != 2 || p.Empty() {
		t.Fatalf("%s: pages=%d items=%d size=%d empty=%v", step, p.TotalPages(), p.TotalItems(), p.PageSize(), p.Empty())
	}
	return p
}

func walkFivePages(t *testing.T, e *registry.Registry, kind string) {
	t.Helper()
	one := pageWant{number: 1, ids: []string{"i0", "i1"}, hasNext: true}
	two := pageWant{number: 2, ids: []string{"i2", "i3"}, hasPrev: true, hasNext: true}
	three := pageWant{number: 3, ids: []string{"i4"}, hasPrev: true}

	p, err := e.PageForKind(kind, 2)
	p = checkPage(t, "page 1", p, err, one)
	wantEqual(t, "Kind", p.Kind(), kind)
	if _, err := p.PrevPage(); err == nil {
		t.Fatal("PrevPage on page 1: want error")
	}
	next, err := p.NextPage()
	p = checkPage(t, "NextPage", next, err, two)
	next, err = p.NextPage()
	p = checkPage(t, "NextPage again", next, err, three)
	if _, err := p.NextPage(); err == nil {
		t.Fatal("NextPage on the last page: want error")
	}
	next, err = p.PrevPage()
	p = checkPage(t, "PrevPage", next, err, two)
	next, err = p.FirstPage()
	p = checkPage(t, "FirstPage", next, err, one)
	next, err = p.LastPage()
	p = checkPage(t, "LastPage", next, err, three)
	next, err = p.GoToPage(2)
	p = checkPage(t, "GoToPage(2)", next, err, two)
	if _, err := p.GoToPage(0); err == nil {
		t.Fatal("GoToPage(0): want error")
	}
}

func TestPageForKindLive(t *testing.T) {
	e := registry.New()
	for _, inst := range things("live", "i0", "i1", "i2", "i3", "i4") {
		e.Track(inst)
	}
	walkFivePages(t, e, "live")

	// A page turned to later sees what the registry holds then.
	p, _ := e.PageForKind("live", 2)
	e.Release(values.Ref{Kind: "live", ID: "i4"})
	p, err := p.NextPage()
	if err != nil || p.TotalItems() != 4 || p.TotalPages() != 2 || p.HasNext() {
		t.Fatalf("after release: items=%d pages=%d next=%v err=%v", p.TotalItems(), p.TotalPages(), p.HasNext(), err)
	}
}

func TestPageForKindSourceIsLazy(t *testing.T) {
	e := registry.New()
	calls := 0
	e.RegisterSource("stored", sliceSource(things("stored", "i0", "i1", "i2", "i3", "i4"), &calls))
	walkFivePages(t, e, "stored")

	calls = 0
	p, _ := e.PageForKind("stored", 2)
	if _, err := p.NextPage(); err != nil {
		t.Fatal(err)
	}
	wantEqual(t, "source calls for two pages", calls, 2)
}

func TestPageForKindEmptyAndDefaultSize(t *testing.T) {
	e := registry.New()
	e.Register("thing", thingBuilder("thing"))
	for _, kind := range []string{"thing", "unknown"} {
		p, err := e.PageForKind(kind, 2)
		if err != nil {
			t.Fatalf("PageForKind(%s): %v", kind, err)
		}
		if p.TotalItems() != 0 || p.TotalPages() != 0 || p.HasNext() || p.HasPrev() || !p.Empty() || len(p.Items()) != 0 {
			t.Fatalf("%s: empty page = items %d pages %d next %v prev %v empty %v", kind, p.TotalItems(), p.TotalPages(), p.HasNext(), p.HasPrev(), p.Empty())
		}
		if last, err := p.LastPage(); err != nil || last.PageNumber() != 1 {
			t.Fatalf("%s: LastPage of empty = page %d, %v", kind, last.PageNumber(), err)
		}
	}
	p, _ := e.PageForKind("thing", 0)
	wantEqual(t, "default page size", p.PageSize(), values.DefaultPageSize)
}

func TestConcurrentUse(t *testing.T) {
	e := registry.New()
	e.Register("thing", thingBuilder("thing"))
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range 50 {
				id := fmt.Sprintf("w%d-%d", i, j)
				inst, _ := e.Make("thing", values.Map{"id": id})
				e.Kinds()
				e.Counts()
				_, _ = e.PageForKind("thing", 5)
				if j%2 == 0 {
					e.Release(inst.Ref())
				}
			}
		}()
	}
	wg.Wait()
	all, _ := e.AllForKind("thing")
	wantEqual(t, "survivors", len(all), 200)
}
