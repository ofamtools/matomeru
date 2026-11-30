package views

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/traits"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/tree"
)

func TestFeaturesPageViewSplitNavCollapseAndNounDetail(t *testing.T) {
	laneRef := core.Ref{Kind: "lane", ID: "5d7a7244b906"}
	groupRef := core.Ref{Kind: "task", ID: "grp-1"}
	thoughtRef := core.Ref{Kind: "task", ID: "raw-1"}

	spec := FeaturesPageSpec{
		RepoPath:  "/Users/dev/proj/matomeru",
		ActiveKey: "noun:schedule",
		NavGroups: []FeaturesNavGroup{
			{
				Key:       "pages",
				Title:     "By Page",
				Collapsed: true,
				Items: []FeaturesNavItem{
					{Key: "page:panes", Section: "pages", Label: "Panes", Icon: "▣"},
				},
			},
			{
				Key:   "nouns",
				Title: "By Noun",
				Items: []FeaturesNavItem{
					{Key: "noun:schedule", Section: "nouns", Label: "Schedule", Icon: "◷", Count: 2, Active: true},
					{Key: "noun:preset", Section: "nouns", Label: "Preset", Icon: "❖", Badge: "existing", Tone: "success", Status: "existing"},
					{Key: "noun:pr", Section: "nouns", Label: "Pull Request", Icon: "⎇", Badge: "planned", Tone: "warning", Status: "planned", Planned: true},
				},
			},
			{
				Key:   "groups",
				Title: "Organized Groups",
				Items: []FeaturesNavItem{
					{Key: "group:grp-1", Section: "groups", Label: "Self-Hosted Features", Icon: "◆"},
				},
			},
		},
		Detail: FeaturesDetailSpec{
			Kind:     "noun",
			Key:      "noun:schedule",
			Title:    "Schedule",
			Subtitle: "Recurring & one-shot daemon schedules",
			Summary:  "Declarative timers executed by the local Matomeru daemon.",
			Badges:   []ui.Badge{{Text: "noun", Tone: "accent"}, {Text: "2 live · 5 planned", Tone: "info"}},
			Highlights: []string{
				"Cron and one-shot expressions",
				"Daemon-managed execution with occurrence audit trail",
			},
			ImplementedVerbs: []FeaturesVerbRow{
				{ID: "schedule.pause", Description: "Pause the focused schedule", Keys: "p", CLI: "mtm schedule pause", MCP: "data.edit", Implemented: true},
				{ID: "schedule.resume", Description: "Resume the focused schedule", Keys: "", Implemented: true},
			},
			PlannedVerbs: []FeaturesVerbRow{
				{ID: "schedule.run_now", Category: "execution", Description: "Trigger an immediate ad-hoc execution"},
			},
			LinkedGroups: []FeaturesLinkedItem{
				{ID: "grp-1", Title: "Schedule Power Verbs", Subtitle: "Organized under Features Wishlist", Status: "active", Tone: "accent", Ref: &groupRef},
			},
			LinkedLanes: []FeaturesLinkedItem{
				{ID: "lane-1", Title: "Self-Hosted Features Page", Subtitle: "repo: matomeru", Status: "running", Tone: "accent", Ref: &laneRef},
			},
			RawThoughts: []FeaturesLinkedItem{
				{ID: "raw-1", Title: "Add cron next-3-runs preview", Subtitle: "captured via quick capture", Ref: &thoughtRef},
			},
		},
		Facts: map[string]any{"customFlag": true},
	}

	root := FeaturesPageView(spec)
	if root.ID != "features.page" || root.Scope != ScopeFeaturesPage {
		t.Fatalf("root = (%q, %q), want (features.page, %q)", root.ID, root.Scope, ScopeFeaturesPage)
	}

	split := root.Find("features.split")
	if split == nil || split.Kind != ui.KindSplit || split.Ratio != 0.20 {
		t.Fatalf("split = %+v, want 0.20 ratio split", split)
	}

	// Verify truthful root facts.
	if root.Facts["activeItem"] != "noun:schedule" ||
		root.Facts["section"] != "noun" ||
		root.Facts["planned"] != false ||
		root.Facts["verbCount"] != 2 ||
		root.Facts["plannedVerbCount"] != 1 ||
		root.Facts["hasCapture"] != false ||
		root.Facts["captureExpanded"] != false ||
		root.Facts["customFlag"] != true {
		t.Fatalf("unexpected root facts: %+v", root.Facts)
	}

	// The left rail is one real tree widget declaring the filter trait.
	navTree := root.Find(FeaturesNavTreeID)
	if navTree == nil || navTree.Kind != ui.KindTree || !navTree.Focusable || navTree.Scope != ScopeFeaturesNav ||
		!slices.Contains(navTree.Traits, traits.TraitFilter) {
		t.Fatalf("features nav must be a focusable KindTree with the filter trait, got %+v", navTree)
	}
	// The selected (active) row's facts surface on the tree node.
	if navTree.Facts["navItem"] != "noun:schedule" || navTree.Facts["active"] != true {
		t.Fatalf("nav tree facts do not describe the active row: %+v", navTree.Facts)
	}

	// Collapsed "pages" group keeps its header row, while its children are omitted.
	tm := NewFeaturesNavTree(spec.NavGroups, spec.ActiveKey)
	rows := map[string]tree.VisibleRow{}
	for _, r := range tm.Flatten() {
		rows[r.ID] = r
	}
	if hdr, ok := rows[FeaturesGroupPrefix+"pages"]; !ok || !hdr.Folded || hdr.Node.Facts["navGroup"] != "pages" {
		t.Fatalf("expected folded pages header row, got %+v", hdr)
	}
	if _, ok := rows[FeaturesNavPrefix+"page:panes"]; ok {
		t.Fatalf("collapsed group items must not be rendered")
	}

	// Expanded "nouns" group items carry truthful facts.
	schedNav := rows[FeaturesNavPrefix+"noun:schedule"].Node
	if schedNav.Facts["navItem"] != "noun:schedule" || schedNav.Facts["active"] != true || schedNav.Gutter == "" {
		t.Fatalf("unexpected schedule nav node: %+v", schedNav)
	}
	prNav := rows[FeaturesNavPrefix+"noun:pr"].Node
	if prNav.Facts["planned"] != true || prNav.Facts["nounStatus"] != "planned" ||
		prNav.Facts["existing"] != false || prNav.Tone != "warning" || prNav.Badge != "planned" {
		t.Fatalf("unexpected planned pr nav node: %+v", prNav)
	}
	presetNav := rows[FeaturesNavPrefix+"noun:preset"].Node
	if presetNav.Facts["nounStatus"] != "existing" || presetNav.Facts["existing"] != true ||
		presetNav.Facts["planned"] != false || presetNav.Tone != "success" || presetNav.Badge != "existing" {
		t.Fatalf("unexpected existing preset nav node: %+v", presetNav)
	}
	if schedNav.Facts["nounStatus"] != "" || schedNav.Facts["existing"] != false {
		t.Fatalf("live noun must carry an empty nounStatus: %+v", schedNav.Facts)
	}

	// Filtering goes through the tree's own filter trait state.
	tm.Filter("preset", traits.MatchSubstring)
	filtered := tm.Flatten()
	if len(filtered) != 2 || filtered[1].ID != FeaturesNavPrefix+"noun:preset" {
		t.Fatalf("tree filter kept rows %+v, want the By Noun group and preset", filtered)
	}

	// Linked items carry recordRef facts.
	laneCard := root.Find("features.lane.lane-1")
	if laneCard == nil || !laneCard.Focusable || laneCard.Facts["recordRef"] != "lane:5d7a7244b906" {
		t.Fatalf("unexpected lane card: %+v", laneCard)
	}
	grpCard := root.Find("features.group.grp-1")
	if grpCard == nil || grpCard.Facts["recordRef"] != "task:grp-1" {
		t.Fatalf("unexpected group card: %+v", grpCard)
	}
	thoughtCard := root.Find("features.thought.raw-1")
	if thoughtCard == nil || thoughtCard.Facts["recordRef"] != "task:raw-1" {
		t.Fatalf("unexpected thought card: %+v", thoughtCard)
	}

	// Context chain for nav item includes ScopeFeaturesNav and ScopeFeaturesPage.
	chain := ui.ContextChain(root, FeaturesNavTreeID, nil)
	var scopes []string
	for _, f := range chain {
		scopes = append(scopes, f.Scope)
	}
	joined := strings.Join(scopes, ">")
	if !strings.Contains(joined, ScopeFeaturesNav) || !strings.Contains(joined, ScopeFeaturesPage) {
		t.Fatalf("context chain scopes = %v, want %q and %q", scopes, ScopeFeaturesNav, ScopeFeaturesPage)
	}

	rendered := frame(t, root, FeaturesNavTreeID, 140, 48)
	wantText(t, rendered,
		"Features",
		"By Page",
		"By Noun",
		"Schedule",
		"Pull Request",
		"planned",
		"Implemented Domain Verbs (Live Registered)",
		"schedule.pause",
		"mtm schedule pause",
		"schedule.resume",
		"(unbound)",
		"Planned / Gap Verbs",
		"schedule.run_now",
		"High-Level Features & Capabilities",
		"Organized Feature Groups",
		"Schedule Power Verbs",
		"Linked Lanes",
		"Self-Hosted Features Page",
		"Raw Captured Thoughts",
		"Add cron next-3-runs preview",
	)
}

