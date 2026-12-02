package data

import (
	"slices"
	"strings"
	"unicode"
)

// Prompt context is the block of context items every prompt that starts or
// hands work to an agent carries. Which items go in is data: a set of context
// marks joined with "+" ("official+pinned+starred", "official", "pinned",
// ...), or "none". A mark names a fact of a context record: "official" and
// "pinned" are its bool fields (pinned also counts a workspace pin),
// "starred" its star status, and any other mark the bool field of that name.
const (
	PromptContextNone    = "none"
	PromptContextDefault = "official+pinned+starred"
	// PromptContextHeading opens the block; a prompt that already holds it
	// is not given a second copy.
	PromptContextHeading = "## Project Context"
	// legacyPromptContextHeading is the heading earlier prompts carried.
	legacyPromptContextHeading = "## Official Project Context"
)

// ParsePromptContextSet splits a prompt-context set into its marks. Blank
// gives the default set; "none" gives no marks.
func ParsePromptContextSet(set string) []string {
	set = strings.ToLower(strings.TrimSpace(set))
	if set == "" {
		set = PromptContextDefault
	}
	var marks []string
	for _, f := range strings.FieldsFunc(set, func(r rune) bool { return r == '+' || r == ',' || r == '|' || unicode.IsSpace(r) }) {
		if f == PromptContextNone {
			return nil
		}
		if !slices.Contains(marks, f) {
			marks = append(marks, f)
		}
	}
	return marks
}

// PromptContextMarks returns the marks rec carries: its true bool fields,
// "starred" when starred, and "pinned" when workspacePinned.
func PromptContextMarks(rec Record, workspacePinned bool) map[string]bool {
	marks := map[string]bool{}
	for _, fields := range []map[string]any{rec.Fields, rec.Local} {
		for k := range fields {
			if rec.Bool(k) {
				marks[strings.ToLower(k)] = true
			}
		}
	}
	if rec.IsStarred() {
		marks["starred"] = true
	}
	if workspacePinned {
		marks["pinned"] = true
	}
	return marks
}

// PromptContextRecords returns the active context items of projectID's root
// project (the workspace's unassociated context when projectID is empty)
// that carry any mark of set, official first, then pinned, starred, title.
func (s *Store) PromptContextRecords(projectID, set string) ([]Record, error) {
	marks := ParsePromptContextSet(set)
	if len(marks) == 0 {
		return nil, nil
	}
	candidates, err := s.promptContextCandidates(projectID)
	if err != nil || len(candidates) == 0 {
		return nil, err
	}
	pinned, err := s.workspacePinnedIDs()
	if err != nil {
		return nil, err
	}
	var out []Record
	for _, rec := range candidates {
		if rec.IsArchived() {
			continue
		}
		have := PromptContextMarks(rec, pinned[rec.ID])
		if slices.ContainsFunc(marks, func(m string) bool { return have[m] }) {
			out = append(out, rec)
		}
	}
	slices.SortStableFunc(out, comparePromptContext)
	return out, nil
}

func (s *Store) promptContextCandidates(projectID string) ([]Record, error) {
	if projectID = strings.TrimSpace(projectID); projectID != "" {
		return s.projectScopedContext(s.RootProjectID(projectID))
	}
	res, err := s.Query(Query{Kind: KindContext})
	if err != nil {
		return nil, err
	}
	var out []Record
	for _, rec := range res.Items {
		if _, scoped := rec.RefField("task"); !scoped {
			out = append(out, rec)
		}
	}
	return out, nil
}

func (s *Store) workspacePinnedIDs() (map[string]bool, error) {
	recs, err := s.RelatedRecords(WorkspaceRef, RelPinned, Outgoing)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, rec := range recs {
		if rec.Kind == KindContext {
			out[rec.ID] = true
		}
	}
	return out, nil
}

func comparePromptContext(a, b Record) int {
	if c := boolDesc(a.Bool("official"), b.Bool("official")); c != 0 {
		return c
	}
	return compareOfficialContext(a, b)
}

// PromptContextBlock renders the prompt-context block of projectID for set;
// "" when no item matches.
func (s *Store) PromptContextBlock(projectID, set string) (string, error) {
	recs, err := s.PromptContextRecords(projectID, set)
	if err != nil {
		return "", err
	}
	return FormatProjectContextMarkdown(recs), nil
}

// HasPromptContext reports whether prompt already carries a context block.
func HasPromptContext(prompt string) bool {
	for _, h := range []string{PromptContextHeading, legacyPromptContextHeading} {
		if strings.HasPrefix(prompt, h+"\n") || strings.Contains(prompt, "\n"+h+"\n") {
			return true
		}
	}
	return false
}

// WithPromptContext is the one composer every agent-starting prompt goes
// through: it puts projectID's prompt-context block for set ahead of prompt.
// A blank prompt, a prompt that already holds a block, and a set or project
// with no matching items come back unchanged.
func (s *Store) WithPromptContext(prompt, projectID, set string) (string, error) {
	if strings.TrimSpace(prompt) == "" || HasPromptContext(prompt) {
		return prompt, nil
	}
	block, err := s.PromptContextBlock(projectID, set)
	if err != nil || block == "" {
		return prompt, err
	}
	return strings.TrimRight(block, "\n") + "\n\n" + prompt, nil
}
