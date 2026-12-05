package config

import (
	"errors"
	"strings"

	"ofam.dev/ochazuke/ui"
)

// PageTreeProps are the props of a tree bound to records: one row per
// record, whose children are the record's declared details, optionally
// under group rows. Title and Group are templates: {field} is the record's
// value, with {field:day} and {field:time} for times; backticks make code.
//
// The records are a noun's (Noun), or the matches of Query, the text form of
// global search (filters, #tags, @group:, @sort:) run over Noun's records or,
// with no noun, over every noun's. Query's @group: levels become the tree's
// group rows. GroupPlacement places them (parent, root); the look props
// (GuideStyle, BranchTones, BranchGlyphs, GapBranches) and EmptyGroups
// (skip, show) pass to the tree widget; Surface draws the rows as the tree
// (default) or as one Markdown document (markdown: branch rows as headings);
// SaveQuery writes a regroup (an applied Zero-Field query) back to the page.
type PageTreeProps struct {
	Noun           string           `json:"noun"`
	Query          string           `json:"query"`
	Title          string           `json:"title"`
	Details        []PageTreeDetail `json:"details"`
	DefaultFolded  bool             `json:"defaultFolded"`
	Group          string           `json:"group"`
	Sort           string           `json:"sort"`
	SortDesc       bool             `json:"sortDesc"`
	GroupPlacement string           `json:"groupPlacement"`
	GuideStyle     string           `json:"guideStyle"`
	BranchTones    []string         `json:"branchTones"`
	BranchGlyphs   []string         `json:"branchGlyphs"`
	GapBranches    bool             `json:"gapBranches"`
	EmptyGroups    string           `json:"emptyGroups"`
	Surface        string           `json:"surface"`
	SaveQuery      bool             `json:"saveQuery"`
	ExportBranches string           `json:"exportBranches"`
}

// Bound tree surfaces and empty-group modes (PageTreeProps.Surface and
// EmptyGroups).
const (
	TreeSurfaceTree     = "tree"
	TreeSurfaceMarkdown = "markdown"
	TreeEmptyGroupsShow = "show"
)

// QuerySourced reports whether the rows are a query's matches (a query, or
// no noun: every noun's records) rather than one noun's records as they are.
func (p PageTreeProps) QuerySourced() bool {
	return strings.TrimSpace(p.Query) != "" || strings.TrimSpace(p.Noun) == ""
}

// PageTreeDetail is one child row of a bound tree's record row: Title then
// the value of Key. Format is text (default), code, or list (values joined
// with Join, default ", "). A detail whose value is empty is left out.
type PageTreeDetail struct {
	Key    string `json:"key"`
	Title  string `json:"title"`
	Format string `json:"format"`
	Join   string `json:"join"`
}

// PageTreePropKeys are the props a bound tree reads.
var PageTreePropKeys = []string{"noun", "query", "title", "details", "defaultFolded", "group", "sort", "sortDesc",
	"groupPlacement", "guideStyle", "branchTones", "branchGlyphs", "gapBranches", "emptyGroups", "surface", "saveQuery", "exportBranches"}

// IsBoundTree reports whether n is a tree bound to records: it names a noun
// or a query (either may be empty, not both absent).
func IsBoundTree(n ui.ViewNode) bool {
	return n.Kind == ui.KindTree && (n.Props["noun"] != nil || n.Props["query"] != nil)
}

// BoundPageTree reads the typed props of a tree with a live record source.
// Authored static trees keep their "nodes" prop.
func BoundPageTree(n ui.ViewNode) (PageTreeProps, bool, error) {
	var props PageTreeProps
	if !IsBoundTree(n) {
		return props, false, nil
	}
	if err := decodePageProps(n.Props, &props); err != nil {
		return props, false, err
	}
	if n.ID == "" {
		return props, false, errors.New("a bound tree requires a node ID")
	}
	return props, true, nil
}