func TestFeaturesPageViewPageAndGroupDetailsAndEmptyThoughts(t *testing.T) {
	// Page detail omits verb sections and shows empty-thought capture hint.
	pageRoot := FeaturesPageView(FeaturesPageSpec{
		ActiveKey: "page:panes",
		Detail: FeaturesDetailSpec{
			Kind:       "page",
			Key:        "page:panes",
			Title:      "Panes",
			Summary:    "Live multi-pane terminal & agent workspace.",
			Highlights: []string{"Side terminal split", "Interactive prompt composer"},
		},
	})
	if pageRoot.Find("features.section.verbs.implemented") != nil {
		t.Fatalf("page detail should not render verb sections")
	}
	renderedPage := frame(t, pageRoot, "features.page", 120, 30)
	wantText(t, renderedPage,
		"Panes",
		"Side terminal split",
		"Raw Captured Thoughts",
		"Press n or o to capture a raw thought into Features Wishlist",
	)

	// Organized Group detail renders TargetTags and AcceptanceCriteria.
	groupRoot := FeaturesPageView(FeaturesPageSpec{
		ActiveKey: "group:g1",
		Detail: FeaturesDetailSpec{
			Kind:               "group",
			Key:                "group:g1",
			Title:              "PR Review Workflow",
			Summary:            "End-to-end PR browsing and review comments inside Matomeru.",
			TargetTags:         []string{"page:project_pages", "noun:pr"},
			AcceptanceCriteria: []string{"List open PRs per project", "Inspect CI checks inline"},
		},
	})
	renderedGroup := frame(t, groupRoot, "features.page", 120, 32)
	wantText(t, renderedGroup,
		"PR Review Workflow",
		"Targets: page:project_pages · noun:pr",
		"Acceptance Criteria",
		"List open PRs per project",
		"Inspect CI checks inline",
	)
}

