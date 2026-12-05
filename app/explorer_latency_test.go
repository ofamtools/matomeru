package app

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// TestExplorerCursorLatency measures how long a key takes in the Explorer on
// a large store: typing a filter on the nouns list and applying it, moving
// down the list (each move composes another noun's records index), the first
// time and again, and moving in a large noun's records. It writes no assertion; it runs only with
// MTM_EXPLORER_LATENCY set (it creates tens of thousands of records) and
// prints the timings.
func TestExplorerCursorLatency(t *testing.T) {
	if os.Getenv("MTM_EXPLORER_LATENCY") == "" {
		t.Skip("set MTM_EXPLORER_LATENCY=1 to measure (creates 20,000+ records)")
	}
	for _, sizes := range [][]int{{4000, 4000, 4000, 4000, 4000}, {100, 100, 100, 100, 20000}} {
		t.Run(fmt.Sprint(sizes), func(t *testing.T) { explorerLatency(t, sizes) })
	}
}

func explorerLatency(t *testing.T, sizes []int) {
	a, d := newRouteApp(t, map[string]any{SetExplorerGnOpens: "regions"})
	reg := a.Store.Registry()
	start := time.Now()
	for i, n := range sizes {
		kind := fmt.Sprintf("lat.k%d", i)
		reg.Register(data.Schema{Kind: kind, Title: fmt.Sprintf("Latk%d", i), Plural: fmt.Sprintf("Latk%ds", i), SummaryField: "title",
			Fields: []data.FieldSpec{{Name: "title", Type: core.ParamString}, {Name: "n", Type: core.ParamInt}}})
		for j := range n {
			if _, _, err := a.Store.Create(data.CreateInput{Kind: kind, Fields: map[string]any{"title": fmt.Sprintf("record %d of %s", j, kind), "n": j}}, User); err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Logf("created %v records in %v", sizes, time.Since(start))
	d.Send(resize(160, 45))
	d.Keys("g", "n")
	settleNouns(a)
	settleNouns(a)
	move := func(keys ...string) time.Duration {
		t0 := time.Now()
		d.Keys(keys...)
		_ = d.Frame()
		return time.Since(t0)
	}
	report := func(label string, ds []time.Duration) {
		sorted := append([]time.Duration(nil), ds...)
		sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
		var parts []string
		for _, x := range ds {
			parts = append(parts, x.Round(time.Millisecond/10).String())
		}
		t.Logf("%-34s median %v max %v  [%s]", label, sorted[len(sorted)/2].Round(time.Millisecond/10), sorted[len(sorted)-1].Round(time.Millisecond/10), strings.Join(parts, " "))
	}
	// Typing the filter (a preview unless filter.previewOnType is off: the
	// list and the records beside it are not rebuilt), then enter applies it.
	d.Keys("/")
	_ = d.Frame()
	var typed []time.Duration
	for _, r := range "Latk" {
		typed = append(typed, move(string(r)))
	}
	report("filter keystroke", typed)
	report("filter enter", []time.Duration{move("enter")})
	settleNouns(a)
	_ = d.Frame()
	var cold, warm []time.Duration
	for range len(sizes) - 1 {
		cold = append(cold, move("j"))
	}
	for range len(sizes) - 1 {
		move("k")
	}
	for range len(sizes) - 1 {
		warm = append(warm, move("j"))
	}
	report("nouns j, first visit", cold)
	report("nouns j, again", warm)
	d.Keys("enter") // into the last noun's records
	var rows []time.Duration
	for range 20 {
		rows = append(rows, move("j"))
	}
	report(fmt.Sprintf("records j in %d records", sizes[len(sizes)-1]), rows)
}
