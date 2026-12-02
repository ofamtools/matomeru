package data

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
)

// RefilterTree narrows an already filtered tree projection further by match:
// a node is a match when it matched before (it was not ContextOnly) and match
// holds for it. Every ancestor of a match is kept as context (ContextOnly), as
// FilterTreeByPredicate does, so two filters (an outline view and a query)
// compose without either knowing about the other.
func RefilterTree(nodes []FilteredTreeNode, match func(Record) bool) []FilteredTreeNode {
	if match == nil {
		return nodes
	}
	var out []FilteredTreeNode
	for _, nd := range nodes {
		kids := RefilterTree(nd.Children, match)
		self := !nd.ContextOnly && match(nd.Record)
		if !self && len(kids) == 0 {
			continue
		}
		out = append(out, FilteredTreeNode{Record: nd.Record, Depth: nd.Depth, ContextOnly: !self, Children: kids})
	}
	return out
}

// SortTreeSiblings orders the children of every parent (and the roots) by
// keys, outermost first, keeping the tree's own order between equal records.
// It never moves a node to another parent.
func SortTreeSiblings(nodes []FilteredTreeNode, keys []QuerySortKey) []FilteredTreeNode {
	if len(keys) == 0 || len(nodes) == 0 {
		return nodes
	}
	out := slices.Clone(nodes)
	for i := range out {
		out[i].Children = SortTreeSiblings(out[i].Children, keys)
	}
	slices.SortStableFunc(out, func(a, b FilteredTreeNode) int {
		for _, k := range keys {
			c := compareFieldText(RecordFieldText(a.Record, k.Field), RecordFieldText(b.Record, k.Field))
			if k.Desc {
				c = -c
			}
			if c != 0 {
				return c
			}
		}
		return 0
	})
	return out
}

// compareFieldText orders two field values: numbers by value, other text
// case-insensitively, and empty values last.
func compareFieldText(a, b string) int {
	switch {
	case a == b:
		return 0
	case a == "":
		return 1
	case b == "":
		return -1
	}
	if fa, errA := strconv.ParseFloat(a, 64); errA == nil {
		if fb, errB := strconv.ParseFloat(b, 64); errB == nil {
			return cmp.Compare(fa, fb)
		}
	}
	return cmp.Compare(strings.ToLower(a), strings.ToLower(b))
}

// TreeRecords lists every record of a tree, parents before children, in
// drawing order.
func TreeRecords(nodes []TreeNode) []Record {
	var out []Record
	var walk func([]TreeNode)
	walk = func(ns []TreeNode) {
		for _, nd := range ns {
			out = append(out, nd.Record)
			walk(nd.Children)
		}
	}
	walk(nodes)
	return out
}