func TestFeaturesPageViewCaptureDockedAndExpanded(t *testing.T) {
	captureWidget := ui.ViewNode{
		ID:        "features.capture.tree",
		Kind:      ui.KindText,
		Focusable: true,
		Props:     map[string]any{"text": "  • Capture idea here"},
	}

	// Docked capture: FixedH 9, content Flex 1.
	docked := FeaturesPageView(FeaturesPageSpec{
		ActiveKey: "noun:pr",
		NavGroups: []FeaturesNavGroup{{
			Key:   "nouns",
			Title: "By Noun",
			Items: []FeaturesNavItem{{Key: "noun:pr", Section: "nouns", Label: "PR", Planned: true, Active: true}},
		}},
		Detail: FeaturesDetailSpec{
			Kind:  "noun",
			Key:   "noun:pr",
			Title: "Pull Request",
		},
		CaptureNode:     captureWidget,
		ShowCapture:     true,
		CaptureExpanded: false,
	})
	if docked.Facts["hasCapture"] != true || docked.Facts["captureExpanded"] != false || docked.Facts["planned"] != true {
		t.Fatalf("unexpected docked facts: %+v", docked.Facts)
	}
	capDocked := docked.Find("features.capture")
	if capDocked == nil || capDocked.Scope != ScopeFeaturesCapture || capDocked.Box.FixedH != 9 {
		t.Fatalf("expected docked capture panel with FixedH=9, got %+v", capDocked)
	}
	contentDocked := docked.Find("features.content")
	if contentDocked == nil || contentDocked.Box.Flex != 1 {
		t.Fatalf("expected docked content panel with Flex=1, got %+v", contentDocked)
	}
	renderedDocked := frame(t, docked, "features.capture.tree", 120, 32)
	wantText(t, renderedDocked, "Quick Capture · Features Wishlist", "docked", "Capture idea here", "No live domain verbs registered")

	// Expanded capture: capture Flex 1, content compacted.
	expanded := FeaturesPageView(FeaturesPageSpec{
		ActiveKey: "noun:pr",
		Detail: FeaturesDetailSpec{
			Kind:  "noun",
			Key:   "noun:pr",
			Title: "Pull Request",
		},
		CaptureNode:     captureWidget,
		ShowCapture:     true,
		CaptureExpanded: true,
	})
	if expanded.Facts["hasCapture"] != true || expanded.Facts["captureExpanded"] != true {
		t.Fatalf("unexpected expanded facts: %+v", expanded.Facts)
	}
	capExp := expanded.Find("features.capture")
	if capExp == nil || capExp.Box.Flex != 1 || capExp.Box.FixedH != 0 {
		t.Fatalf("expected expanded capture panel with Flex=1, got %+v", capExp)
	}
	renderedExpanded := frame(t, expanded, "features.capture.tree", 120, 32)
	wantText(t, renderedExpanded, "Quick Capture · Features Wishlist", "expanded", "Capture idea here")
}

