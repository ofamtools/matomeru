package app

import (
	"strings"
	"testing"
)

const sampleChangelog = "# Changelog\n\n## Unreleased\n\n- new thing\n\n## v1.61.0\n\n- picker\n\n## v1.60.0\n\n- budgets\n"

func TestChangelogBetween(t *testing.T) {
	got := changelogBetween(sampleChangelog, "v1.60.0", "v1.61.0")
	if !strings.Contains(got, "### v1.61.0") || !strings.Contains(got, "- picker") {
		t.Fatalf("missing installed section: %q", got)
	}
	if strings.Contains(got, "v1.60.0") || strings.Contains(got, "Unreleased") {
		t.Fatalf("running version and Unreleased must be excluded for a tagged install: %q", got)
	}
	if got := changelogBetween(sampleChangelog, "v1.60.0", "v1.61.0-3-gabc1234"); !strings.Contains(got, "### Unreleased") {
		t.Fatalf("untagged install must include Unreleased: %q", got)
	}
	if got := changelogBetween(sampleChangelog, "v1.61.0", "v1.61.0"); got != "" {
		t.Fatalf("equal versions must give no entries: %q", got)
	}
}
