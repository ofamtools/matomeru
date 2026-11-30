package data

import (
	"strings"
	"time"
)

// Daily focus over project lists: while today has priority projects, every
// surface that lists projects (or records grouped under a project) keeps only
// today's priority projects and the capture bucket. Records with no project
// always stay: unassociated work is never hidden. These are the one shared
// predicate and filter every surface calls.

// FocusNarrowsProjects reports whether today has a priority set, the
// condition under which project lists are narrowed.
func FocusNarrowsProjects(cfg FocusConfig, now time.Time) bool {
	return len(TodaysPriorityProjects(cfg, now)) > 0
}

// FocusKeepsProject reports whether a list narrowed by today's focus keeps
// a thing that belongs to projectID: always for "" (no project), always when
// today has no priority set, else only a priority project or the capture
// bucket.
func FocusKeepsProject(cfg FocusConfig, projectID string, now time.Time) bool {
	if projectID == "" || !FocusNarrowsProjects(cfg, now) {
		return true
	}
	return IsPriorityProject(cfg, projectID, now)
}

// FilterFocusProjects keeps the items FocusKeepsProject keeps, where
// projectOf names the root project an item belongs to ("" for none).
func FilterFocusProjects[T any](items []T, cfg FocusConfig, now time.Time, projectOf func(T) string) []T {
	if !FocusNarrowsProjects(cfg, now) {
		return items
	}
	out := make([]T, 0, len(items))
	for _, it := range items {
		if FocusKeepsProject(cfg, projectOf(it), now) {
			out = append(out, it)
		}
	}
	return out
}

// FocusProjectsKey is the part of a cache key the focus narrowing decides:
// "" when nothing is narrowed.
func FocusProjectsKey(cfg FocusConfig, now time.Time) string {
	if !FocusNarrowsProjects(cfg, now) {
		return ""
	}
	return "|focus:" + cfg.PriorityDate + ":" + strings.Join(cfg.PriorityProjects, ",") + ":" + cfg.CaptureBucketID
}