func TestFeaturesPageViewInlineNoteBoxRestingAndEditing(t *testing.T) {
	thoughtRef := core.Ref{Kind: "task", ID: "raw-9"}

	// Resting inline note box: no docked capture panel, focusable KindInput inside Raw Captured Thoughts.
	resting := FeaturesPageView(FeaturesPageSpec{
		ActiveKey: "page:panes",
		Detail: FeaturesDetailSpec{
			Kind:  "page",
			Key:   "page:panes",
			Title: "Panes",
			NoteBox: FeaturesNoteBoxSpec{
				Enabled:     true,
				Editing:     false,
				Wrap:        true,
				TargetLabel: "Panes",
			},
		},
		ShowCapture: false,
	})
	if resting.Facts["hasCapture"] != false {
		t.Fatalf("hasCapture = %v, want false", resting.Facts["hasCapture"])
	}
	if resting.Find("features.capture") != nil {
		t.Fatal("docked features.capture panel must not render when ShowCapture=false")
	}
	if resting.Find("features.section.thoughts.empty") != nil {
		t.Fatal("empty placeholder text must not render when inline note box is enabled")
	}
	box := resting.Find(FeaturesThoughtInputID)
	if box == nil || box.Kind != ui.KindInput || !box.Focusable || !box.Border || box.Scope != ScopeFeaturesContent || box.Box.FixedH != 7 {
		t.Fatalf("unexpected inline note box node: %+v", box)
	}
	if box.Title != "Raw Capture Note · Panes" {
		t.Fatalf("box.Title = %q, want %q", box.Title, "Raw Capture Note · Panes")
	}
	if box.Facts["featuresThoughtBox"] != true || box.Facts["featuresThoughtEditing"] != false {
		t.Fatalf("unexpected resting note box facts: %+v", box.Facts)
	}
	if box.Props["multiline"] != true || box.Props["wrap"] != true {
		t.Fatalf("unexpected resting note box props: %+v", box.Props)
	}
	renderedRest := frame(t, resting, FeaturesThoughtInputID, 120, 32)
	wantText(t, renderedRest, "Raw Captured Thoughts", "Raw Capture Note · Panes", "enter / o type here · n bigger modal")

	// Typing inline note box with multiline draft and existing thoughts rendered below it.
	editing := FeaturesPageView(FeaturesPageSpec{
		ActiveKey: "noun:schedule",
		Detail: FeaturesDetailSpec{
			Kind:  "noun",
			Key:   "noun:schedule",
			Title: "Schedule",
			NoteBox: FeaturesNoteBoxSpec{
				Enabled:     true,
				Editing:     true,
				Value:       "Line 1\nLine 2",
				Cursor:      13,
				Wrap:        true,
				TargetLabel: "Schedule",
			},
			RawThoughts: []FeaturesLinkedItem{
				{ID: "raw-9", Title: "Existing thought below box", Ref: &thoughtRef},
			},
		},
	})
	editBox := editing.Find(FeaturesThoughtInputID)
	if editBox == nil || editBox.Facts["featuresThoughtBox"] != true || editBox.Facts["featuresThoughtEditing"] != true {
		t.Fatalf("unexpected editing note box facts: %+v", editBox)
	}
	if editBox.Props["value"] != "Line 1\nLine 2" || editBox.Props["cursor"] != 13 {
		t.Fatalf("unexpected editing note box props: %+v", editBox.Props)
	}
	if len(editBox.Badges) != 2 || editBox.Badges[0].Text != "TYPING" {
		t.Fatalf("unexpected editing note box badges: %+v", editBox.Badges)
	}
	renderedEdit := frame(t, editing, FeaturesThoughtInputID, 150, 36)
	wantText(t, renderedEdit,
		"Raw Captured Thoughts",
		"Raw Capture Note · Schedule",
		"TYPING",
		"ctrl+s save · esc save & exit · ctrl+c cancel · ctrl+g bigger modal",
		"Line 1",
		"Line 2",
		"Existing thought below box",
	)
}

