package config

import (
	"errors"
	"strings"

	"ofam.dev/ochazuke/ui"
)

// PageTreeProps are the props of a tree bound to a noun: one row per record,
// whose children are the record's declared details, optionally under group
// rows. Title and Group are templates: {field} is the record's value, with
// {field:day} and {field:time} for times; backticks make code.
type PageTreeProps struct {
	Noun          string           `json:"noun"`
	Title         string           `json:"title"`
	Details       []PageTreeDetail `json:"details"`
	DefaultFolded bool             `json:"defaultFolded"`
	Group         string           `json:"group"`
	Sort          string           `json:"sort"`
	SortDesc      bool             `json:"sortDesc"`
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
var PageTreePropKeys = []string{"noun", "title", "details", "defaultFolded", "group", "sort", "sortDesc"}

// BoundPageTree reads the typed props of a tree with a live noun source.
// Authored static trees keep their "nodes" prop.
func BoundPageTree(n ui.ViewNode) (PageTreeProps, bool, error) {
	var props PageTreeProps
	if n.Kind != ui.KindTree || n.Props["noun"] == nil {
		return props, false, nil
	}
	if err := decodePageProps(n.Props, &props); err != nil {
		return props, false, err
	}
	if strings.TrimSpace(props.Noun) == "" || n.ID == "" {
		return props, false, errors.New("a bound tree requires a noun and a node ID")
	}
	return props, true, nil
}
