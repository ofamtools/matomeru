package data

import (
	"slices"
	"testing"
	"time"
)

func TestFilterFocusProjects(t *testing.T) {
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	items := []string{"apollo", "borealis", "bucket", ""}
	id := func(s string) string { return s }
	cfg := FocusConfig{CaptureBucketID: "bucket"}
	if got := FilterFocusProjects(items, cfg, now, id); !slices.Equal(got, items) || FocusProjectsKey(cfg, now) != "" {
		t.Fatalf("an empty focus list hides %v", got)
	}
	cfg = TogglePriorityProject(cfg, "apollo", now)
	if got := FilterFocusProjects(items, cfg, now, id); !slices.Equal(got, []string{"apollo", "bucket", ""}) {
		t.Fatalf("focus keeps %v, want the priority project, the capture bucket and the unassociated item", got)
	}
	if FocusProjectsKey(cfg, now) == "" {
		t.Fatal("the cache key ignores the focus list")
	}
	if got := FilterFocusProjects(items, cfg, now.AddDate(0, 0, 1), id); !slices.Equal(got, items) {
		t.Fatalf("yesterday's focus list still hides: %v", got)
	}
}