// TestFeaturesPageViewPropsAndNamedDomainGroupsRenderFromData renders the
// named repeated-concept domain groups, and Props for every kind of detail,
// from plain data: the view has no branch per group or per kind.
func TestFeaturesPageViewPropsAndNamedDomainGroupsRenderFromData(t *testing.T) {
	props := []FeaturesPropRow{
		{Name: "ui.theme", Type: "string", Role: "setting", Default: "dark", Enum: "dark, light", Description: "colour theme"},
		{Name: "atBottom", Type: "bool", Role: "fact", Description: "The list is at its last row"},
		{Name: "focus.border", Type: "tone", Role: "theme token", Description: "Border of the focused panel"},
	}
	groups := []DomainGroup{
		{Key: "traits", Title: "Traits", Icon: "⚙"},
		{Key: "chrome", Title: "Chrome", Icon: "▔"},
		{Key: "pickers", Title: "Pickers / Modals", Icon: "⌕"},
		{Key: "gutters", Title: "Gutters", Icon: "▏"},
		{Key: "themes", Title: "Themes / Tokens", Icon: "◐"},
	}
	for i := range groups {
		groups[i].Summary = groups[i].Title + " summary"
		groups[i].Items = []DomainOccurrence{{
			ID: groups[i].Key + ".one", Classification: groups[i].Key, Name: groups[i].Title + " occurrence", Glyph: "●", Tone: "accent",
			Location: CodeLocation{File: "app/chrome.go", StartLine: 18, EndLine: 68, Symbol: "chromeSeparatorNode"},
		}}
	}

	for _, group := range groups {
		root := FeaturesPageView(FeaturesPageSpec{
			ActiveKey: "domain:" + group.Key,
			Detail: FeaturesDetailSpec{
				Kind: "domain", Key: "domain:" + group.Key, Title: group.Title,
				DomainGroups: []DomainGroup{group}, Props: props,
			},
		})
		section := root.Find("features.section.domain." + group.Key)
		if section == nil {
			t.Fatalf("domain group %q did not render a section", group.Key)
		}
		heading := root.Find("features.section.domain." + group.Key + ".title")
		if heading == nil || !strings.Contains(heading.Props["text"].(string), group.Title) {
			t.Fatalf("domain group %q heading = %+v", group.Key, heading)
		}
		if root.Find("features.section.props.row.2") == nil {
			t.Fatalf("domain group %q did not render its Props", group.Key)
		}
	}

	for _, kind := range []string{"page", "component", "noun", "domain", "group", "concept"} {
		root := FeaturesPageView(FeaturesPageSpec{
			ActiveKey: kind + ":x",
			Detail:    FeaturesDetailSpec{Kind: kind, Key: kind + ":x", Title: "X", Props: props},
		})
		heading := root.Find("features.section.props.title")
		if heading == nil || !strings.Contains(heading.Props["text"].(string), "Props (3)") {
			t.Fatalf("%s detail: Props heading = %+v", kind, heading)
		}
		row := root.Find("features.section.props.row.0")
		if row == nil || !row.Focusable {
			t.Fatalf("%s detail: first prop row = %+v", kind, row)
		}
		text, _ := row.Props["text"].(string)
		for _, want := range []string{"ui.theme", "setting", "default dark", "choices dark, light", "colour theme"} {
			if !strings.Contains(text, want) {
				t.Fatalf("%s detail: prop row %q is missing %q", kind, text, want)
			}
		}
	}
}
