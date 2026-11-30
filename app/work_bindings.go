package app

// Guards for keys on Work outline rows. A grouped outline holds rows that
// are not work items: group headers, "also here" aliases and Extras rows.
// The Work keys themselves (the view jumps, R, g u, g x, g ?, alt+i, alt+p)
// are rows of bindings/work.json, which spells these guards out.
const (
	// whenWorkItemRow guards keys that move or reshape a row. Only a real
	// item has a place in the tree, so headers, aliases and Extras are out.
	whenWorkItemRow = "!facts.workGroup && !facts.workExtra"
	// whenWorkRecordRow guards keys that act on the row's work item. An
	// alias stands for its item, so it stays in; a header names no record,
	// and an Extras row is a lane or a source, not the item.
	whenWorkRecordRow = "!facts.workHeader && !facts.workExtra"
)
